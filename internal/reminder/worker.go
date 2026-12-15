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
// The cadence lives in internal/scheduler, which calls Tick every minute
// (and elects a single runner so several processes never double-tick).
package reminder

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"cadence/pkg/recurrence"
)

// Tick performs one full scan (advance + expire + notify). It is safe to
// run concurrently with user requests: cycle math happens on values read
// in this tick and is written back through the same guarded query the
// manual renew path uses, and every write is idempotent.
func Tick(ctx context.Context, db *gorm.DB) (advanced, expired, notified int, err error) {
	advanced, expired, err = TickAdvance(ctx, db)
	if err != nil {
		return 0, 0, 0, err
	}
	notified, err = TickNotify(ctx, db)
	if err != nil {
		return advanced, expired, 0, err
	}
	return advanced, expired, notified, nil
}

// TickAdvance moves due cycles forward and expires ended subscriptions.
// Split from TickNotify so a job can keep dates fresh on every tick while
// only creating notifications at the configured time of day.
func TickAdvance(ctx context.Context, db *gorm.DB) (advanced, expired int, err error) {
	advanced, err = advanceDue(ctx, db)
	if err != nil {
		return 0, 0, fmt.Errorf("advancing due subscriptions: %w", err)
	}

	res := db.WithContext(ctx).
		Table("cadence_subscription").
		Where(`status IN ('trial', 'active')
			AND current_period_end IS NOT NULL
			AND current_period_end < now()
			AND (next_billing_date IS NULL OR next_billing_date <= now())`).
		Updates(map[string]any{
			"status":            "expired",
			"next_billing_date": nil,
			"updated_at":        time.Now().UTC(),
		})
	if res.Error != nil {
		return 0, 0, fmt.Errorf("expiring passed subscriptions: %w", res.Error)
	}
	expired = int(res.RowsAffected)
	return advanced, expired, nil
}

// TickNotify creates the reminder notifications that are due. The insert is
// idempotent (natural-key ON CONFLICT), so calling it often is cheap and
// never duplicates a reminder.
func TickNotify(ctx context.Context, db *gorm.DB) (notified int, err error) {
	res := db.WithContext(ctx).Exec(`
		INSERT INTO cadence_notification_log (workspace_id, subscription_id, period_end,
		                               rule_offset_days, amount, currency)
		SELECT s.workspace_id, s.id, s.current_period_end, r.offset_days, s.amount, s.currency
		FROM cadence_subscription s
		JOIN cadence_reminder_rule r
		  ON r.workspace_id = s.workspace_id AND r.enabled
		WHERE s.status IN ('trial', 'active')
		  AND s.current_period_end IS NOT NULL
		  AND s.pending_renewals = 0
		  AND s.current_period_end > now()
		  AND s.current_period_end <= now() + make_interval(days => r.offset_days)
		ON CONFLICT DO NOTHING`)
	if res.Error != nil {
		return 0, fmt.Errorf("creating due notifications: %w", res.Error)
	}
	return int(res.RowsAffected), nil
}

// dueSubscription is the narrow projection the advance step needs.
type dueSubscription struct {
	ID                 uuid.UUID  `gorm:"column:id"`
	WorkspaceID        uuid.UUID  `gorm:"column:workspace_id"`
	NextBillingDate    *time.Time `gorm:"column:next_billing_date"`
	CurrentPeriodStart time.Time  `gorm:"column:current_period_start"`
	CurrentPeriodEnd   *time.Time `gorm:"column:current_period_end"`
	AnchorDate         time.Time  `gorm:"column:anchor_date"`
	BillingInterval    int        `gorm:"column:billing_interval"`
	BillingUnit        string     `gorm:"column:billing_unit"`
	Status             string     `gorm:"column:status"`
	AutoRenew          bool       `gorm:"column:auto_renew"`
	CancelAtPeriodEnd  bool       `gorm:"column:cancel_at_period_end"`
	PendingRenewals    int        `gorm:"column:pending_renewals"`
}

// advanceDue moves due periods forward. Auto-renewing subscriptions keep
// advancing; manual/cancelled ones advance only through periods already
// paid ahead (pending_renewals). Each advanced cycle consumes one queued
// renewal when present. Period math is the same pkg/recurrence rules the
// manual renew path uses — the worker never adds dates itself.
func advanceDue(ctx context.Context, db *gorm.DB) (int, error) {
	now := time.Now().UTC()
	var rows []dueSubscription
	err := db.WithContext(ctx).
		Table("cadence_subscription").
		Select(`id, workspace_id, next_billing_date, current_period_start,
		        current_period_end, anchor_date, billing_interval, billing_unit,
		        status, auto_renew, cancel_at_period_end, pending_renewals`).
		Where(`status IN ('trial', 'active')
			AND (
				(next_billing_date IS NOT NULL AND next_billing_date <= ?)
				OR (pending_renewals > 0 AND current_period_end IS NOT NULL AND current_period_end <= ?)
			)`, now, now).
		Order("next_billing_date").
		Scan(&rows).Error
	if err != nil {
		return 0, fmt.Errorf("listing due subscriptions: %w", err)
	}

	advanced := 0
	for i := range rows {
		row := rows[i]
		if row.CurrentPeriodEnd == nil {
			continue
		}
		autoActive := row.AutoRenew && !row.CancelAtPeriodEnd
		autoDue := autoActive && row.NextBillingDate != nil && !row.NextBillingDate.After(now)
		pending := row.PendingRenewals
		if pending < 0 {
			pending = 0
		}
		pendingDue := pending > 0 && !row.CurrentPeriodEnd.After(now)
		if !autoDue && !pendingDue {
			continue
		}

		cycle := recurrence.Cycle{
			Interval: row.BillingInterval,
			Unit:     recurrence.Unit(row.BillingUnit),
		}
		if err := cycle.Validate(); err != nil {
			// Corrupt row: leave it; the expire step will park it.
			continue
		}

		anchor := row.AnchorDate
		currentStart := row.CurrentPeriodStart
		currentEnd := *row.CurrentPeriodEnd
		advancedCycles := 0
		if autoActive {
			// Catch up over multiple overdue cycles: advance until the next
			// billing lands in the future.
			for {
				nextStart := currentEnd
				nextEnd := recurrence.Next(anchor, cycle, nextStart)
				if pending > 0 {
					pending--
				}
				currentStart = nextStart
				currentEnd = nextEnd
				advancedCycles++
				if currentEnd.After(now) {
					break
				}
			}
		} else {
			// Manual/cancelled subscriptions only continue through periods
			// the user already paid ahead for.
			for pending > 0 && !currentEnd.After(now) {
				nextStart := currentEnd
				nextEnd := recurrence.Next(anchor, cycle, nextStart)
				pending--
				currentStart = nextStart
				currentEnd = nextEnd
				advancedCycles++
			}
		}
		if advancedCycles == 0 {
			continue
		}
		var nextBilling any
		if autoActive {
			nextBilling = currentEnd
		}

		res := db.WithContext(ctx).
			Table("cadence_subscription").
			Where("id = ? AND workspace_id = ?", row.ID, row.WorkspaceID).
			Updates(map[string]any{
				"anchor_date":          anchor,
				"current_period_start": currentStart,
				"current_period_end":   currentEnd,
				"next_billing_date":    nextBilling,
				"pending_renewals":     pending,
				"status":               row.Status,
				"cancel_at_period_end": row.CancelAtPeriodEnd,
				"updated_at":           time.Now().UTC(),
			})
		if res.Error != nil {
			return advanced, fmt.Errorf("advancing subscription: %w", res.Error)
		}
		advanced++
	}
	return advanced, nil
}
