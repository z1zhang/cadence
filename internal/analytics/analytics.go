// Package analytics computes the dashboard figures (plan §4.1, §4.9).
//
// The two statistics worlds are kept strictly apart:
//   - ACTUAL: SQL aggregates over confirmed payment records, using the
//     frozen exchange snapshots (base_amount). Subscription prices
//     never influence them.
//   - FORECAST: Go-side projection of live subscriptions through
//     pkg/recurrence. Payment records never influence them.
package analytics

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"cadence/internal/platform/httpserver"
	"cadence/internal/workspace"
	"cadence/pkg/money"
	"cadence/pkg/recurrence"
)

// Service computes analytics for a workspace.
type Service struct {
	db *gorm.DB
}

// NewService builds the service.
func NewService(db *gorm.DB) *Service {
	return &Service{db: db}
}

// MoneyByCurrency maps a currency code to an exact amount.
type MoneyByCurrency map[string]decimal.Decimal

// add accumulates amount into the currency bucket.
func (m MoneyByCurrency) add(currency string, amount decimal.Decimal) {
	m[currency] = m[currency].Add(amount)
}

// Overview is the dashboard payload. Costs are grouped per currency —
// v1 has no live rate table, so cross-currency sums are only valid for
// ACTUAL figures (which use frozen snapshots).
type Overview struct {
	LiveSubscriptions int64
	ExpiringSoon      int64
	// TotalSpent is the ACTUAL historical total in the workspace base
	// currency (charges minus refunds, snapshot-converted).
	TotalSpent decimal.Decimal
	// ActualByMonth is the ACTUAL monthly series (base currency),
	// oldest first, for the trailing window.
	ActualByMonth []MonthPoint
	// MonthlyCost / YearlyCost are normalized subscription costs per
	// original currency (Forecast-style, from live subscriptions).
	MonthlyCost MoneyByCurrency
	YearlyCost  MoneyByCurrency
	// ForecastByMonth projects future charges per original currency.
	ForecastByMonth []MonthPointByCurrency
	// ActualByCategory / ActualByCurrency break down ACTUAL spending.
	ActualByCategory []CategoryTotal
	ActualByCurrency MoneyByCurrency
}

// CategoryTotal is one category's actual spend. ID is nil for payments
// not attached to any category; ParentName is set when the category has
// a parent, so the UI can show "基础设施 · 域名".
type CategoryTotal struct {
	ID         *string
	Name       string
	ParentID   *string
	ParentName *string
	Total      decimal.Decimal
}

// MonthPoint is one month of the ACTUAL series (base currency).
type MonthPoint struct {
	Month time.Time
	Total decimal.Decimal
}

// MonthPointByCurrency is one month of the forecast series.
type MonthPointByCurrency struct {
	Month time.Time
	ByCur MoneyByCurrency
}

// windowMonths is how far back / forward the series reach.
const windowMonths = 12

// Overview computes the dashboard for the workspace.
func (s *Service) Overview(ctx context.Context, wsID uuid.UUID, now time.Time) (Overview, error) {
	var out Overview

	var live int64
	if err := s.db.WithContext(ctx).
		Table("cadence_subscription").
		Where("workspace_id = ? AND status IN ('trial', 'active')", wsID).
		Count(&live).Error; err != nil {
		return out, err
	}
	out.LiveSubscriptions = live

	// Expiring within 30 days.
	var expiring int64
	if err := s.db.WithContext(ctx).
		Table("cadence_subscription").
		Where(`workspace_id = ?
			AND status IN ('trial', 'active')
			AND current_period_end IS NOT NULL
			AND current_period_end >= ? AND current_period_end < ?`,
			wsID, now, now.AddDate(0, 0, 30)).
		Count(&expiring).Error; err != nil {
		return out, err
	}
	out.ExpiringSoon = expiring

	var totalRow struct {
		Total decimal.Decimal `gorm:"column:total"`
	}
	if err := s.db.WithContext(ctx).Raw(`
		SELECT COALESCE(SUM(
		    CASE WHEN record_type = 'charge'
		         THEN COALESCE(base_amount, amount)
		         ELSE -COALESCE(base_amount, amount) END
		), 0)::numeric AS total
		FROM cadence_subscription_bill
		WHERE workspace_id = ?`, wsID).
		Scan(&totalRow).Error; err != nil {
		return out, err
	}
	out.TotalSpent = totalRow.Total

	// ACTUAL trailing 12 months.
	var actualRows []struct {
		Month time.Time       `gorm:"column:month"`
		Total decimal.Decimal `gorm:"column:total"`
	}
	if err := s.db.WithContext(ctx).Raw(`
		SELECT date_trunc('month', paid_at)::date AS month,
		       COALESCE(SUM(
		           CASE WHEN record_type = 'charge'
		                THEN COALESCE(base_amount, amount)
		                ELSE -COALESCE(base_amount, amount) END
		       ), 0)::numeric AS total
		FROM cadence_subscription_bill
		WHERE workspace_id = ? AND paid_at >= ?
		GROUP BY 1
		ORDER BY 1`, wsID, now.AddDate(0, -windowMonths, 0)).
		Scan(&actualRows).Error; err != nil {
		return out, err
	}
	out.ActualByMonth = make([]MonthPoint, 0, len(actualRows))
	for i := range actualRows {
		out.ActualByMonth = append(out.ActualByMonth, MonthPoint{
			Month: actualRows[i].Month,
			Total: actualRows[i].Total,
		})
	}

	var byCategory []struct {
		ID         *string         `gorm:"column:category_id"`
		Name       string          `gorm:"column:category"`
		ParentID   *string         `gorm:"column:parent_id"`
		ParentName *string         `gorm:"column:parent_name"`
		Total      decimal.Decimal `gorm:"column:total"`
	}
	// Keyed by category id (not name) so renaming a category keeps its
	// history, and carrying the parent lets the UI roll up 基础设施 → 域名/ECS/OSS.
	// The uncategorized bucket has no id and an empty name: the client
	// labels it in the user's language.
	if err := s.db.WithContext(ctx).Raw(`
		SELECT c.id::text AS category_id,
		       COALESCE(c.name, '') AS category,
		       c.parent_id::text AS parent_id,
		       p.name AS parent_name,
		       COALESCE(SUM(
		           CASE WHEN pr.record_type = 'charge'
		                THEN COALESCE(pr.base_amount, pr.amount)
		                ELSE -COALESCE(pr.base_amount, pr.amount) END
		       ), 0)::numeric AS total
		FROM cadence_subscription_bill pr
		LEFT JOIN cadence_subscription s ON s.id = pr.subscription_id
		LEFT JOIN cadence_dictionary_item c
		       ON c.id = s.category_id AND c.kind = 'subscription_category'
		LEFT JOIN cadence_dictionary_item p
		       ON p.id = c.parent_id AND p.kind = 'subscription_category'
		WHERE pr.workspace_id = ?
		GROUP BY c.id, c.name, c.parent_id, p.name
		ORDER BY 5 DESC`, wsID).Scan(&byCategory).Error; err != nil {
		return out, err
	}
	out.ActualByCategory = make([]CategoryTotal, 0, len(byCategory))
	for i := range byCategory {
		// A fully refunded category nets to zero — noise in the breakdown.
		if byCategory[i].Total.IsZero() {
			continue
		}
		out.ActualByCategory = append(out.ActualByCategory, CategoryTotal{
			ID:         byCategory[i].ID,
			Name:       byCategory[i].Name,
			ParentID:   byCategory[i].ParentID,
			ParentName: byCategory[i].ParentName,
			Total:      byCategory[i].Total,
		})
	}

	var byCurrency []struct {
		Currency string          `gorm:"column:currency"`
		Total    decimal.Decimal `gorm:"column:total"`
	}
	if err := s.db.WithContext(ctx).Raw(`
		SELECT pr.currency AS currency,
		       COALESCE(SUM(
		           CASE WHEN pr.record_type = 'charge' THEN pr.amount ELSE -pr.amount END
		       ), 0)::numeric AS total
		FROM cadence_subscription_bill pr
		WHERE pr.workspace_id = ?
		GROUP BY 1
		ORDER BY 2 DESC`, wsID).Scan(&byCurrency).Error; err != nil {
		return out, err
	}
	out.ActualByCurrency = MoneyByCurrency{}
	for i := range byCurrency {
		out.ActualByCurrency[byCurrency[i].Currency] = byCurrency[i].Total
	}

	// FORECAST side: live subscriptions (auto-renew or manual), per
	// original currency. Manual renewals are still expected recurring
	// costs; only a scheduled cancellation removes a row.
	var costs []struct {
		Amount            decimal.Decimal `gorm:"column:amount"`
		Currency          string          `gorm:"column:currency"`
		BillingInterval   int             `gorm:"column:billing_interval"`
		BillingUnit       string          `gorm:"column:billing_unit"`
		CurrentPeriodEnd  *time.Time      `gorm:"column:current_period_end"`
		CancelAtPeriodEnd bool            `gorm:"column:cancel_at_period_end"`
	}
	if err := s.db.WithContext(ctx).Raw(`
		SELECT amount, currency, billing_interval, billing_unit,
		       current_period_end, cancel_at_period_end
		FROM cadence_subscription
		WHERE workspace_id = ? AND status IN ('trial', 'active')
		  AND NOT permanent`,
		wsID).Scan(&costs).Error; err != nil {
		return out, err
	}

	out.MonthlyCost = MoneyByCurrency{}
	out.YearlyCost = MoneyByCurrency{}
	forecast := map[time.Time]MoneyByCurrency{}
	until := now.AddDate(0, windowMonths, 0)

	for i := range costs {
		row := costs[i]
		cycle := recurrence.Cycle{Interval: row.BillingInterval, Unit: recurrence.Unit(row.BillingUnit)}
		if err := cycle.Validate(); err != nil {
			continue
		}
		out.MonthlyCost.add(row.Currency, recurrence.NormalizeMonthly(row.Amount, cycle))
		out.YearlyCost.add(row.Currency, recurrence.NormalizeYearly(row.Amount, cycle))

		if row.CancelAtPeriodEnd {
			continue
		}
		if row.CurrentPeriodEnd == nil {
			continue
		}
		next := row.CurrentPeriodEnd.UTC()
		for next.Before(now) {
			next = recurrence.Nth(next, cycle, 1)
		}
		// Count at most one occurrence per month bucket.
		seen := map[time.Time]bool{}
		for next.Before(until) {
			bucket := time.Date(next.Year(), next.Month(), 1, 0, 0, 0, 0, time.UTC)
			if seen[bucket] {
				next = recurrence.Nth(next, cycle, 1)
				continue
			}
			seen[bucket] = true
			if forecast[bucket] == nil {
				forecast[bucket] = MoneyByCurrency{}
			}
			forecast[bucket].add(row.Currency, row.Amount)
			next = recurrence.Nth(next, cycle, 1)
		}
	}

	out.ForecastByMonth = make([]MonthPointByCurrency, 0, len(forecast))
	for m := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC); m.Before(until); m = m.AddDate(0, 1, 0) {
		if by, ok := forecast[m]; ok {
			out.ForecastByMonth = append(out.ForecastByMonth, MonthPointByCurrency{Month: m, ByCur: by})
		}
	}

	return out, nil
}

// ---------- handler ----------

// Handler exposes /analytics/overview (plan §8.6).
type Handler struct {
	svc *Service
	log *slog.Logger
}

// NewHandler builds the handler.
func NewHandler(svc *Service, log *slog.Logger) *Handler {
	return &Handler{svc: svc, log: log}
}

// Routes mounts analytics endpoints.
func (h *Handler) Routes(r chi.Router) {
	r.Get("/analytics/overview", h.overview)
}

// moneyString rounds one amount for display in the given currency.
// StringFixed keeps the trailing zeros: decimal.String() trims them, which
// would render 20.00 as "20" and 1715.6425 as "1715.6425".
func moneyString(d decimal.Decimal, currency string) string {
	exp := money.Exponent(currency)
	return d.Round(exp).StringFixed(exp)
}

// moneyJSON serializes amounts for display: normalized costs carry the
// 20-digit precision of the cycle math, so round to the currency's minor
// units (79.060833… → "79.06").
func moneyJSON(m MoneyByCurrency) map[string]string {
	out := make(map[string]string, len(m))
	for cur, amount := range m {
		out[cur] = moneyString(amount, cur)
	}
	return out
}

func (h *Handler) overview(w http.ResponseWriter, r *http.Request) {
	auth, ok := workspace.FromContext(r.Context())
	if !ok {
		httpserver.RespondError(w, r, h.log, workspace.ErrNoScope)
		return
	}
	ov, err := h.svc.Overview(r.Context(), auth.Workspace.ID, time.Now().UTC())
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}

	base := auth.Workspace.BaseCurrency

	actualByMonth := make([]map[string]any, len(ov.ActualByMonth))
	for i, p := range ov.ActualByMonth {
		actualByMonth[i] = map[string]any{
			"month": p.Month.Format("2006-01"),
			"total": moneyString(p.Total, base),
		}
	}
	forecastByMonth := make([]map[string]any, len(ov.ForecastByMonth))
	for i, p := range ov.ForecastByMonth {
		forecastByMonth[i] = map[string]any{
			"month":       p.Month.Format("2006-01"),
			"by_currency": moneyJSON(p.ByCur),
		}
	}
	byCategory := make([]map[string]any, len(ov.ActualByCategory))
	for i, c := range ov.ActualByCategory {
		row := map[string]any{"name": c.Name, "total": moneyString(c.Total, base)}
		if c.ID != nil {
			row["id"] = *c.ID
		}
		if c.ParentID != nil {
			row["parent_id"] = *c.ParentID
		}
		if c.ParentName != nil {
			row["parent_name"] = *c.ParentName
		}
		byCategory[i] = row
	}

	httpserver.WriteJSON(w, http.StatusOK, map[string]any{
		// ACTUAL — from retained payment records only.
		"actual": map[string]any{
			"total_spent":   moneyString(ov.TotalSpent, base),
			"by_month":      actualByMonth,
			"by_category":   byCategory,
			"by_currency":   moneyJSON(ov.ActualByCurrency),
			"base_currency": base,
		},
		// FORECAST — from live subscriptions and cycle rules only.
		"forecast": map[string]any{
			"monthly_cost_by_currency": moneyJSON(ov.MonthlyCost),
			"yearly_cost_by_currency":  moneyJSON(ov.YearlyCost),
			"by_month":                 forecastByMonth,
		},
		"live_subscriptions": ov.LiveSubscriptions,
		"expiring_soon":      ov.ExpiringSoon,
	})
}
