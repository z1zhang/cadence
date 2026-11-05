// Package notification exposes the in-app reminders produced by the
// reminder worker (plan §4.8): listing, read state, and the
// per-workspace reminder rules the worker consumes.
package notification

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"subtrack/internal/db/generated"
	"subtrack/internal/platform/database"
	"subtrack/internal/platform/httpserver"
	"subtrack/internal/workspace"
	pkgerrors "subtrack/pkg/errors"
)

// ---------- domain ----------

// Notification is one in-app reminder with a snapshot of the charge it
// announces.
type Notification struct {
	ID               uuid.UUID
	SubscriptionID   uuid.UUID
	SubscriptionName string
	PeriodEnd        time.Time
	RuleOffsetDays   int
	Amount           decimal.Decimal
	Currency         string
	CreatedAt        time.Time
	ReadAt           *time.Time
}

// Rule is a per-workspace lead-days reminder rule.
type Rule struct {
	ID         uuid.UUID
	OffsetDays int
	Enabled    bool
	UpdatedAt  time.Time
}

// ---------- service ----------

// Service implements the notification business rules.
type Service struct {
	pool *pgxpool.Pool
}

// NewService builds the service.
func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

const listLimit = 50

// List returns the newest notifications for the workspace.
func (s *Service) List(ctx context.Context, wsID uuid.UUID) ([]Notification, error) {
	rows, err := generated.New(s.pool).ListNotifications(ctx, generated.ListNotificationsParams{
		WorkspaceID: database.PgUUID(wsID),
		Limit:       listLimit,
	})
	if err != nil {
		return nil, fmt.Errorf("listing notifications: %w", err)
	}
	out := make([]Notification, 0, len(rows))
	for i := range rows {
		n, err := fromRow(rows[i])
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, nil
}

// CountUnread returns the unread notification count.
func (s *Service) CountUnread(ctx context.Context, wsID uuid.UUID) (int64, error) {
	n, err := generated.New(s.pool).CountUnreadNotifications(ctx, database.PgUUID(wsID))
	if err != nil {
		return 0, fmt.Errorf("counting unread notifications: %w", err)
	}
	return n, nil
}

// MarkRead marks one notification read; foreign IDs read as not found.
func (s *Service) MarkRead(ctx context.Context, wsID, id uuid.UUID) error {
	n, err := generated.New(s.pool).MarkNotificationRead(ctx, generated.MarkNotificationReadParams{
		ID:          database.PgUUID(id),
		WorkspaceID: database.PgUUID(wsID),
	})
	if err != nil {
		return fmt.Errorf("marking notification read: %w", err)
	}
	if n == 0 {
		return pkgerrors.ErrNotFound
	}
	return nil
}

// MarkAllRead marks every unread notification of the workspace read.
func (s *Service) MarkAllRead(ctx context.Context, wsID uuid.UUID) error {
	if _, err := generated.New(s.pool).MarkAllNotificationsRead(ctx, database.PgUUID(wsID)); err != nil {
		return fmt.Errorf("marking all notifications read: %w", err)
	}
	return nil
}

// ListRules returns the workspace's reminder rules, longest lead first.
func (s *Service) ListRules(ctx context.Context, wsID uuid.UUID) ([]Rule, error) {
	rows, err := generated.New(s.pool).ListReminderRules(ctx, database.PgUUID(wsID))
	if err != nil {
		return nil, fmt.Errorf("listing reminder rules: %w", err)
	}
	out := make([]Rule, 0, len(rows))
	for i := range rows {
		id, err := database.UUIDFromPg(rows[i].ID)
		if err != nil {
			return nil, err
		}
		out = append(out, Rule{
			ID:         id,
			OffsetDays: int(rows[i].OffsetDays),
			Enabled:    rows[i].Enabled,
			UpdatedAt:  rows[i].UpdatedAt.Time,
		})
	}
	return out, nil
}

// SetRuleEnabled toggles a rule; foreign IDs read as not found.
func (s *Service) SetRuleEnabled(ctx context.Context, wsID, ruleID uuid.UUID, enabled bool) error {
	n, err := generated.New(s.pool).SetReminderRuleEnabled(ctx, generated.SetReminderRuleEnabledParams{
		ID:          database.PgUUID(ruleID),
		WorkspaceID: database.PgUUID(wsID),
		Enabled:     enabled,
	})
	if err != nil {
		return fmt.Errorf("setting reminder rule: %w", err)
	}
	if n == 0 {
		return pkgerrors.ErrNotFound
	}
	return nil
}

func fromRow(g generated.ListNotificationsRow) (Notification, error) {
	id, err := database.UUIDFromPg(g.ID)
	if err != nil {
		return Notification{}, err
	}
	subID, err := database.UUIDFromPg(g.SubscriptionID)
	if err != nil {
		return Notification{}, err
	}
	var readAt *time.Time
	if g.ReadAt.Valid {
		t := g.ReadAt.Time
		readAt = &t
	}
	return Notification{
		ID:               id,
		SubscriptionID:   subID,
		SubscriptionName: g.SubscriptionName,
		PeriodEnd:        g.PeriodEnd.Time,
		RuleOffsetDays:   int(g.RuleOffsetDays),
		Amount:           g.Amount,
		Currency:         g.Currency,
		CreatedAt:        g.CreatedAt.Time,
		ReadAt:           readAt,
	}, nil
}

// ---------- handler ----------

// Handler exposes the notification endpoints.
type Handler struct {
	svc *Service
	log *slog.Logger
}

// NewHandler builds the handler.
func NewHandler(svc *Service, log *slog.Logger) *Handler {
	return &Handler{svc: svc, log: log}
}

// Routes mounts /notifications and /reminder-rules. Requires auth +
// workspace scope.
func (h *Handler) Routes(r chi.Router) {
	r.Get("/notifications", h.list)
	r.Post("/notifications/read-all", h.readAll)
	r.Post("/notifications/{id}/read", h.read)
	r.Get("/reminder-rules", h.listRules)
	r.Patch("/reminder-rules/{id}", h.setRule)
}

// NotificationDTO is the wire representation.
type NotificationDTO struct {
	ID               string  `json:"id"`
	SubscriptionID   string  `json:"subscription_id"`
	SubscriptionName string  `json:"subscription_name"`
	PeriodEnd        string  `json:"period_end"`
	RuleOffsetDays   int     `json:"rule_offset_days"`
	Amount           string  `json:"amount"`
	Currency         string  `json:"currency"`
	CreatedAt        string  `json:"created_at"`
	ReadAt           *string `json:"read_at"`
}

func toDTO(n Notification) NotificationDTO {
	dto := NotificationDTO{
		ID:               n.ID.String(),
		SubscriptionID:   n.SubscriptionID.String(),
		SubscriptionName: n.SubscriptionName,
		PeriodEnd:        n.PeriodEnd.Format(time.RFC3339),
		RuleOffsetDays:   n.RuleOffsetDays,
		Amount:           n.Amount.String(),
		Currency:         n.Currency,
		CreatedAt:        n.CreatedAt.Format(time.RFC3339),
	}
	if n.ReadAt != nil {
		s := n.ReadAt.Format(time.RFC3339)
		dto.ReadAt = &s
	}
	return dto
}

type listResponse struct {
	Notifications []NotificationDTO `json:"notifications"`
	Unread        int64             `json:"unread"`
}

type ruleDTO struct {
	ID         string `json:"id"`
	OffsetDays int    `json:"offset_days"`
	Enabled    bool   `json:"enabled"`
	UpdatedAt  string `json:"updated_at"`
}

func (h *Handler) scope(r *http.Request) (uuid.UUID, error) {
	auth, ok := workspace.FromContext(r.Context())
	if !ok {
		return uuid.Nil, pkgerrors.ErrForbidden
	}
	return auth.Workspace.ID, nil
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	wsID, err := h.scope(r)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	ns, err := h.svc.List(r.Context(), wsID)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	unread, err := h.svc.CountUnread(r.Context(), wsID)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	out := make([]NotificationDTO, len(ns))
	for i := range ns {
		out[i] = toDTO(ns[i])
	}
	httpserver.WriteJSON(w, http.StatusOK, listResponse{Notifications: out, Unread: unread})
}

func (h *Handler) read(w http.ResponseWriter, r *http.Request) {
	wsID, err := h.scope(r)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpserver.RespondError(w, r, h.log, pkgerrors.ErrValidation.WithDetails(
			pkgerrors.Field("id", "must be a UUID")))
		return
	}
	if err := h.svc.MarkRead(r.Context(), wsID, id); err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusOK, map[string]string{"status": "read"})
}

func (h *Handler) readAll(w http.ResponseWriter, r *http.Request) {
	wsID, err := h.scope(r)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	if err := h.svc.MarkAllRead(r.Context(), wsID); err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusOK, map[string]string{"status": "read"})
}

func (h *Handler) listRules(w http.ResponseWriter, r *http.Request) {
	wsID, err := h.scope(r)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	rules, err := h.svc.ListRules(r.Context(), wsID)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	out := make([]ruleDTO, len(rules))
	for i := range rules {
		out[i] = ruleDTO{
			ID:         rules[i].ID.String(),
			OffsetDays: rules[i].OffsetDays,
			Enabled:    rules[i].Enabled,
			UpdatedAt:  rules[i].UpdatedAt.Format(time.RFC3339),
		}
	}
	httpserver.WriteJSON(w, http.StatusOK, map[string]any{"reminder_rules": out})
}

func (h *Handler) setRule(w http.ResponseWriter, r *http.Request) {
	wsID, err := h.scope(r)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpserver.RespondError(w, r, h.log, pkgerrors.ErrValidation.WithDetails(
			pkgerrors.Field("id", "must be a UUID")))
		return
	}
	var req struct {
		Enabled *bool `json:"enabled"`
	}
	if err := httpserver.DecodeJSON(w, r, &req); err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	if req.Enabled == nil {
		httpserver.RespondError(w, r, h.log, pkgerrors.ErrValidation.WithDetails(
			pkgerrors.Field("enabled", "is required")))
		return
	}
	if err := h.svc.SetRuleEnabled(r.Context(), wsID, id, *req.Enabled); err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusOK, map[string]string{"status": "updated"})
}
