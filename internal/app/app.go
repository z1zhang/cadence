// Package app is the single composition point for all domain modules.
//
// cmd/api (production) and internal/testsupport (integration tests)
// both mount through Mount, so the tested wiring IS the production
// wiring — adding a domain module here is the only registration step.
package app

import (
	"log/slog"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"subtrack/internal/analytics"
	"subtrack/internal/category"
	"subtrack/internal/currency"
	"subtrack/internal/identity"
	"subtrack/internal/importexport"
	"subtrack/internal/notification"
	"subtrack/internal/payment"
	"subtrack/internal/paymentmethod"
	"subtrack/internal/platform/security"
	"subtrack/internal/subscription"
	"subtrack/internal/workspace"
)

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
}

// Mount wires identity plus every workspace-scoped domain module onto r
// under /api/v1. Call exactly once per process (routers are mounted,
// handlers are stateless apart from the shared pool).
func Mount(r chi.Router, pool *pgxpool.Pool, cfg Config, log *slog.Logger) {
	// Identity domain.
	identitySvc := identity.NewService(identity.NewRepository(pool), cfg.SessionTTL)
	auth := identity.NewMiddleware(identitySvc, cfg.CookieName, log)
	identityHandler := identity.NewHandler(identitySvc, identity.HandlerConfig{
		CookieName: cfg.CookieName,
		Secure:     cfg.Secure,
		LoginRate:  cfg.LoginRate,
	}, log)
	identityHandler.SetMiddleware(auth)

	// Workspace scope + business domains.
	wsRepo := workspace.NewRepository(pool)
	wsMiddleware := workspace.NewMiddleware(wsRepo, log)
	wsHandler := workspace.NewHandler(workspace.NewService(wsRepo), log)
	categoryHandler := category.NewHandler(category.NewService(pool), log)
	currencySvc := currency.NewService(pool)
	currencyHandler := currency.NewHandler(currencySvc, log)
	paymentMethodHandler := paymentmethod.NewHandler(paymentmethod.NewService(pool), log)
	subscriptionSvc := subscription.NewService(subscription.NewRepository(pool))
	subscriptionHandler := subscription.NewHandler(subscriptionSvc, log)
	// payment reads subscriptions, the workspace and exchange rates
	// through injected readers — the same instances, never duplicates.
	paymentHandler := payment.NewHandler(payment.NewService(pool, subscriptionSvc, wsRepo, currencySvc), log)
	analyticsHandler := analytics.NewHandler(analytics.NewService(pool), log)
	importExportHandler := importexport.NewHandler(pool, log)
	notificationHandler := notification.NewHandler(notification.NewService(pool), log)

	r.Route("/api/v1", func(r chi.Router) {
		identityHandler.Routes(r)

		// Authenticated + workspace-scoped business routes.
		r.Group(func(r chi.Router) {
			r.Use(auth.RequireLogin)
			r.Use(wsMiddleware.RequireWorkspace)
			wsHandler.Routes(r)
			categoryHandler.Routes(r)
			currencyHandler.Routes(r)
			paymentMethodHandler.Routes(r)
			subscriptionHandler.Routes(r)
			paymentHandler.Routes(r)
			analyticsHandler.Routes(r)
			importExportHandler.Routes(r)
			notificationHandler.Routes(r)
		})
	})
}
