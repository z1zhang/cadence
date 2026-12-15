// Package exchange orchestrates exchange-rate synchronisation: read the
// workspace's active data source through the uniform provider contract,
// write the snapshot locally, and record the sync outcome.
package exchange

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"cadence/internal/datasource"
	"cadence/internal/provider"
	"cadence/internal/workspace"
	pkgerrors "cadence/pkg/errors"
)

// ErrSyncInProgress is returned when another process already owns the
// source's sync lease.
var ErrSyncInProgress = pkgerrors.New(
	http.StatusConflict, "sync_in_progress", "a sync is already running for this data source")

// maxFailuresPerDay stops automatic retries after three failed attempts.
const maxFailuresPerDay = 3

// retryAfter is how long to wait before retrying a failed daily sync.
const retryAfter = 15 * time.Minute

// SourceReader is the slice of the datasource service this package needs.
type SourceReader interface {
	SourceForSync(ctx context.Context, id uuid.UUID) (datasource.Source, provider.ExchangeProvider, error)
	HistoricalExchange(ctx context.Context, workspaceID uuid.UUID) (datasource.Source, provider.HistoricalExchangeProvider, error)
	ListDueExchange(ctx context.Context, scheduledAt, retryBefore time.Time, maxFailures int) ([]datasource.Source, error)
	ListEnabledExchange(ctx context.Context, workspaceID *uuid.UUID) ([]datasource.Source, error)
	ClaimSync(ctx context.Context, id uuid.UUID) (bool, error)
	FinishSync(ctx context.Context, id uuid.UUID, status, errMsg string) error
}

// RateWriter is the slice of the currency service this package needs.
type RateWriter interface {
	QuoteCurrencies(ctx context.Context, wsID uuid.UUID) ([]string, error)
	UpsertSyncedRates(ctx context.Context, wsID uuid.UUID, base, source string, rateDate time.Time, rates []provider.Rate) (int, error)
	LatestRateOnOrBefore(ctx context.Context, wsID uuid.UUID, base, quote string, on time.Time) (decimal.Decimal, bool, error)
}

// WorkspaceReader resolves the workspace base currency.
type WorkspaceReader interface {
	GetByID(ctx context.Context, id uuid.UUID) (workspace.Workspace, error)
}

// Service runs exchange syncs.
type Service struct {
	sources    SourceReader
	rates      RateWriter
	workspaces WorkspaceReader
	log        *slog.Logger
	syncAt     string // HH:MM UTC
}

// NewService builds the sync service. syncAt defaults to 00:00.
func NewService(sources SourceReader, rates RateWriter, workspaces WorkspaceReader, log *slog.Logger, syncAt string) *Service {
	if syncAt == "" {
		syncAt = "00:00"
	}
	return &Service{sources: sources, rates: rates, workspaces: workspaces, log: log, syncAt: syncAt}
}

// SyncSource runs one sync for a specific source. Manual and scheduled
// syncs share the same claim, so they never run concurrently.
func (s *Service) SyncSource(ctx context.Context, sourceID uuid.UUID) (result datasource.SyncResult, err error) {
	src, p, err := s.sources.SourceForSync(ctx, sourceID)
	if err != nil {
		return result, err
	}

	claimed, err := s.sources.ClaimSync(ctx, sourceID)
	if err != nil {
		return result, err
	}
	if !claimed {
		return result, ErrSyncInProgress
	}

	defer func() {
		status := "success"
		msg := ""
		if err != nil {
			status = "failed"
			msg = err.Error()
		}
		// The status write must survive a cancelled request.
		finishCtx := context.WithoutCancel(ctx)
		if ferr := s.sources.FinishSync(finishCtx, sourceID, status, msg); ferr != nil {
			s.log.Error("finish exchange sync failed",
				"source_id", sourceID, "status", status, "err", ferr)
		}
	}()

	ws, err := s.workspaces.GetByID(ctx, src.WorkspaceID)
	if err != nil {
		return result, fmt.Errorf("load workspace: %w", err)
	}

	quotes, err := s.rates.QuoteCurrencies(ctx, src.WorkspaceID)
	if err != nil {
		return result, fmt.Errorf("list quote currencies: %w", err)
	}
	configured := make([]string, 0, len(quotes))
	wanted := make(map[string]bool, len(quotes))
	for _, q := range quotes {
		if q != ws.BaseCurrency {
			configured = append(configured, q)
			wanted[q] = true
		}
	}
	if len(configured) == 0 {
		// Nothing to store; do not call the provider.
		return datasource.SyncResult{At: time.Now().UTC()}, nil
	}

	fetched, err := p.FetchRates(ctx, ws.BaseCurrency, configured)
	if err != nil {
		return result, fmt.Errorf("fetch rates: %w", err)
	}

	keep := make([]provider.Rate, 0, len(fetched))
	for _, r := range fetched {
		if wanted[r.Quote] {
			keep = append(keep, r)
		}
	}

	written, err := s.rates.UpsertSyncedRates(
		ctx, src.WorkspaceID, ws.BaseCurrency, src.Driver, time.Now().UTC(), keep)
	if err != nil {
		return result, fmt.Errorf("store rates: %w", err)
	}

	s.log.Info("exchange sync completed",
		"source_id", src.ID, "driver", src.Driver, "rates", written)
	return datasource.SyncResult{Rates: written, At: time.Now().UTC()}, nil
}

// EnsureHistoricalRate returns the newest rate on or before on. When the
// local history has no row, it asks a configured exchange source that
// supports historical lookups, stores the fetched snapshot, and returns
// the resulting local rate.
func (s *Service) EnsureHistoricalRate(
	ctx context.Context,
	wsID uuid.UUID,
	base, quote string,
	on time.Time,
) (decimal.Decimal, bool, error) {
	if rate, found, err := s.rates.LatestRateOnOrBefore(ctx, wsID, base, quote, on); err != nil || found {
		return rate, found, err
	}

	src, p, err := s.sources.HistoricalExchange(ctx, wsID)
	if err != nil {
		return decimal.Zero, false, err
	}
	fetched, err := p.FetchRatesOn(ctx, base, []string{quote}, on)
	if err != nil {
		return decimal.Zero, false, fmt.Errorf("fetch historical rate from %s: %w", src.Driver, err)
	}
	keep := make([]provider.Rate, 0, len(fetched))
	for _, r := range fetched {
		if r.Quote == quote && r.Rate.IsPositive() {
			keep = append(keep, r)
		}
	}
	if len(keep) == 0 {
		return decimal.Zero, false, nil
	}
	rateDate := on
	if !keep[0].Date.IsZero() {
		rateDate = keep[0].Date
	}
	if _, err := s.rates.UpsertSyncedRates(ctx, wsID, base, src.Driver, rateDate, keep); err != nil {
		return decimal.Zero, false, fmt.Errorf("store historical rate: %w", err)
	}
	rate, found, err := s.rates.LatestRateOnOrBefore(ctx, wsID, base, quote, on)
	if err != nil {
		return decimal.Zero, false, err
	}
	if found {
		s.log.Info("historical exchange rate fetched",
			"source_id", src.ID, "driver", src.Driver,
			"base", base, "quote", quote, "date", rateDate.Format(time.DateOnly))
	}
	return rate, found, nil
}

// SyncDue runs every source that is due for its daily sync using the
// configured time of day.
func (s *Service) SyncDue(ctx context.Context) { s.SyncDueAt(ctx, "") }

// SyncAllExchange force-syncs every enabled exchange source, ignoring the
// "already synced today" filter. It backs the manual "run now" action, so
// a user who clicks the button always sees fresh data. Returns how many
// sources synced successfully.
func (s *Service) SyncAllExchange(ctx context.Context, workspaceID *uuid.UUID) int {
	sources, err := s.sources.ListEnabledExchange(ctx, workspaceID)
	if err != nil {
		s.log.Error("list enabled exchange sources failed", "err", err)
		return 0
	}
	synced := 0
	for i := range sources {
		if _, err := s.SyncSource(ctx, sources[i].ID); err != nil {
			s.log.Warn("manual exchange sync failed",
				"source_id", sources[i].ID, "driver", sources[i].Driver, "err", err)
			continue
		}
		synced++
	}
	return synced
}

// SyncDueAt is SyncDue with an explicit "HH:MM" UTC schedule (empty means
// use the configured value). The scheduler passes the value stored in
// job_config, so the daily time is editable at runtime.
func (s *Service) SyncDueAt(ctx context.Context, dailyAt string) {
	now := time.Now().UTC()
	at := s.syncAt
	if dailyAt != "" {
		at = dailyAt
	}
	scheduled := scheduledToday(now, at)
	due, err := s.sources.ListDueExchange(ctx, scheduled, now.Add(-retryAfter), maxFailuresPerDay)
	if err != nil {
		s.log.Error("list due exchange sources failed", "err", err)
		return
	}
	for i := range due {
		if _, err := s.SyncSource(ctx, due[i].ID); err != nil {
			s.log.Warn("scheduled exchange sync failed",
				"source_id", due[i].ID, "driver", due[i].Driver, "err", err)
		}
	}
}

// scheduledToday returns today's configured sync time in UTC.
func scheduledToday(now time.Time, syncAt string) time.Time {
	parsed, err := time.Parse("15:04", syncAt)
	if err != nil {
		return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	}
	return time.Date(now.Year(), now.Month(), now.Day(), parsed.Hour(), parsed.Minute(), 0, 0, time.UTC)
}
