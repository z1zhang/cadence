package payment

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"cadence/internal/platform/httpserver"
	"cadence/internal/platform/webutil"
	"cadence/internal/workspace"
	pkgerrors "cadence/pkg/errors"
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
	r.Patch("/payments/{id}", h.update)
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
	return webutil.UUIDParam(r, "id")
}

// ---------- DTOs (typed responses; amounts stay strings, §8.8) ----------

// PaymentDTO is the wire representation of a payment.
type PaymentDTO struct {
	ID                 string  `json:"id"`
	WorkspaceID        string  `json:"workspace_id"`
	SubscriptionID     *string `json:"subscription_id"`
	RecordType         string  `json:"record_type"`
	ParentPaymentID    *string `json:"parent_payment_id"`
	Amount             string  `json:"amount"`
	Currency           string  `json:"currency"`
	PaidAt             string  `json:"paid_at"`
	Status             string  `json:"status"`
	VoidedAt           *string `json:"voided_at,omitempty"`
	TransactionID      *string `json:"transaction_id"`
	BillingKind        string  `json:"billing_kind"`
	BillingPeriodStart *string `json:"billing_period_start"`
	BillingPeriodEnd   *string `json:"billing_period_end"`
	ServicePeriodStart *string `json:"service_period_start"`
	ServicePeriodEnd   *string `json:"service_period_end"`
	BaseAmount         *string `json:"base_amount"`
	BaseCurrency       *string `json:"base_currency"`
	ExchangeRate       *string `json:"exchange_rate"`
	Notes              string  `json:"notes"`
	CreatedAt          string  `json:"created_at"`
	UpdatedAt          string  `json:"updated_at"`
}

func toDTO(p Payment) PaymentDTO {
	dto := PaymentDTO{
		ID:            p.ID.String(),
		WorkspaceID:   p.WorkspaceID.String(),
		RecordType:    p.RecordType,
		Amount:        p.Amount.String(),
		Currency:      p.Currency,
		PaidAt:        p.PaidAt.UTC().Format(time.RFC3339),
		TransactionID: p.TransactionID,
		BillingKind:   p.BillingKind,
		Status:        p.Status,
		Notes:         p.Notes,
		CreatedAt:     p.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt:     p.UpdatedAt.UTC().Format(time.RFC3339),
	}
	if p.SubscriptionID != nil {
		dto.SubscriptionID = new(p.SubscriptionID.String())
	}
	if p.ParentPaymentID != nil {
		dto.ParentPaymentID = new(p.ParentPaymentID.String())
	}
	if p.BillingPeriodStart != nil {
		dto.BillingPeriodStart = new(p.BillingPeriodStart.UTC().Format(time.RFC3339))
	}
	if p.BillingPeriodEnd != nil {
		dto.BillingPeriodEnd = new(p.BillingPeriodEnd.UTC().Format(time.RFC3339))
	}
	if p.ServicePeriodStart != nil {
		dto.ServicePeriodStart = new(p.ServicePeriodStart.UTC().Format(time.RFC3339))
	}
	if p.ServicePeriodEnd != nil {
		dto.ServicePeriodEnd = new(p.ServicePeriodEnd.UTC().Format(time.RFC3339))
	}
	if p.BaseAmount != nil {
		dto.BaseAmount = new(p.BaseAmount.String())
	}
	if p.BaseCurrency != nil {
		dto.BaseCurrency = p.BaseCurrency
	}
	if p.ExchangeRate != nil {
		dto.ExchangeRate = new(p.ExchangeRate.String())
	}
	if p.VoidedAt != nil {
		dto.VoidedAt = new(p.VoidedAt.UTC().Format(time.RFC3339))
	}
	return dto
}

type oneResponse struct {
	Payment PaymentDTO `json:"payment"`
}

type listResponse struct {
	Payments []PaymentDTO `json:"payments"`
	Total    int64        `json:"total"`
	Page     int          `json:"page"`
	PageSize int          `json:"page_size"`
}

type statusResponse struct {
	Status string `json:"status"`
}

// ---------- handlers ----------

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	wsID, err := h.scope(r)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	query := ListQuery{
		SubscriptionID: webutil.QueryValue(r, "subscription_id"),
		RecordType:     webutil.QueryValue(r, "record_type"),
		Page:           webutil.QueryInt(r, "page", 1),
		PageSize:       webutil.QueryInt(r, "page_size", 50),
	}
	payments, total, err := h.svc.List(r.Context(), wsID, query)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	out := make([]PaymentDTO, len(payments))
	for i := range payments {
		out[i] = toDTO(payments[i])
	}
	httpserver.WriteJSON(w, http.StatusOK, listResponse{
		Payments: out,
		Total:    total,
		Page:     query.Page,
		PageSize: query.PageSize,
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
	httpserver.WriteJSON(w, http.StatusCreated, oneResponse{Payment: toDTO(p)})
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
	httpserver.WriteJSON(w, http.StatusCreated, oneResponse{Payment: toDTO(p)})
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
	httpserver.WriteJSON(w, http.StatusOK, oneResponse{Payment: toDTO(p)})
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
	var in UpdateInput
	if err := httpserver.DecodeJSON(w, r, &in); err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	p, err := h.svc.Update(r.Context(), wsID, id, in)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusOK, oneResponse{Payment: toDTO(p)})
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
	httpserver.WriteJSON(w, http.StatusOK, statusResponse{Status: "voided"})
}
