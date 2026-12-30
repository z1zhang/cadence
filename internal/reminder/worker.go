// Package reminder runs the background billing-cycle worker (plan
// §4.8, Task 14): it advances cycles whose current period has passed,
// expires ended subscriptions and creates in-app renewal reminders.
//
// Every step is idempotent:
//   - advancing moves current_period_end into the future, so a second
//     run finds nothing to do;
//   - expiring only touches rows whose period is still in the past;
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
			AND current_period_end < now()`).
		Updates(map[string]any{
			"status":     "expired",
			"updated_at": time.Now().UTC(),
		})
	if res.Error != nil {
		return 0, 0, fmt.Errorf("expiring passed subscriptions: %w", res.Error)
	}
	expired = int(res.RowsAffected)
	return advanced, expired, nil
}

// TickNotify creates the reminder notifications for the effective coverage
// end (running period end or the newest cycle bill, whichever is later). The
// insert is idempotent (natural-key ON CONFLICT), so calling it often is
// cheap and never duplicates a reminder.
func TickNotify(ctx context.Context, db *gorm.DB) (notified int, err error) {
	res := db.WithContext(ctx).Exec(`
		INSERT INTO cadence_notification_log (workspace_id, subscription_id, period_end,
		                               rule_offset_days, amount, currency)
		SELECT s.workspace_id, s.id, coverage.period_end, r.offset_days, s.amount, s.currency
		FROM cadence_subscription s
		JOIN LATERAL (
			SELECT GREATEST(
				s.current_period_end,
				COALESCE(MAX(b.billing_period_end), s.current_period_end)
			) AS period_end
			FROM cadence_subscription_bill b
			WHERE b.workspace_id = s.workspace_id
			  AND b.subscription_id = s.id
			  AND b.record_type = 'charge'
			  AND b.billing_kind = 'cycle'
			  AND b.billing_period_end IS NOT NULL
		) coverage ON true
		JOIN cadence_reminder_rule r
		  ON r.workspace_id = s.workspace_id AND r.enabled
		WHERE s.status IN ('trial', 'active')
		  AND NOT s.permanent
		  AND s.current_period_end IS NOT NULL
		  AND coverage.period_end > now()
		  AND coverage.period_end <= now() + make_interval(days => r.offset_days)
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
	CurrentPeriodStart time.Time  `gorm:"column:current_period_start"`
	CurrentPeriodEnd   *time.Time `gorm:"column:current_period_end"`
	AnchorDate         time.Time  `gorm:"column:anchor_date"`
	BillingInterval    int        `gorm:"column:billing_interval"`
	BillingUnit        string     `gorm:"column:billing_unit"`
	Status             string     `gorm:"column:status"`
	AutoRenew          bool       `gorm:"column:auto_renew"`
	CancelAtPeriodEnd  bool       `gorm:"column:cancel_at_period_end"`
}

type futureBill struct {
	SubscriptionID uuid.UUID `gorm:"column:subscription_id"`
	Start          time.Time `gorm:"column:billing_period_start"`
	End            time.Time `gorm:"column:billing_period_end"`
}

// advanceDue moves due periods forward. Confirmed future cycle bills are
// authoritative coverage and are consumed first; with no future bill, an
// auto-renewing subscription advances by its recurrence rules while manual or
// cancelled subscriptions remain for expiry. Period math uses pkg/recurrence.
func advanceDue(ctx context.Context, db *gorm.DB) (int, error) {
	now := time.Now().UTC()
	var rows []dueSubscription
	err := db.WithContext(ctx).
		Table("cadence_subscription").
		Select(`id, workspace_id, current_period_start,
		        current_period_end, anchor_date, billing_interval, billing_unit,
		        status, auto_renew, cancel_at_period_end`).
		Where(`status IN ('trial', 'active')
			AND current_period_end IS NOT NULL
			AND current_period_end <= ?`, now).
		Order("current_period_end").
		Scan(&rows).Error
	if err != nil {
		return 0, fmt.Errorf("listing due subscriptions: %w", err)
	}
	if len(rows) == 0 {
		return 0, nil
	}

	ids := make([]uuid.UUID, 0, len(rows))
	for i := range rows {
		ids = append(ids, rows[i].ID)
	}
	var bills []futureBill
	if err := db.WithContext(ctx).
		Table("cadence_subscription_bill").
		Select("subscription_id, billing_period_start, billing_period_end").
		Where(`subscription_id IN ? AND record_type = 'charge'
			AND billing_kind = 'cycle' AND billing_period_start IS NOT NULL
			AND billing_period_end IS NOT NULL AND billing_period_end > ?`, ids, now).
		Order("subscription_id, billing_period_start, billing_period_end").
		Scan(&bills).Error; err != nil {
		return 0, fmt.Errorf("listing future billed coverage: %w", err)
	}
	nextBillBySub := make(map[uuid.UUID]futureBill, len(bills))
	for i := range bills {
		if _, exists := nextBillBySub[bills[i].SubscriptionID]; !exists {
			nextBillBySub[bills[i].SubscriptionID] = bills[i]
		}
	}

	advanced := 0
	for i := range rows {
		row := rows[i]
		if row.CurrentPeriodEnd == nil {
			continue
		}
		autoActive := row.AutoRenew && !row.CancelAtPeriodEnd

		anchor := row.AnchorDate
		currentStart := row.CurrentPeriodStart
		currentEnd := *row.CurrentPeriodEnd
		advancedCycles := 0
		if bill, ok := nextBillBySub[row.ID]; ok {
			currentStart = bill.Start
			currentEnd = bill.End
			advancedCycles = 1
		} else if autoActive {
			cycle := recurrence.Cycle{
				Interval: row.BillingInterval,
				Unit:     recurrence.Unit(row.BillingUnit),
			}
			if err := cycle.Validate(); err != nil {
				// Corrupt row: leave it; the expire step will park it.
				continue
			}
			// Catch up over multiple overdue cycles: advance until the next
			// billing lands in the future.
			for {
				nextStart := currentEnd
				nextEnd := recurrence.Next(anchor, cycle, nextStart)
				currentStart = nextStart
				currentEnd = nextEnd
				advancedCycles++
				if currentEnd.After(now) {
					break
				}
			}
		} else {
			// Manual/cancelled subscriptions with no future billed coverage
			// are parked as expired by the following step.
			continue
		}
		if advancedCycles == 0 {
			continue
		}
		res := db.WithContext(ctx).
			Table("cadence_subscription").
			Where("id = ? AND workspace_id = ?", row.ID, row.WorkspaceID).
			Updates(map[string]any{
				"current_period_start": currentStart,
				"current_period_end":   currentEnd,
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
