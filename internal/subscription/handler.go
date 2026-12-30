package subscription

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"cadence/internal/platform/httpserver"
	"cadence/internal/platform/webutil"
	"cadence/internal/workspace"
	pkgerrors "cadence/pkg/errors"
	"cadence/pkg/money"
	"cadence/pkg/recurrence"
)

// Handler exposes the subscription endpoints (plan §8.3).
type Handler struct {
	svc  *Service
	tags TagReader
	log  *slog.Logger
}

// TagReader is the slice of the dictionary domain subscriptions use.
type TagReader interface {
	SubscriptionTags(ctx context.Context, workspaceID uuid.UUID, ids []uuid.UUID) (map[uuid.UUID][]string, error)
	SetSubscriptionTags(ctx context.Context, workspaceID, subscriptionID uuid.UUID, names []string) error
}

// NewHandler builds the handler.
func NewHandler(svc *Service, tags TagReader, log *slog.Logger) *Handler {
	return &Handler{svc: svc, tags: tags, log: log}
}

// Routes mounts the subscription endpoints. Requires auth + workspace.
func (h *Handler) Routes(r chi.Router) {
	r.Get("/subscriptions", h.list)
	r.Post("/subscriptions", h.create)
	r.Get("/subscriptions/{id}", h.get)
	r.Patch("/subscriptions/{id}", h.update)
	r.Delete("/subscriptions/{id}", h.delete)
	r.Post("/subscriptions/{id}/archive", h.archive)
	r.Post("/subscriptions/{id}/restore", h.restore)
	r.Post("/subscriptions/{id}/pause", h.pause)
	r.Post("/subscriptions/{id}/resume", h.resume)
	r.Post("/subscriptions/{id}/cancel", h.cancel)
	r.Post("/subscriptions/{id}/uncancel", h.uncancel)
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
	ID              string  `json:"id"`
	WorkspaceID     string  `json:"workspace_id"`
	Name            string  `json:"name"`
	CategoryID      *string `json:"category_id"`
	LogoURL         *string `json:"logo_url"`
	LogoProvider    *string `json:"logo_provider"`
	LogoSlug        *string `json:"logo_slug"`
	WebsiteURL      *string `json:"website_url"`
	ManagementURL   *string `json:"management_url"`
	Description     string  `json:"description"`
	Amount          string  `json:"amount"`
	Currency        string  `json:"currency"`
	BillingInterval int     `json:"billing_interval"`
	BillingUnit     string  `json:"billing_unit"`
	Permanent       bool    `json:"permanent"`
	// MonthlyAmount / YearlyAmount normalize Amount by the billing cycle
	// (same math as the dashboard forecast), rounded for display.
	MonthlyAmount      string   `json:"monthly_amount"`
	YearlyAmount       string   `json:"yearly_amount"`
	StartDate          string   `json:"start_date"`
	CurrentPeriodStart string   `json:"current_period_start"`
	CurrentPeriodEnd   *string  `json:"current_period_end"`
	PaidThroughDate    *string  `json:"paid_through_date"`
	RenewalPeriodStart *string  `json:"renewal_period_start,omitempty"`
	RenewalPeriodEnd   *string  `json:"renewal_period_end,omitempty"`
	TrialEnd           *string  `json:"trial_end"`
	AutoRenew          bool     `json:"auto_renew"`
	CancelAtPeriodEnd  bool     `json:"cancel_at_period_end"`
	Status             string   `json:"status"`
	Notes              string   `json:"notes"`
	Tags               []string `json:"tags"`
	CreatedAt          string   `json:"created_at"`
	UpdatedAt          string   `json:"updated_at"`
}

func toDTO(s Subscription, tags []string) SubscriptionDTO {
	if tags == nil {
		tags = []string{}
	}
	paidThrough := s.PaidThroughDate
	if paidThrough == nil {
		paidThrough = s.CurrentPeriodEnd
	}
	dto := SubscriptionDTO{
		ID:                 s.ID.String(),
		WorkspaceID:        s.WorkspaceID.String(),
		Name:               s.Name,
		LogoURL:            s.LogoURL,
		LogoProvider:       s.LogoProvider,
		LogoSlug:           s.LogoSlug,
		WebsiteURL:         s.WebsiteURL,
		ManagementURL:      s.ManagementURL,
		Description:        s.Description,
		Amount:             s.Amount.String(),
		Currency:           s.Currency,
		BillingInterval:    s.BillingInterval,
		BillingUnit:        s.BillingUnit,
		Permanent:          s.Permanent,
		MonthlyAmount:      displayRound(recurrence.NormalizeMonthly(s.Amount, s.Cycle()), s.Currency),
		YearlyAmount:       displayRound(recurrence.NormalizeYearly(s.Amount, s.Cycle()), s.Currency),
		StartDate:          utc(s.StartDate),
		CurrentPeriodStart: utc(s.CurrentPeriodStart),
		CurrentPeriodEnd:   utcPtr(s.CurrentPeriodEnd),
		PaidThroughDate:    utcPtr(paidThrough),
		TrialEnd:           utcPtr(s.TrialEnd),
		AutoRenew:          s.AutoRenew,
		CancelAtPeriodEnd:  s.CancelAtPeriodEnd,
		Status:             s.Status,
		Notes:              s.Notes,
		Tags:               tags,
		CreatedAt:          utc(s.CreatedAt),
		UpdatedAt:          utc(s.UpdatedAt),
	}
	if s.Permanent {
		dto.MonthlyAmount = displayRound(decimal.Zero, s.Currency)
		dto.YearlyAmount = displayRound(decimal.Zero, s.Currency)
	}
	if s.CategoryID != nil {
		dto.CategoryID = new(s.CategoryID.String())
	}
	if s.RenewalPeriodStart != nil {
		dto.RenewalPeriodStart = utcPtr(s.RenewalPeriodStart)
	}
	if s.RenewalPeriodEnd != nil {
		dto.RenewalPeriodEnd = utcPtr(s.RenewalPeriodEnd)
	}
	return dto
}

// displayRound rounds a normalized amount to the currency's minor units so
// the wire value never carries 20 decimal places. StringFixed keeps the
// trailing zeros ("8.00", not "8").
func displayRound(d decimal.Decimal, currency string) string {
	exp := money.Exponent(currency)
	return d.Round(exp).StringFixed(exp)
}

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
		Status:          webutil.QueryValue(r, "status"),
		CategoryIDs:     r.URL.Query()["category_id"],
		ExactCategory:   r.URL.Query().Get("exact") == "true",
		Search:          webutil.QueryValue(r, "q"),
		Archived:        r.URL.Query().Get("archived") == "true",
		IncludeArchived: r.URL.Query().Get("include_archived") == "true",
		SortBy:          r.URL.Query().Get("sort_by"),
		Page:            webutil.QueryInt(r, "page", 1),
		PageSize:        webutil.QueryInt(r, "page_size", 50),
	}
	subs, total, err := h.svc.List(r.Context(), wsID, q)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	tagMap := map[uuid.UUID][]string{}
	if h.tags != nil {
		ids := make([]uuid.UUID, 0, len(subs))
		for i := range subs {
			ids = append(ids, subs[i].ID)
		}
		tagMap, err = h.tags.SubscriptionTags(r.Context(), wsID, ids)
		if err != nil {
			httpserver.RespondError(w, r, h.log, err)
			return
		}
	}
	out := make([]SubscriptionDTO, len(subs))
	for i := range subs {
		out[i] = toDTO(subs[i], tagMap[subs[i].ID])
	}
	// Echo the values actually used, not the raw query string: asking for
	// page_size=100000 returns 100 rows and must say so.
	httpserver.WriteJSON(w, http.StatusOK, ListResponse{
		Subscriptions: out,
		Total:         total,
		Page:          max(q.Page, 1),
		PageSize:      q.PageSizeClamped(),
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
	tags, err := h.saveAndLoadTags(r.Context(), wsID, sub.ID, in.Tags)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusCreated, oneResponse{Subscription: toDTO(sub, tags)})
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
	get := h.svc.Get
	if r.URL.Query().Get("archived") == "true" {
		get = h.svc.GetArchived
	}
	sub, err := get(r.Context(), wsID, id)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	tags, err := h.loadTags(r.Context(), wsID, sub.ID)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusOK, oneResponse{Subscription: toDTO(sub, tags)})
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
	tags, err := h.saveAndLoadTags(r.Context(), wsID, sub.ID, in.Tags)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusOK, oneResponse{Subscription: toDTO(sub, tags)})
}

func (h *Handler) loadTags(ctx context.Context, workspaceID, id uuid.UUID) ([]string, error) {
	if h.tags == nil {
		return nil, nil
	}
	tags, err := h.tags.SubscriptionTags(ctx, workspaceID, []uuid.UUID{id})
	if err != nil {
		return nil, err
	}
	return tags[id], nil
}

func (h *Handler) saveAndLoadTags(ctx context.Context, workspaceID, id uuid.UUID, tags *[]string) ([]string, error) {
	if tags != nil && h.tags != nil {
		if err := h.tags.SetSubscriptionTags(ctx, workspaceID, id, *tags); err != nil {
			return nil, err
		}
	}
	return h.loadTags(ctx, workspaceID, id)
}

func (h *Handler) archive(w http.ResponseWriter, r *http.Request) {
	h.transition(h.svc.Archive)(w, r)
}

func (h *Handler) delete(w http.ResponseWriter, r *http.Request) {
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
	if err := h.svc.Delete(r.Context(), wsID, id); err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusOK, statusResponse{Status: "deleted"})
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
		tags, err := h.loadTags(r.Context(), wsID, sub.ID)
		if err != nil {
			httpserver.RespondError(w, r, h.log, err)
			return
		}
		httpserver.WriteJSON(w, http.StatusOK, oneResponse{Subscription: toDTO(sub, tags)})
	}
}

func (h *Handler) restore(w http.ResponseWriter, r *http.Request) {
	h.transition(h.svc.Restore)(w, r)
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

func (h *Handler) uncancel(w http.ResponseWriter, r *http.Request) {
	h.transition(h.svc.UndoCancel)(w, r)
}

func (h *Handler) renew(w http.ResponseWriter, r *http.Request) {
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
	var in RenewInput
	if r.Body != nil && r.ContentLength != 0 {
		if err := httpserver.DecodeJSON(w, r, &in); err != nil {
			httpserver.RespondError(w, r, h.log, err)
			return
		}
	}
	sub, err := h.svc.Renew(r.Context(), wsID, id, in)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	tags, err := h.loadTags(r.Context(), wsID, sub.ID)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusOK, oneResponse{Subscription: toDTO(sub, tags)})
}

type statusResponse struct {
	Status string `json:"status"`
}
