// Package app is the single composition point for all domain modules.
//
// cmd/api (production) and internal/testsupport (integration tests)
// both mount through Mount, so the tested wiring IS the production
// wiring — adding a domain module here is the only registration step.
package app

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"gorm.io/gorm"

	"cadence/internal/analytics"
	"cadence/internal/asset"
	"cadence/internal/currency"
	"cadence/internal/datasource"
	"cadence/internal/dictionary"
	"cadence/internal/equipment"
	"cadence/internal/exchange"
	"cadence/internal/identity"
	"cadence/internal/importexport"
	"cadence/internal/notification"
	"cadence/internal/payment"
	"cadence/internal/platform/secret"
	"cadence/internal/platform/security"
	"cadence/internal/provider/builtin"
	"cadence/internal/reminder"
	"cadence/internal/scheduler"
	"cadence/internal/subscription"
	"cadence/internal/workspace"
)

// Syncer runs exchange-rate syncs: SyncDueAt for the scheduled pass (only
// sources that are due), SyncAllExchange for a manual run (everything).
// Implemented by *exchange.Service.
type Syncer interface {
	SyncDueAt(ctx context.Context, dailyAt string)
	SyncAllExchange(ctx context.Context, workspaceID *uuid.UUID) int
}

// RegisterJobs adds the periodic background jobs. cmd/api embeds them in
// the API process; cmd/worker runs them standalone. Both go through the
// scheduler's advisory lock, so only one process actually ticks.
func RegisterJobs(s *scheduler.Scheduler, db *gorm.DB, syncer Syncer) {
	s.Register(
		"reminders",
		"Advance billing cycles, expire ended subscriptions and create reminder notifications",
		time.Minute,
		func(ctx context.Context, cfg scheduler.Config) (string, error) {
			// Dates stay fresh on every tick; notifications are only
			// created once the configured time of day has passed.
			advanced, expired, err := reminder.TickAdvance(ctx, db)
			if err != nil {
				return "", err
			}
			notified := 0
			if cfg.At() == "" || clockReached(time.Now().UTC(), cfg.At()) {
				notified, err = reminder.TickNotify(ctx, db)
				if err != nil {
					return "", err
				}
			}
			return fmtAdvanced(advanced, expired, notified), nil
		},
	)
	s.Register(
		"exchange-sync",
		"Sync exchange-rate sources that are due (daily schedule evaluated inside)",
		time.Minute,
		func(ctx context.Context, cfg scheduler.Config) (string, error) {
			if cfg.Manual {
				// The button means "sync now": ignore the once-a-day
				// filter so the user actually sees fresh rates. Scoped to
				// the caller's workspace.
				return fmt.Sprintf("forced=%d", syncer.SyncAllExchange(ctx, cfg.WorkspaceID)), nil
			}
			syncer.SyncDueAt(ctx, cfg.At())
			return "", nil
		},
	)
}

// Config carries the identity wiring knobs that legitimately differ
// between entrypoints (production server vs test harness).
type Config struct {
	// CookieName is the session cookie name.
	CookieName string
	// Secure marks whether cookies require HTTPS.
	Secure bool
	// SessionTTL is the login session lifetime; <= 0 uses the identity
	// package default.
	SessionTTL time.Duration
	// LoginRate is the shared login rate limiter; nil disables limiting.
	LoginRate *security.RateLimiter
	// SecretKey is the base64 AES-256 key for data-source credentials.
	// Empty disables saving secrets.
	SecretKey string
	// ExchangeSyncAt is the daily exchange sync time (HH:MM UTC).
	ExchangeSyncAt string
	// IconCacheTTL / IconSearchLimit tune icon search; zero uses defaults.
	IconCacheTTL    time.Duration
	IconSearchLimit int
}

// Mount wires identity plus every workspace-scoped domain module onto r
// under /api/v1, and returns the background scheduler (registered but not
// started — the caller decides whether this process runs the jobs).
// Call exactly once per process (routers are mounted, handlers are
// stateless apart from the shared pool).
func Mount(r chi.Router, pool *pgxpool.Pool, db *gorm.DB, cfg Config, log *slog.Logger) *scheduler.Scheduler {
	// Identity domain.
	identitySvc := identity.NewService(identity.NewRepository(db), cfg.SessionTTL)
	auth := identity.NewMiddleware(identitySvc, cfg.CookieName, log)
	identityHandler := identity.NewHandler(identitySvc, identity.HandlerConfig{
		CookieName: cfg.CookieName,
		Secure:     cfg.Secure,
		LoginRate:  cfg.LoginRate,
	}, log)
	identityHandler.SetMiddleware(auth)

	// Workspace scope + business domains.
	wsRepo := workspace.NewRepository(db)
	wsMiddleware := workspace.NewMiddleware(wsRepo, log)
	wsHandler := workspace.NewHandler(workspace.NewService(wsRepo), log)
	dictionarySvc := dictionary.NewService(db)
	dictionaryHandler := dictionary.NewHandler(dictionarySvc, log)
	currencySvc := currency.NewService(db)
	currencyHandler := currency.NewHandler(currencySvc, log)

	// Data sources + exchange sync.
	secrets, err := secret.New(cfg.SecretKey)
	if err != nil {
		// Config validation should have caught this; fail closed but keep
		// sources without secrets usable.
		log.Error("invalid secret key; provider secrets disabled", "err", err)
	}
	dataSourceSvc := datasource.NewService(
		datasource.NewRepository(db), builtin.Registry(), secrets,
		datasource.Options{IconCacheTTL: cfg.IconCacheTTL, IconSearchLimit: cfg.IconSearchLimit})
	exchangeSvc := exchange.NewService(dataSourceSvc, currencySvc, wsRepo, log, cfg.ExchangeSyncAt)
	dataSourceHandler := datasource.NewHandler(dataSourceSvc, exchangeSvc, log)
	subscriptionSvc := subscription.NewService(subscription.NewRepository(db))
	subscriptionHandler := subscription.NewHandler(subscriptionSvc, dictionarySvc, log)
	// payment reads subscriptions, the workspace and exchange rates
	// through injected readers — the same instances, never duplicates.
	paymentHandler := payment.NewHandler(payment.NewService(db, subscriptionSvc, wsRepo, currencySvc), log)
	analyticsHandler := analytics.NewHandler(analytics.NewService(db), log)
	// equipment prices snapshot the purchase-date rate, so it reads the
	// same workspace + currency instances the payment domain uses.
	equipmentHandler := equipment.NewHandler(
		equipment.NewService(equipment.NewRepository(db), wsRepo, currencySvc, dictionarySvc), dictionarySvc, log)
	importExportHandler := importexport.NewHandler(db, log)
	notificationHandler := notification.NewHandler(notification.NewService(db), log)
	assetHandler := asset.NewHandler(asset.NewService(db), log)

	// Background jobs: registered here, started by the caller.
	jobs := scheduler.New(log, scheduler.NewStore(db))
	RegisterJobs(jobs, db, exchangeSvc)
	jobsHandler := scheduler.NewHandler(jobs, log)

	r.Route("/api/v1", func(r chi.Router) {
		identityHandler.Routes(r)

		// Authenticated + workspace-scoped business routes.
		r.Group(func(r chi.Router) {
			r.Use(auth.RequireLogin)
			r.Use(wsMiddleware.RequireWorkspace)
			wsHandler.Routes(r)
			dictionaryHandler.Routes(r)
			assetHandler.Routes(r)
			currencyHandler.Routes(r)
			dataSourceHandler.Routes(r)
			subscriptionHandler.Routes(r)
			paymentHandler.Routes(r)
			analyticsHandler.Routes(r)
			equipmentHandler.Routes(r)
			importExportHandler.Routes(r)
			notificationHandler.Routes(r)
			jobsHandler.Routes(r)
		})
	})
	return jobs
}

func fmtAdvanced(advanced, expired, notified int) string {
	return fmt.Sprintf("advanced=%d expired=%d notified=%d", advanced, expired, notified)
}

// clockReached reports whether the UTC clock is at or past "HH:MM" today.
// The reminder job uses it to hold notifications until the chosen time
// while still advancing cycles every tick.
func clockReached(now time.Time, at string) bool {
	parsed, err := time.Parse("15:04", at)
	if err != nil {
		return true
	}
	hour, minute := parsed.Hour(), parsed.Minute()
	return now.Hour() > hour || (now.Hour() == hour && now.Minute() >= minute)
}
