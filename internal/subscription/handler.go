package subscription

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"subtrack/internal/platform/httpserver"
	"subtrack/internal/platform/webutil"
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

// ---------- DTOs (typed responses; amounts stay strings, §8.8) ----------

// SubscriptionDTO is the wire representation of a subscription.
type SubscriptionDTO struct {
	ID                 string  `json:"id"`
	WorkspaceID        string  `json:"workspace_id"`
	Name               string  `json:"name"`
	LogoURL            *string `json:"logo_url"`
	WebsiteURL         *string `json:"website_url"`
	ManagementURL      *string `json:"management_url"`
	Description        string  `json:"description"`
	CategoryID         *string `json:"category_id"`
	PaymentMethodID    *string `json:"payment_method_id"`
	Amount             string  `json:"amount"`
	Currency           string  `json:"currency"`
	BillingInterval    int     `json:"billing_interval"`
	BillingUnit        string  `json:"billing_unit"`
	StartDate          string  `json:"start_date"`
	AnchorDate         string  `json:"anchor_date"`
	CurrentPeriodStart string  `json:"current_period_start"`
	CurrentPeriodEnd   *string `json:"current_period_end"`
	NextBillingDate    *string `json:"next_billing_date"`
	TrialEnd           *string `json:"trial_end"`
	AutoRenew          bool    `json:"auto_renew"`
	CancelAtPeriodEnd  bool    `json:"cancel_at_period_end"`
	Status             string  `json:"status"`
	Notes              string  `json:"notes"`
	CreatedAt          string  `json:"created_at"`
	UpdatedAt          string  `json:"updated_at"`
}

func toDTO(s Subscription) SubscriptionDTO {
	dto := SubscriptionDTO{
		ID:                 s.ID.String(),
		WorkspaceID:        s.WorkspaceID.String(),
		Name:               s.Name,
		LogoURL:            s.LogoURL,
		WebsiteURL:         s.WebsiteURL,
		ManagementURL:      s.ManagementURL,
		Description:        s.Description,
		Amount:             s.Amount.String(),
		Currency:           s.Currency,
		BillingInterval:    s.BillingInterval,
		BillingUnit:        s.BillingUnit,
		StartDate:          utc(s.StartDate),
		AnchorDate:         utc(s.AnchorDate),
		CurrentPeriodStart: utc(s.CurrentPeriodStart),
		CurrentPeriodEnd:   utcPtr(s.CurrentPeriodEnd),
		NextBillingDate:    utcPtr(s.NextBillingDate),
		TrialEnd:           utcPtr(s.TrialEnd),
		AutoRenew:          s.AutoRenew,
		CancelAtPeriodEnd:  s.CancelAtPeriodEnd,
		Status:             s.Status,
		Notes:              s.Notes,
		CreatedAt:          utc(s.CreatedAt),
		UpdatedAt:          utc(s.UpdatedAt),
	}
	if s.CategoryID != nil {
		dto.CategoryID = strPtr(s.CategoryID.String())
	}
	if s.PaymentMethodID != nil {
		dto.PaymentMethodID = strPtr(s.PaymentMethodID.String())
	}
	return dto
}

func strPtr(s string) *string { return &s }

// utc formats a time in RFC 3339 UTC.
func utc(t time.Time) string { return t.UTC().Format(time.RFC3339) }

// utcPtr formats an optional time; nil stays nil.
func utcPtr(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := t.UTC().Format(time.RFC3339)
	return &s
}

// ListResponse is the list envelope.
type ListResponse struct {
	Subscriptions []SubscriptionDTO `json:"subscriptions"`
	Total         int64             `json:"total"`
	Page          int               `json:"page"`
	PageSize      int               `json:"page_size"`
}

type oneResponse struct {
	Subscription SubscriptionDTO `json:"subscription"`
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	wsID, err := h.scope(r)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	q := ListQuery{
		Status:     webutil.QueryValue(r, "status"),
		CategoryID: webutil.QueryValue(r, "category_id"),
		SortBy:     r.URL.Query().Get("sort_by"),
		Page:       webutil.QueryInt(r, "page", 1),
		PageSize:   webutil.QueryInt(r, "page_size", 50),
	}
	subs, total, err := h.svc.List(r.Context(), wsID, q)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	out := make([]SubscriptionDTO, len(subs))
	for i := range subs {
		out[i] = toDTO(subs[i])
	}
	httpserver.WriteJSON(w, http.StatusOK, ListResponse{
		Subscriptions: out,
		Total:         total,
		Page:          q.Page,
		PageSize:      q.PageSize,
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
	httpserver.WriteJSON(w, http.StatusCreated, oneResponse{Subscription: toDTO(sub)})
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	wsID, err := h.scope(r)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	id, err := webutil.UUIDParam(r, "id")
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	sub, err := h.svc.Get(r.Context(), wsID, id)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusOK, oneResponse{Subscription: toDTO(sub)})
}

func (h *Handler) update(w http.ResponseWriter, r *http.Request) {
	wsID, err := h.scope(r)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	id, err := webutil.UUIDParam(r, "id")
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
	httpserver.WriteJSON(w, http.StatusOK, oneResponse{Subscription: toDTO(sub)})
}

func (h *Handler) archive(w http.ResponseWriter, r *http.Request) {
	wsID, err := h.scope(r)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	id, err := webutil.UUIDParam(r, "id")
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	if err := h.svc.Archive(r.Context(), wsID, id); err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusOK, statusResponse{Status: "archived"})
}

func (h *Handler) transition(fn func(ctx context.Context, wsID, id uuid.UUID) (Subscription, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		wsID, err := h.scope(r)
		if err != nil {
			httpserver.RespondError(w, r, h.log, err)
			return
		}
		id, err := webutil.UUIDParam(r, "id")
		if err != nil {
			httpserver.RespondError(w, r, h.log, err)
			return
		}
		sub, err := fn(r.Context(), wsID, id)
		if err != nil {
			httpserver.RespondError(w, r, h.log, err)
			return
		}
		httpserver.WriteJSON(w, http.StatusOK, oneResponse{Subscription: toDTO(sub)})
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

type statusResponse struct {
	Status string `json:"status"`
}
