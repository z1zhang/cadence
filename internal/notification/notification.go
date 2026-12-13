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
	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"cadence/internal/platform/httpserver"
	"cadence/internal/platform/webutil"
	"cadence/internal/workspace"
	pkgerrors "cadence/pkg/errors"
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

// ---------- persistence shapes ----------

// notificationRow is the notification_log ⋈ subscription projection.
type notificationRow struct {
	ID               uuid.UUID       `gorm:"column:id"`
	WorkspaceID      uuid.UUID       `gorm:"column:workspace_id"`
	SubscriptionID   uuid.UUID       `gorm:"column:subscription_id"`
	SubscriptionName string          `gorm:"column:subscription_name"`
	PeriodEnd        time.Time       `gorm:"column:period_end"`
	RuleOffsetDays   int             `gorm:"column:rule_offset_days"`
	Amount           decimal.Decimal `gorm:"column:amount"`
	Currency         string          `gorm:"column:currency"`
	CreatedAt        time.Time       `gorm:"column:created_at"`
	ReadAt           *time.Time      `gorm:"column:read_at"`
}

// reminderRule is the reminder_rule row.
type reminderRule struct {
	ID          uuid.UUID `gorm:"column:id;type:uuid;primaryKey"`
	WorkspaceID uuid.UUID `gorm:"column:workspace_id;type:uuid"`
	OffsetDays  int       `gorm:"column:offset_days"`
	Enabled     bool      `gorm:"column:enabled"`
	UpdatedAt   time.Time `gorm:"column:updated_at;type:timestamptz"`
}

func (reminderRule) TableName() string { return "cadence_reminder_rule" }

// ---------- service ----------

// Service implements the notification business rules.
type Service struct {
	db *gorm.DB
}

// NewService builds the service.
func NewService(db *gorm.DB) *Service {
	return &Service{db: db}
}

const listLimit = 50

// List returns the newest notifications for the workspace.
func (s *Service) List(ctx context.Context, wsID uuid.UUID) ([]Notification, error) {
	var rows []notificationRow
	err := s.db.WithContext(ctx).
		Table("cadence_notification_log AS n").
		Select(`n.id, n.workspace_id, n.subscription_id, n.period_end,
		        n.rule_offset_days, n.amount, n.currency, n.created_at, n.read_at,
		        s.name AS subscription_name`).
		Joins("JOIN cadence_subscription AS s ON s.id = n.subscription_id AND s.deleted_at IS NULL").
		Where("n.workspace_id = ?", wsID).
		Order("n.created_at DESC").
		Limit(listLimit).
		Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("listing notifications: %w", err)
	}
	out := make([]Notification, 0, len(rows))
	for i := range rows {
		out = append(out, Notification{
			ID:               rows[i].ID,
			SubscriptionID:   rows[i].SubscriptionID,
			SubscriptionName: rows[i].SubscriptionName,
			PeriodEnd:        rows[i].PeriodEnd,
			RuleOffsetDays:   rows[i].RuleOffsetDays,
			Amount:           rows[i].Amount,
			Currency:         rows[i].Currency,
			CreatedAt:        rows[i].CreatedAt,
			ReadAt:           rows[i].ReadAt,
		})
	}
	return out, nil
}

// CountUnread returns the unread notification count.
func (s *Service) CountUnread(ctx context.Context, wsID uuid.UUID) (int64, error) {
	var n int64
	err := s.db.WithContext(ctx).
		Table("cadence_notification_log AS n").
		Joins("JOIN cadence_subscription AS s ON s.id = n.subscription_id AND s.deleted_at IS NULL").
		Where("n.workspace_id = ? AND n.read_at IS NULL", wsID).
		Count(&n).Error
	if err != nil {
		return 0, fmt.Errorf("counting unread notifications: %w", err)
	}
	return n, nil
}

// MarkRead marks one notification read; foreign IDs read as not found.
func (s *Service) MarkRead(ctx context.Context, wsID, id uuid.UUID) error {
	res := s.db.WithContext(ctx).
		Table("cadence_notification_log").
		Where("id = ? AND workspace_id = ? AND read_at IS NULL", id, wsID).
		Update("read_at", time.Now().UTC())
	if res.Error != nil {
		return fmt.Errorf("marking notification read: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return pkgerrors.ErrNotFound
	}
	return nil
}

// MarkAllRead marks every unread notification of the workspace read.
func (s *Service) MarkAllRead(ctx context.Context, wsID uuid.UUID) error {
	if err := s.db.WithContext(ctx).
		Table("cadence_notification_log").
		Where("workspace_id = ? AND read_at IS NULL", wsID).
		Update("read_at", time.Now().UTC()).Error; err != nil {
		return fmt.Errorf("marking all notifications read: %w", err)
	}
	return nil
}

// ListRules returns the workspace's reminder rules, longest lead first.
func (s *Service) ListRules(ctx context.Context, wsID uuid.UUID) ([]Rule, error) {
	var rows []reminderRule
	if err := s.db.WithContext(ctx).
		Where("workspace_id = ?", wsID).
		Order("offset_days DESC").
		Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("listing reminder rules: %w", err)
	}
	out := make([]Rule, 0, len(rows))
	for i := range rows {
		out = append(out, Rule{
			ID:         rows[i].ID,
			OffsetDays: rows[i].OffsetDays,
			Enabled:    rows[i].Enabled,
			UpdatedAt:  rows[i].UpdatedAt,
		})
	}
	return out, nil
}

// SetRuleEnabled toggles a rule; foreign IDs read as not found.
func (s *Service) SetRuleEnabled(ctx context.Context, wsID, ruleID uuid.UUID, enabled bool) error {
	res := s.db.WithContext(ctx).
		Model(&reminderRule{}).
		Where("id = ? AND workspace_id = ?", ruleID, wsID).
		Updates(map[string]any{
			"enabled":    enabled,
			"updated_at": time.Now().UTC(),
		})
	if res.Error != nil {
		return fmt.Errorf("setting reminder rule: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return pkgerrors.ErrNotFound
	}
	return nil
}

// CreateRule adds a lead-days rule. Offsets are unique per workspace and
// bounded by the table's CHECK (0..60), which keeps the worker's window
// arithmetic sane.
func (s *Service) CreateRule(ctx context.Context, wsID uuid.UUID, offsetDays int) (Rule, error) {
	if offsetDays < 0 || offsetDays > 60 {
		return Rule{}, pkgerrors.ErrValidation.WithDetails(
			pkgerrors.Field("offset_days", "must be between 0 and 60"))
	}
	var count int64
	if err := s.db.WithContext(ctx).Model(&reminderRule{}).
		Where("workspace_id = ?", wsID).Count(&count).Error; err != nil {
		return Rule{}, fmt.Errorf("counting reminder rules: %w", err)
	}
	if count >= 10 {
		return Rule{}, pkgerrors.ErrValidation.WithDetails(
			pkgerrors.Field("offset_days", "at most 10 rules per workspace"))
	}

	row := reminderRule{
		ID:          uuid.New(),
		WorkspaceID: wsID,
		OffsetDays:  offsetDays,
		Enabled:     true,
		UpdatedAt:   time.Now().UTC(),
	}
	if err := s.db.WithContext(ctx).Create(&row).Error; err != nil {
		return Rule{}, webutil.MapDBError(err)
	}
	return Rule{
		ID:         row.ID,
		OffsetDays: row.OffsetDays,
		Enabled:    row.Enabled,
		UpdatedAt:  row.UpdatedAt,
	}, nil
}

// DeleteRule removes one rule. Already-created notifications stay.
func (s *Service) DeleteRule(ctx context.Context, wsID, ruleID uuid.UUID) error {
	res := s.db.WithContext(ctx).
		Where("id = ? AND workspace_id = ?", ruleID, wsID).
		Delete(&reminderRule{})
	if res.Error != nil {
		return webutil.MapDBError(res.Error)
	}
	if res.RowsAffected == 0 {
		return pkgerrors.ErrNotFound
	}
	return nil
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
	r.Post("/reminder-rules", h.createRule)
	r.Patch("/reminder-rules/{id}", h.setRule)
	r.Delete("/reminder-rules/{id}", h.deleteRule)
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
		PeriodEnd:        n.PeriodEnd.UTC().Format(time.RFC3339),
		RuleOffsetDays:   n.RuleOffsetDays,
		Amount:           n.Amount.String(),
		Currency:         n.Currency,
		CreatedAt:        n.CreatedAt.UTC().Format(time.RFC3339),
	}
	if n.ReadAt != nil {
		s := n.ReadAt.UTC().Format(time.RFC3339)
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
			UpdatedAt:  rules[i].UpdatedAt.UTC().Format(time.RFC3339),
		}
	}
	httpserver.WriteJSON(w, http.StatusOK, map[string]any{"reminder_rules": out})
}

func (h *Handler) createRule(w http.ResponseWriter, r *http.Request) {
	wsID, err := h.scope(r)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	var req struct {
		OffsetDays *int `json:"offset_days"`
	}
	if err := httpserver.DecodeJSON(w, r, &req); err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	if req.OffsetDays == nil {
		httpserver.RespondError(w, r, h.log, pkgerrors.ErrValidation.WithDetails(
			pkgerrors.Field("offset_days", "is required")))
		return
	}
	rule, err := h.svc.CreateRule(r.Context(), wsID, *req.OffsetDays)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusCreated, map[string]any{"reminder_rule": ruleDTO{
		ID:         rule.ID.String(),
		OffsetDays: rule.OffsetDays,
		Enabled:    rule.Enabled,
		UpdatedAt:  rule.UpdatedAt.UTC().Format(time.RFC3339),
	}})
}

func (h *Handler) deleteRule(w http.ResponseWriter, r *http.Request) {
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
	if err := h.svc.DeleteRule(r.Context(), wsID, id); err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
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
