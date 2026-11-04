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
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"
	"log/slog"
	"net/http"

	"subtrack/internal/db/generated"
	"subtrack/internal/platform/database"
	"subtrack/internal/platform/httpserver"
	"subtrack/internal/workspace"
	"subtrack/pkg/recurrence"
)

// Service computes analytics for a workspace.
type Service struct {
	pool *pgxpool.Pool
}

// NewService builds the service.
func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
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
	ActualByCategory map[string]decimal.Decimal
	ActualByCurrency MoneyByCurrency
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
	q := generated.New(s.pool)
	pgWS := database.PgUUID(wsID)

	var out Overview

	live, err := q.CountLiveSubscriptions(ctx, pgWS)
	if err != nil {
		return out, err
	}
	out.LiveSubscriptions = live

	// Expiring within 30 days.
	expiring, err := q.CountExpiringBetween(ctx, generated.CountExpiringBetweenParams{
		WorkspaceID:        pgWS,
		CurrentPeriodEnd:   ts(now),
		CurrentPeriodEnd_2: ts(now.AddDate(0, 0, 30)),
	})
	if err != nil {
		return out, err
	}
	out.ExpiringSoon = expiring

	total, err := q.TotalSpent(ctx, pgWS)
	if err != nil {
		return out, err
	}
	out.TotalSpent = total

	// ACTUAL trailing 12 months.
	actualRows, err := q.ActualByMonth(ctx, generated.ActualByMonthParams{
		WorkspaceID: pgWS,
		PaidAt:      ts(now.AddDate(0, -windowMonths, 0)),
	})
	if err != nil {
		return out, err
	}
	out.ActualByMonth = make([]MonthPoint, 0, len(actualRows))
	for i := range actualRows {
		out.ActualByMonth = append(out.ActualByMonth, MonthPoint{
			Month: actualRows[i].Month.Time,
			Total: actualRows[i].Total,
		})
	}

	byCategory, err := q.ActualByCategory(ctx, pgWS)
	if err != nil {
		return out, err
	}
	out.ActualByCategory = make(map[string]decimal.Decimal, len(byCategory))
	for i := range byCategory {
		out.ActualByCategory[byCategory[i].Category] = byCategory[i].Total
	}

	byCurrency, err := q.ActualByCurrency(ctx, pgWS)
	if err != nil {
		return out, err
	}
	out.ActualByCurrency = MoneyByCurrency{}
	for i := range byCurrency {
		out.ActualByCurrency[byCurrency[i].Currency] = byCurrency[i].Total
	}

	// FORECAST side: live subscriptions, per original currency.
	costs, err := q.ListLiveSubscriptionCosts(ctx, pgWS)
	if err != nil {
		return out, err
	}

	out.MonthlyCost = MoneyByCurrency{}
	out.YearlyCost = MoneyByCurrency{}
	forecast := map[time.Time]MoneyByCurrency{}
	until := now.AddDate(0, windowMonths, 0)

	for i := range costs {
		row := costs[i]
		cycle := recurrence.Cycle{Interval: int(row.BillingInterval), Unit: recurrence.Unit(row.BillingUnit)}
		if err := cycle.Validate(); err != nil {
			continue
		}
		live := row.AutoRenew && !row.CancelAtPeriodEnd
		out.MonthlyCost.add(row.Currency, recurrence.NormalizeMonthly(row.Amount, cycle))
		out.YearlyCost.add(row.Currency, recurrence.NormalizeYearly(row.Amount, cycle))

		if !live {
			continue
		}
		anchor := row.AnchorDate.Time
		// Count at most one occurrence per month bucket.
		seen := map[time.Time]bool{}
		for _, occ := range recurrence.Occurrences(anchor, cycle, now, until) {
			bucket := time.Date(occ.Year(), occ.Month(), 1, 0, 0, 0, 0, time.UTC)
			if seen[bucket] {
				continue
			}
			seen[bucket] = true
			if forecast[bucket] == nil {
				forecast[bucket] = MoneyByCurrency{}
			}
			forecast[bucket].add(row.Currency, row.Amount)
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

func ts(t time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: t.UTC(), Valid: true}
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

func moneyJSON(m MoneyByCurrency) map[string]string {
	out := make(map[string]string, len(m))
	for cur, amount := range m {
		out[cur] = amount.String()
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

	actualByMonth := make([]map[string]any, len(ov.ActualByMonth))
	for i, p := range ov.ActualByMonth {
		actualByMonth[i] = map[string]any{
			"month": p.Month.Format("2006-01"),
			"total": p.Total.String(),
		}
	}
	forecastByMonth := make([]map[string]any, len(ov.ForecastByMonth))
	for i, p := range ov.ForecastByMonth {
		forecastByMonth[i] = map[string]any{
			"month":       p.Month.Format("2006-01"),
			"by_currency": moneyJSON(p.ByCur),
		}
	}
	byCategory := make(map[string]string, len(ov.ActualByCategory))
	for cat, amount := range ov.ActualByCategory {
		byCategory[cat] = amount.String()
	}

	httpserver.WriteJSON(w, http.StatusOK, map[string]any{
		// ACTUAL — from confirmed payments only.
		"actual": map[string]any{
			"total_spent":   ov.TotalSpent.String(),
			"by_month":      actualByMonth,
			"by_category":   byCategory,
			"by_currency":   moneyJSON(ov.ActualByCurrency),
			"base_currency": auth.Workspace.BaseCurrency,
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
