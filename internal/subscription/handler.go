package subscription

import (
	"context"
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

// Handler exposes the subscription endpoints (plan §8.3).
type Handler struct {
	svc *Service
	log *slog.Logger
}

// NewHandler builds the handler.
func NewHandler(svc *Service, log *slog.Logger) *Handler {
	return &Handler{svc: svc, log: log}
}

// Routes mounts the subscription endpoints. Requires auth + workspace.
func (h *Handler) Routes(r chi.Router) {
	r.Get("/subscriptions", h.list)
	r.Post("/subscriptions", h.create)
	r.Get("/subscriptions/{id}", h.get)
	r.Patch("/subscriptions/{id}", h.update)
	r.Delete("/subscriptions/{id}", h.archive)
	r.Post("/subscriptions/{id}/pause", h.pause)
	r.Post("/subscriptions/{id}/resume", h.resume)
	r.Post("/subscriptions/{id}/cancel", h.cancel)
	r.Post("/subscriptions/{id}/renew", h.renew)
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

// payload renders a subscription. Amounts are strings on the wire
// (plan §8.8: no float precision loss).
func payload(s Subscription) map[string]any {
	p := map[string]any{
		"id":                   s.ID.String(),
		"workspace_id":         s.WorkspaceID.String(),
		"name":                 s.Name,
		"description":          s.Description,
		"amount":               s.Amount.String(),
		"currency":             s.Currency,
		"billing_interval":     s.BillingInterval,
		"billing_unit":         s.BillingUnit,
		"start_date":           s.StartDate.Format(time.RFC3339),
		"anchor_date":          s.AnchorDate.Format(time.RFC3339),
		"current_period_start": s.CurrentPeriodStart.UTC().Format(time.RFC3339),
		"auto_renew":           s.AutoRenew,
		"cancel_at_period_end": s.CancelAtPeriodEnd,
		"status":               s.Status,
		"notes":                s.Notes,
		"created_at":           s.CreatedAt.Format("2006-01-02T15:04:05Z07:00"),
		"updated_at":           s.UpdatedAt.Format("2006-01-02T15:04:05Z07:00"),
	}
	optDate := func(key string, t *time.Time) {
		if t != nil {
			p[key] = t.UTC().Format(time.RFC3339)
		} else {
			p[key] = nil
		}
	}
	optDate("current_period_end", s.CurrentPeriodEnd)
	optDate("next_billing_date", s.NextBillingDate)
	optDate("trial_end", s.TrialEnd)

	optUUID := func(key string, id *uuid.UUID) {
		if id != nil {
			p[key] = id.String()
		} else {
			p[key] = nil
		}
	}
	optUUID("category_id", s.CategoryID)
	optUUID("payment_method_id", s.PaymentMethodID)

	if s.LogoURL != nil {
		p["logo_url"] = *s.LogoURL
	}
	if s.WebsiteURL != nil {
		p["website_url"] = *s.WebsiteURL
	}
	if s.ManagementURL != nil {
		p["management_url"] = *s.ManagementURL
	}
	return p
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	wsID, err := h.scope(r)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	q := r.URL.Query()
	query := ListQuery{
		SortBy: q.Get("sort_by"),
	}
	if v := q.Get("status"); v != "" {
		query.Status = &v
	}
	if v := q.Get("category_id"); v != "" {
		query.CategoryID = &v
	}
	query.Page = parseIntDefault(q.Get("page"), 1)
	query.PageSize = parseIntDefault(q.Get("page_size"), 50)

	subs, total, err := h.svc.List(r.Context(), wsID, query)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	out := make([]map[string]any, len(subs))
	for i := range subs {
		out[i] = payload(subs[i])
	}
	httpserver.WriteJSON(w, http.StatusOK, map[string]any{
		"subscriptions": out,
		"total":         total,
		"page":          query.Page,
		"page_size":     query.PageSize,
	})
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	wsID, err := h.scope(r)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	var in Input
	if err := httpserver.DecodeJSON(w, r, &in); err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	sub, err := h.svc.Create(r.Context(), wsID, in)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusCreated, map[string]any{"subscription": payload(sub)})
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
	sub, err := h.svc.Get(r.Context(), wsID, id)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusOK, map[string]any{"subscription": payload(sub)})
}

func (h *Handler) update(w http.ResponseWriter, r *http.Request) {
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
	var in Input
	if err := httpserver.DecodeJSON(w, r, &in); err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	sub, err := h.svc.Update(r.Context(), wsID, id, in)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusOK, map[string]any{"subscription": payload(sub)})
}

func (h *Handler) archive(w http.ResponseWriter, r *http.Request) {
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
	if err := h.svc.Archive(r.Context(), wsID, id); err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusOK, map[string]string{"status": "archived"})
}

func (h *Handler) transition(fn func(ctx context.Context, wsID, id uuid.UUID) (Subscription, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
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
		sub, err := fn(r.Context(), wsID, id)
		if err != nil {
			httpserver.RespondError(w, r, h.log, err)
			return
		}
		httpserver.WriteJSON(w, http.StatusOK, map[string]any{"subscription": payload(sub)})
	}
}

func (h *Handler) pause(w http.ResponseWriter, r *http.Request) {
	h.transition(h.svc.Pause)(w, r)
}

func (h *Handler) resume(w http.ResponseWriter, r *http.Request) {
	h.transition(h.svc.Resume)(w, r)
}

func (h *Handler) cancel(w http.ResponseWriter, r *http.Request) {
	h.transition(h.svc.Cancel)(w, r)
}

func (h *Handler) renew(w http.ResponseWriter, r *http.Request) {
	h.transition(h.svc.Renew)(w, r)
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
