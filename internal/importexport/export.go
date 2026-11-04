// Package importexport implements data portability (plan §4.10): v1
// ships full JSON export; import follows in Phase 3.
package importexport

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"subtrack/internal/db/generated"
	"subtrack/internal/payment"
	"subtrack/internal/platform/database"
	"subtrack/internal/platform/httpserver"
	"subtrack/internal/workspace"
)

// Handler exposes /import-export endpoints.
type Handler struct {
	pool *pgxpool.Pool
	log  *slog.Logger
}

// NewHandler builds the handler.
func NewHandler(pool *pgxpool.Pool, log *slog.Logger) *Handler {
	return &Handler{pool: pool, log: log}
}

// Routes mounts the endpoints.
func (h *Handler) Routes(r chi.Router) {
	r.Get("/import-export/export", h.export)
}

// exportData is the full-workspace snapshot. Money and dates keep
// their exact wire formats; nothing is floatified.
type exportData struct {
	FormatVersion  int              `json:"format_version"`
	Workspace      map[string]any   `json:"workspace"`
	Categories     []map[string]any `json:"categories"`
	PaymentMethods []map[string]any `json:"payment_methods"`
	Subscriptions  []map[string]any `json:"subscriptions"`
	Payments       []map[string]any `json:"payments"`
}

const exportFormatVersion = 1

// listAll paginates through every row of a list endpoint.
func listAll[T any, P any](
	ctx context.Context,
	fetch func(ctx context.Context, params P) ([]T, error),
	params func(offset int32) P,
) ([]T, error) {
	var out []T
	for offset := int32(0); ; offset += 100 {
		rows, err := fetch(ctx, params(offset))
		if err != nil {
			return nil, err
		}
		out = append(out, rows...)
		if len(rows) < 100 {
			return out, nil
		}
	}
}

func (h *Handler) export(w http.ResponseWriter, r *http.Request) {
	auth, ok := workspace.FromContext(r.Context())
	if !ok {
		httpserver.RespondError(w, r, h.log, workspace.ErrNoScope)
		return
	}
	wsID := auth.Workspace.ID
	q := generated.New(h.pool)
	pgWS := database.PgUUID(wsID)

	wsRow, err := q.GetWorkspaceByID(r.Context(), pgWS)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}

	categories, err := q.ListCategories(r.Context(), pgWS)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	methods, err := q.ListPaymentMethods(r.Context(), pgWS)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	subs, err := listAll(r.Context(), q.ListSubscriptions, func(offset int32) generated.ListSubscriptionsParams {
		return generated.ListSubscriptionsParams{
			WorkspaceID: pgWS, SortBy: "created_at", Limit: 100, Offset: offset,
		}
	})
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	payments, err := listAll(r.Context(), q.ListPayments, func(offset int32) generated.ListPaymentsParams {
		return generated.ListPaymentsParams{WorkspaceID: pgWS, Limit: 100, Offset: offset}
	})
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}

	data := exportData{
		FormatVersion: exportFormatVersion,
		Workspace: map[string]any{
			"id":            wsRow.ID.String(),
			"name":          wsRow.Name,
			"type":          wsRow.Type,
			"base_currency": wsRow.BaseCurrency,
			"timezone":      wsRow.Timezone,
		},
	}
	for i := range categories {
		c := categories[i]
		data.Categories = append(data.Categories, map[string]any{
			"id": c.ID.String(), "name": c.Name, "icon": c.Icon, "color": c.Color,
			"sort_order": c.SortOrder, "is_system": c.IsSystem,
		})
	}
	for i := range methods {
		m := methods[i]
		data.PaymentMethods = append(data.PaymentMethods, map[string]any{
			"id": m.ID.String(), "name": m.Name, "description": m.Description,
			"sort_order": m.SortOrder, "is_system": m.IsSystem,
		})
	}
	for i := range subs {
		s := subs[i]
		row := map[string]any{
			"id": s.ID.String(), "name": s.Name, "description": s.Description,
			"amount": s.Amount.String(), "currency": s.Currency,
			"billing_interval": s.BillingInterval, "billing_unit": s.BillingUnit,
			"start_date":  s.StartDate.Time.UTC().Format("2006-01-02T15:04:05Z07:00"),
			"anchor_date": s.AnchorDate.Time.UTC().Format("2006-01-02T15:04:05Z07:00"),
			"auto_renew":  s.AutoRenew, "cancel_at_period_end": s.CancelAtPeriodEnd,
			"status": s.Status, "notes": s.Notes,
		}
		if s.CategoryID.Valid {
			row["category_id"] = s.CategoryID.String()
		}
		if s.PaymentMethodID.Valid {
			row["payment_method_id"] = s.PaymentMethodID.String()
		}
		if s.CurrentPeriodEnd.Valid {
			row["current_period_end"] = s.CurrentPeriodEnd.Time.UTC().Format("2006-01-02T15:04:05Z07:00")
		}
		if s.NextBillingDate.Valid {
			row["next_billing_date"] = s.NextBillingDate.Time.UTC().Format("2006-01-02T15:04:05Z07:00")
		}
		if s.TrialEnd.Valid {
			row["trial_end"] = s.TrialEnd.Time.UTC().Format("2006-01-02T15:04:05Z07:00")
		}
		data.Subscriptions = append(data.Subscriptions, row)
	}
	for i := range payments {
		p := payments[i]
		row := map[string]any{
			"id": p.ID.String(), "record_type": p.RecordType,
			"amount": p.Amount.String(), "currency": p.Currency,
			"paid_at": p.PaidAt.Time.UTC().Format("2006-01-02T15:04:05Z07:00"),
			"status":  p.Status, "notes": p.Notes,
		}
		if p.SubscriptionID.Valid {
			row["subscription_id"] = p.SubscriptionID.String()
		}
		if p.ParentPaymentID.Valid {
			row["parent_payment_id"] = p.ParentPaymentID.String()
		}
		if p.BaseAmount.Valid {
			row["base_amount"] = payment.DecNum(p.BaseAmount).String()
		}
		if p.BaseCurrency != nil {
			row["base_currency"] = *p.BaseCurrency
		}
		if p.ExchangeRate.Valid {
			row["exchange_rate"] = payment.DecNum(p.ExchangeRate).String()
		}
		data.Payments = append(data.Payments, row)
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="subtrack-export.json"`)
	httpserver.WriteJSON(w, http.StatusOK, data)
}
