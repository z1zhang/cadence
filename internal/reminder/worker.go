// Package reminder runs the background billing-cycle worker (plan
// §4.8, Task 14): it advances cycles whose next billing date has
// passed, expires ended subscriptions and creates in-app renewal
// reminders.
//
// Every step is idempotent:
//   - advancing moves next_billing_date into the future, so a second
//     run finds nothing to do;
//   - expiring only touches rows whose next billing is still in the
//     past;
//   - notifications insert with ON CONFLICT DO NOTHING on the natural
//     key (workspace, subscription, period_end, rule_offset_days).
//
// The runner is a plain ticker loop (one-minute cadence) rather than a
// cron-expression scheduler: the workload has no schedule syntax to
// express, and a ticker keeps cancellation testable via context.
package reminder

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"subtrack/internal/currency"
	"subtrack/internal/db/generated"
	"subtrack/internal/platform/database"
	"subtrack/pkg/recurrence"
)

// Interval is the worker's scan cadence.
const Interval = time.Minute

// Options configures the worker's optional duties.
type Options struct {
	// ExchangeSource "frankfurter" enables the daily exchange-rate
	// refresh from the single free source (plan v1.1); "manual" (the
	// default) keeps the worker off the network entirely.
	ExchangeSource string
}

// Run blocks until ctx is done, ticking the worker every Interval
// (with an immediate first run so a restart catches up at once).
func Run(ctx context.Context, pool *pgxpool.Pool, log *slog.Logger, opts Options) error {
	ticker := time.NewTicker(Interval)
	defer ticker.Stop()
	log.Info("reminder worker started", "interval", Interval.String())

	currencySvc := currency.NewService(pool)
	var lastRefreshDay time.Time

	run := func() {
		advanced, expired, notified, err := Tick(ctx, pool)
		if err != nil {
			log.Error("reminder worker tick failed", "err", err)
			return
		}
		if advanced > 0 || expired > 0 || notified > 0 {
			log.Info("reminder worker tick",
				"advanced", advanced, "expired", expired, "notified", notified)
		}

		// Daily exchange-rate refresh, once per UTC day, opt-in.
		if opts.ExchangeSource == "frankfurter" {
			today := time.Now().UTC().Truncate(24 * time.Hour)
			if !lastRefreshDay.Equal(today) {
				if err := currencySvc.RefreshFrankfurterRates(ctx, log); err != nil {
					log.Error("exchange rate refresh failed", "err", err)
				} else {
					lastRefreshDay = today
				}
			}
		}
	}

	run()
	for {
		select {
		case <-ctx.Done():
			log.Info("reminder worker stopped")
			return nil
		case <-ticker.C:
			run()
		}
	}
}

// Tick performs one scan. It is safe to run concurrently with user
// requests: cycle math happens on values read in this tick and is
// written back through the same guarded query the manual renew path
// uses, and every write is idempotent.
func Tick(ctx context.Context, pool *pgxpool.Pool) (advanced, expired, notified int, err error) {
	advanced, err = advanceDue(ctx, pool)
	if err != nil {
		return 0, 0, 0, fmt.Errorf("advancing due subscriptions: %w", err)
	}

	n, err := generated.New(pool).ExpirePassedSubscriptions(ctx)
	if err != nil {
		return 0, 0, 0, fmt.Errorf("expiring passed subscriptions: %w", err)
	}
	expired = int(n)

	n, err = generated.New(pool).CreateDueNotifications(ctx)
	if err != nil {
		return 0, 0, 0, fmt.Errorf("creating due notifications: %w", err)
	}
	notified = int(n)
	return advanced, expired, notified, nil
}

// advanceDue moves every auto-renewing live subscription whose next
// billing date has passed forward by one cycle. Period math is the
// same pkg/recurrence rules the manual renew path uses — the worker
// never adds dates itself.
func advanceDue(ctx context.Context, pool *pgxpool.Pool) (int, error) {
	now := time.Now().UTC()
	rows, err := generated.New(pool).ListActiveSubscriptionIDsDue(ctx, database.TimeToPg(now))
	if err != nil {
		return 0, fmt.Errorf("listing due subscriptions: %w", err)
	}

	advanced := 0
	for i := range rows {
		row := rows[i]
		// Only auto-renewing subscriptions advance; cancelled and
		// non-renewing ones are expired by ExpirePassedSubscriptions.
		if !row.AutoRenew || row.CancelAtPeriodEnd {
			continue
		}
		if !row.CurrentPeriodEnd.Valid {
			continue
		}

		cycle := recurrence.Cycle{
			Interval: int(row.BillingInterval),
			Unit:     recurrence.Unit(row.BillingUnit),
		}
		if err := cycle.Validate(); err != nil {
			// Corrupt row: leave it; the expire step will park it.
			continue
		}

		anchor := row.AnchorDate.Time
		newStart := row.CurrentPeriodEnd.Time
		newEnd := recurrence.Next(anchor, cycle, newStart)
		// Catch up over multiple overdue cycles: advance until the next
		// billing lands in the future (a single step is not enough for
		// subscriptions that have been overdue for several cycles).
		for !newEnd.After(now) {
			newStart = newEnd
			newEnd = recurrence.Next(anchor, cycle, newStart)
		}

		err := generated.New(pool).SetSubscriptionPeriod(ctx, generated.SetSubscriptionPeriodParams{
			AnchorDate:        database.TimeToPg(anchor),
			PeriodStart:       database.TimeToPg(newStart),
			PeriodEnd:         database.TimeToPgPtr(&newEnd),
			NextBillingDate:   database.TimeToPgPtr(&newEnd),
			Status:            row.Status,
			CancelAtPeriodEnd: row.CancelAtPeriodEnd,
			ID:                row.ID,
			WorkspaceID:       row.WorkspaceID,
		})
		if err != nil {
			return advanced, fmt.Errorf("advancing subscription: %w", err)
		}
		advanced++
	}
	return advanced, nil
}
