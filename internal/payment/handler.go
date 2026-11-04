package payment

import (
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"subtrack/internal/platform/httpserver"
	"subtrack/internal/workspace"
	pkgerrors "subtrack/pkg/errors"
)

// Handler exposes the payment endpoints (plan §8.4).
type Handler struct {
	svc *Service
	log *slog.Logger
}

// NewHandler builds the handler.
func NewHandler(svc *Service, log *slog.Logger) *Handler {
	return &Handler{svc: svc, log: log}
}

// Routes mounts the payment endpoints. Requires auth + workspace scope.
func (h *Handler) Routes(r chi.Router) {
	r.Get("/payments", h.list)
	r.Post("/payments", h.create)
	r.Post("/payments/refunds", h.createRefund)
	r.Get("/payments/{id}", h.get)
	r.Patch("/payments/{id}", h.updateMetadata)
	r.Delete("/payments/{id}", h.void)
}

func (h *Handler) scope(r *http.Request) (uuid.UUID, error) {
	auth, ok := workspace.FromContext(r.Context())
	if !ok {
		return uuid.Nil, pkgerrors.ErrForbidden
	}
	return auth.Workspace.ID, nil
}

func (h *Handler) parseID(r *http.Request) (uuid.UUID, error) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return uuid.Nil, pkgerrors.ErrValidation.WithDetails(
			pkgerrors.Field("id", "must be a UUID"))
	}
	return id, nil
}

// payload renders a payment; amounts are strings on the wire (§8.8).
func payload(p Payment) map[string]any {
	out := map[string]any{
		"id":           p.ID.String(),
		"workspace_id": p.WorkspaceID.String(),
		"record_type":  p.RecordType,
		"amount":       p.Amount.String(),
		"currency":     p.Currency,
		"paid_at":      p.PaidAt.UTC().Format(time.RFC3339),
		"status":       p.Status,
		"notes":        p.Notes,
		"created_at":   p.CreatedAt.UTC().Format(time.RFC3339),
		"updated_at":   p.UpdatedAt.UTC().Format(time.RFC3339),
	}
	out["subscription_id"] = uuidOrNil(p.SubscriptionID)
	out["parent_payment_id"] = uuidOrNil(p.ParentPaymentID)
	out["payment_method_id"] = uuidOrNil(p.PaymentMethodID)
	if p.TransactionID != nil {
		out["transaction_id"] = *p.TransactionID
	} else {
		out["transaction_id"] = nil
	}
	for _, d := range []struct {
		key string
		t   *time.Time
	}{
		{"billing_period_start", p.BillingPeriodStart},
		{"billing_period_end", p.BillingPeriodEnd},
	} {
		if d.t != nil {
			out[d.key] = d.t.UTC().Format(time.RFC3339)
		} else {
			out[d.key] = nil
		}
	}
	if p.BaseAmount != nil {
		out["base_amount"] = p.BaseAmount.String()
	} else {
		out["base_amount"] = nil
	}
	if p.BaseCurrency != nil {
		out["base_currency"] = *p.BaseCurrency
	} else {
		out["base_currency"] = nil
	}
	if p.ExchangeRate != nil {
		out["exchange_rate"] = p.ExchangeRate.String()
	} else {
		out["exchange_rate"] = nil
	}
	if p.VoidedAt != nil {
		out["voided_at"] = p.VoidedAt.UTC().Format(time.RFC3339)
	}
	return out
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	wsID, err := h.scope(r)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	q := r.URL.Query()
	query := ListQuery{}
	if v := q.Get("subscription_id"); v != "" {
		query.SubscriptionID = &v
	}
	if v := q.Get("record_type"); v != "" {
		query.RecordType = &v
	}
	query.Page = parseIntDefault(q.Get("page"), 1)
	query.PageSize = parseIntDefault(q.Get("page_size"), 50)

	payments, total, err := h.svc.List(r.Context(), wsID, query)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	out := make([]map[string]any, len(payments))
	for i := range payments {
		out[i] = payload(payments[i])
	}
	httpserver.WriteJSON(w, http.StatusOK, map[string]any{
		"payments":  out,
		"total":     total,
		"page":      query.Page,
		"page_size": query.PageSize,
	})
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	wsID, err := h.scope(r)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	var in ChargeInput
	if err := httpserver.DecodeJSON(w, r, &in); err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	p, err := h.svc.CreateCharge(r.Context(), wsID, in)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusCreated, map[string]any{"payment": payload(p)})
}

func (h *Handler) createRefund(w http.ResponseWriter, r *http.Request) {
	wsID, err := h.scope(r)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	var in RefundInput
	if err := httpserver.DecodeJSON(w, r, &in); err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	p, err := h.svc.CreateRefund(r.Context(), wsID, in)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusCreated, map[string]any{"payment": payload(p)})
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	wsID, err := h.scope(r)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	id, err := h.parseID(r)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	p, err := h.svc.Get(r.Context(), wsID, id)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusOK, map[string]any{"payment": payload(p)})
}

func (h *Handler) updateMetadata(w http.ResponseWriter, r *http.Request) {
	wsID, err := h.scope(r)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	id, err := h.parseID(r)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	var in MetadataInput
	if err := httpserver.DecodeJSON(w, r, &in); err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	p, err := h.svc.UpdateMetadata(r.Context(), wsID, id, in)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusOK, map[string]any{"payment": payload(p)})
}

func (h *Handler) void(w http.ResponseWriter, r *http.Request) {
	wsID, err := h.scope(r)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	id, err := h.parseID(r)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	if err := h.svc.Void(r.Context(), wsID, id); err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusOK, map[string]string{"status": "voided"})
}

func uuidOrNil(id *uuid.UUID) any {
	if id == nil {
		return nil
	}
	return id.String()
}

// parseIntDefault parses a query parameter with a fallback.
func parseIntDefault(raw string, def int) int {
	if raw == "" {
		return def
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return def
	}
	return n
}
