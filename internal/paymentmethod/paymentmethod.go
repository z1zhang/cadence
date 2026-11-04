// Package paymentmethod manages workspace-scoped payment methods
// (plan §4.6). Display metadata only — never card numbers or other
// payment credentials.
package paymentmethod

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"subtrack/internal/db/generated"
	"subtrack/internal/platform/database"
	"subtrack/internal/platform/httpserver"
	"subtrack/internal/workspace"
	pkgerrors "subtrack/pkg/errors"
)

// PaymentMethod labels how a subscription is paid.
type PaymentMethod struct {
	ID          uuid.UUID
	WorkspaceID uuid.UUID
	Name        string
	Description string
	SortOrder   int
	IsSystem    bool
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// Input is the create/update payload shape. PATCH semantics: nil
// fields are left unchanged; Name is required on create.
type Input struct {
	Name        *string `json:"name"`
	Description *string `json:"description"`
	SortOrder   *int    `json:"sort_order"`
}

// validateMerged validates the effective values after merge.
func validateMerged(name, description string, sortOrder int) error {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 100 {
		return pkgerrors.ErrValidation.WithDetails(
			pkgerrors.Field("name", "must be 1-100 characters"))
	}
	if len(description) > 200 {
		return pkgerrors.ErrValidation.WithDetails(
			pkgerrors.Field("description", "must be at most 200 characters"))
	}
	if sortOrder < 0 || sortOrder > 100000 {
		return pkgerrors.ErrValidation.WithDetails(pkgerrors.Field("sort_order", "must be 0-100000"))
	}
	return nil
}

// Service implements the business rules.
type Service struct {
	pool *pgxpool.Pool
}

// NewService builds the service.
func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

// List returns the workspace's payment methods, ordered.
func (s *Service) List(ctx context.Context, workspaceID uuid.UUID) ([]PaymentMethod, error) {
	rows, err := generated.New(s.pool).ListPaymentMethods(ctx, database.PgUUID(workspaceID))
	if err != nil {
		return nil, fmt.Errorf("list payment methods: %w", err)
	}
	out := make([]PaymentMethod, 0, len(rows))
	for i := range rows {
		pm, err := fromGenerated(rows[i])
		if err != nil {
			return nil, err
		}
		out = append(out, pm)
	}
	return out, nil
}

// Create adds a user-defined payment method.
func (s *Service) Create(ctx context.Context, workspaceID uuid.UUID, in Input) (PaymentMethod, error) {
	if in.Name == nil {
		return PaymentMethod{}, pkgerrors.ErrValidation.WithDetails(pkgerrors.Field("name", "is required"))
	}
	name := strings.TrimSpace(*in.Name)
	description := ""
	sortOrder := 0
	if in.Description != nil {
		description = *in.Description
	}
	if in.SortOrder != nil {
		sortOrder = *in.SortOrder
	}
	if err := validateMerged(name, description, sortOrder); err != nil {
		return PaymentMethod{}, err
	}
	row, err := generated.New(s.pool).CreatePaymentMethod(ctx, generated.CreatePaymentMethodParams{
		WorkspaceID: database.PgUUID(workspaceID),
		Name:        name,
		Description: description,
		SortOrder:   int32(sortOrder),
		IsSystem:    false,
	})
	if err != nil {
		return PaymentMethod{}, mapUnique(err, name)
	}
	return fromGenerated(row)
}

// Get fetches one payment method.
func (s *Service) Get(ctx context.Context, workspaceID, id uuid.UUID) (PaymentMethod, error) {
	row, err := generated.New(s.pool).GetPaymentMethod(ctx, generated.GetPaymentMethodParams{
		ID:          database.PgUUID(id),
		WorkspaceID: database.PgUUID(workspaceID),
	})
	if err != nil {
		return PaymentMethod{}, mapNoRows(err)
	}
	return fromGenerated(row)
}

// Update applies a partial patch (nil fields unchanged).
func (s *Service) Update(ctx context.Context, workspaceID, id uuid.UUID, in Input) (PaymentMethod, error) {
	q := generated.New(s.pool)
	existing, err := q.GetPaymentMethod(ctx, generated.GetPaymentMethodParams{
		ID:          database.PgUUID(id),
		WorkspaceID: database.PgUUID(workspaceID),
	})
	if err != nil {
		return PaymentMethod{}, mapNoRows(err)
	}

	name := existing.Name
	description := existing.Description
	sortOrder := int(existing.SortOrder)
	if in.Name != nil {
		name = strings.TrimSpace(*in.Name)
	}
	if in.Description != nil {
		description = *in.Description
	}
	if in.SortOrder != nil {
		sortOrder = *in.SortOrder
	}
	if err := validateMerged(name, description, sortOrder); err != nil {
		return PaymentMethod{}, err
	}

	if err := q.UpdatePaymentMethod(ctx, generated.UpdatePaymentMethodParams{
		ID:          database.PgUUID(id),
		WorkspaceID: database.PgUUID(workspaceID),
		Name:        name,
		Description: description,
		SortOrder:   int32(sortOrder),
	}); err != nil {
		return PaymentMethod{}, mapUnique(err, name)
	}
	return s.Get(ctx, workspaceID, id)
}

// Delete removes a payment method. Subscriptions referencing it fall
// back to none (FK ON DELETE SET NULL, migration 0001).
func (s *Service) Delete(ctx context.Context, workspaceID, id uuid.UUID) error {
	n, err := generated.New(s.pool).DeletePaymentMethod(ctx, generated.DeletePaymentMethodParams{
		ID:          database.PgUUID(id),
		WorkspaceID: database.PgUUID(workspaceID),
	})
	if err != nil {
		return fmt.Errorf("delete payment method: %w", err)
	}
	if n == 0 {
		return pkgerrors.ErrNotFound
	}
	return nil
}

func fromGenerated(g generated.PaymentMethod) (PaymentMethod, error) {
	id, err := database.UUIDFromPg(g.ID)
	if err != nil {
		return PaymentMethod{}, err
	}
	wsID, err := database.UUIDFromPg(g.WorkspaceID)
	if err != nil {
		return PaymentMethod{}, err
	}
	return PaymentMethod{
		ID:          id,
		WorkspaceID: wsID,
		Name:        g.Name,
		Description: g.Description,
		SortOrder:   int(g.SortOrder),
		IsSystem:    g.IsSystem,
		CreatedAt:   g.CreatedAt.Time,
		UpdatedAt:   g.UpdatedAt.Time,
	}, nil
}

func mapNoRows(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return pkgerrors.ErrNotFound
	}
	return err
}

func mapUnique(err error, name string) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return pkgerrors.ErrConflict.WithDetails(
			pkgerrors.Field("name", fmt.Sprintf("payment method %q already exists", name)))
	}
	return err
}

// Handler exposes the REST endpoints (plan §8.5).
type Handler struct {
	svc *Service
	log *slog.Logger
}

// NewHandler builds the handler.
func NewHandler(svc *Service, log *slog.Logger) *Handler {
	return &Handler{svc: svc, log: log}
}

// Routes mounts /payment-methods. Requires auth + workspace scope.
func (h *Handler) Routes(r chi.Router) {
	r.Get("/payment-methods", h.list)
	r.Post("/payment-methods", h.create)
	r.Patch("/payment-methods/{id}", h.update)
	r.Delete("/payment-methods/{id}", h.delete)
}

// PaymentMethodDTO is the wire representation.
type PaymentMethodDTO struct {
	ID          string `json:"id"`
	WorkspaceID string `json:"workspace_id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	SortOrder   int    `json:"sort_order"`
	IsSystem    bool   `json:"is_system"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

func toDTO(pm PaymentMethod) PaymentMethodDTO {
	return PaymentMethodDTO{
		ID:          pm.ID.String(),
		WorkspaceID: pm.WorkspaceID.String(),
		Name:        pm.Name,
		Description: pm.Description,
		SortOrder:   pm.SortOrder,
		IsSystem:    pm.IsSystem,
		CreatedAt:   pm.CreatedAt.Format(time.RFC3339),
		UpdatedAt:   pm.UpdatedAt.Format(time.RFC3339),
	}
}

type oneResponse struct {
	PaymentMethod PaymentMethodDTO `json:"payment_method"`
}

type listResponse struct {
	PaymentMethods []PaymentMethodDTO `json:"payment_methods"`
}

type statusResponse struct {
	Status string `json:"status"`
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

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	wsID, err := h.scope(r)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	pms, err := h.svc.List(r.Context(), wsID)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	out := make([]PaymentMethodDTO, len(pms))
	for i := range pms {
		out[i] = toDTO(pms[i])
	}
	httpserver.WriteJSON(w, http.StatusOK, listResponse{PaymentMethods: out})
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
	pm, err := h.svc.Create(r.Context(), wsID, in)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusCreated, oneResponse{PaymentMethod: toDTO(pm)})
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
	pm, err := h.svc.Update(r.Context(), wsID, id, in)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusOK, oneResponse{PaymentMethod: toDTO(pm)})
}

func (h *Handler) delete(w http.ResponseWriter, r *http.Request) {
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
	if err := h.svc.Delete(r.Context(), wsID, id); err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusOK, statusResponse{Status: "deleted"})
}
