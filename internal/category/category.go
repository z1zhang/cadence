// Package category manages workspace-scoped subscription categories
// (plan §4.5). Reference data — lists return everything, no pagination.
package category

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
	"subtrack/internal/platform/webutil"
	"subtrack/internal/workspace"
	pkgerrors "subtrack/pkg/errors"
)

// Category groups subscriptions for analytics and display.
type Category struct {
	ID          uuid.UUID
	WorkspaceID uuid.UUID
	Name        string
	Icon        string
	Color       string
	SortOrder   int
	IsSystem    bool
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// Input is the create/update payload shape. PATCH semantics: nil
// fields are left unchanged; Name is required on create.
type Input struct {
	Name      *string `json:"name"`
	Icon      *string `json:"icon"`
	Color     *string `json:"color"`
	SortOrder *int    `json:"sort_order"`
}

// validateMerged validates the effective values after merge.
func validateMerged(name, icon, color string, sortOrder int) error {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 100 {
		return pkgerrors.ErrValidation.WithDetails(
			pkgerrors.Field("name", "must be 1-100 characters"))
	}
	if len(icon) > 100 {
		return pkgerrors.ErrValidation.WithDetails(pkgerrors.Field("icon", "must be at most 100 characters"))
	}
	if len(color) > 20 {
		return pkgerrors.ErrValidation.WithDetails(pkgerrors.Field("color", "must be at most 20 characters"))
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

// List returns the workspace's categories, ordered.
func (s *Service) List(ctx context.Context, workspaceID uuid.UUID) ([]Category, error) {
	rows, err := generated.New(s.pool).ListCategories(ctx, database.PgUUID(workspaceID))
	if err != nil {
		return nil, fmt.Errorf("list categories: %w", err)
	}
	out := make([]Category, 0, len(rows))
	for i := range rows {
		c, err := fromGenerated(rows[i])
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

// Create adds a user-defined category.
func (s *Service) Create(ctx context.Context, workspaceID uuid.UUID, in Input) (Category, error) {
	if in.Name == nil {
		return Category{}, pkgerrors.ErrValidation.WithDetails(pkgerrors.Field("name", "is required"))
	}
	name := strings.TrimSpace(*in.Name)
	icon, color := "", ""
	sortOrder := 0
	if in.Icon != nil {
		icon = *in.Icon
	}
	if in.Color != nil {
		color = *in.Color
	}
	if in.SortOrder != nil {
		sortOrder = *in.SortOrder
	}
	if err := validateMerged(name, icon, color, sortOrder); err != nil {
		return Category{}, err
	}
	row, err := generated.New(s.pool).CreateCategory(ctx, generated.CreateCategoryParams{
		WorkspaceID: database.PgUUID(workspaceID),
		Name:        name,
		Icon:        icon,
		Color:       color,
		SortOrder:   int32(sortOrder),
		IsSystem:    false,
	})
	if err != nil {
		return Category{}, mapUnique(err, name)
	}
	return fromGenerated(row)
}

// Update applies a partial patch (nil fields unchanged) and returns the
// updated category.
func (s *Service) Update(ctx context.Context, workspaceID, id uuid.UUID, in Input) (Category, error) {
	q := generated.New(s.pool)
	existing, err := q.GetCategory(ctx, generated.GetCategoryParams{
		ID:          database.PgUUID(id),
		WorkspaceID: database.PgUUID(workspaceID),
	})
	if err != nil {
		return Category{}, mapNoRows(err)
	}

	name := existing.Name
	icon := existing.Icon
	color := existing.Color
	sortOrder := int(existing.SortOrder)
	if in.Name != nil {
		name = strings.TrimSpace(*in.Name)
	}
	if in.Icon != nil {
		icon = *in.Icon
	}
	if in.Color != nil {
		color = *in.Color
	}
	if in.SortOrder != nil {
		sortOrder = *in.SortOrder
	}
	if err := validateMerged(name, icon, color, sortOrder); err != nil {
		return Category{}, err
	}

	if err := q.UpdateCategory(ctx, generated.UpdateCategoryParams{
		ID:          database.PgUUID(id),
		WorkspaceID: database.PgUUID(workspaceID),
		Name:        name,
		Icon:        icon,
		Color:       color,
		SortOrder:   int32(sortOrder),
	}); err != nil {
		return Category{}, mapUnique(err, name)
	}
	return s.Get(ctx, workspaceID, id)
}

// Get fetches one category.
func (s *Service) Get(ctx context.Context, workspaceID, id uuid.UUID) (Category, error) {
	row, err := generated.New(s.pool).GetCategory(ctx, generated.GetCategoryParams{
		ID:          database.PgUUID(id),
		WorkspaceID: database.PgUUID(workspaceID),
	})
	if err != nil {
		return Category{}, mapNoRows(err)
	}
	return fromGenerated(row)
}

// Delete removes a category. Subscriptions referencing it fall back to
// no category (FK ON DELETE SET NULL, migration 0001). System
// categories are deletable too — the user owns their workspace.
func (s *Service) Delete(ctx context.Context, workspaceID, id uuid.UUID) error {
	n, err := generated.New(s.pool).DeleteCategory(ctx, generated.DeleteCategoryParams{
		ID:          database.PgUUID(id),
		WorkspaceID: database.PgUUID(workspaceID),
	})
	if err != nil {
		return fmt.Errorf("delete category: %w", err)
	}
	if n == 0 {
		return pkgerrors.ErrNotFound
	}
	return nil
}

func fromGenerated(g generated.Category) (Category, error) {
	id, err := database.UUIDFromPg(g.ID)
	if err != nil {
		return Category{}, err
	}
	wsID, err := database.UUIDFromPg(g.WorkspaceID)
	if err != nil {
		return Category{}, err
	}
	return Category{
		ID:          id,
		WorkspaceID: wsID,
		Name:        g.Name,
		Icon:        g.Icon,
		Color:       g.Color,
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
			pkgerrors.Field("name", fmt.Sprintf("category %q already exists", name)))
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

// Routes mounts /categories. Requires auth + workspace scope.
func (h *Handler) Routes(r chi.Router) {
	r.Get("/categories", h.list)
	r.Post("/categories", h.create)
	r.Patch("/categories/{id}", h.update)
	r.Delete("/categories/{id}", h.delete)
}

// CategoryDTO is the wire representation.
type CategoryDTO struct {
	ID          string `json:"id"`
	WorkspaceID string `json:"workspace_id"`
	Name        string `json:"name"`
	Icon        string `json:"icon"`
	Color       string `json:"color"`
	SortOrder   int    `json:"sort_order"`
	IsSystem    bool   `json:"is_system"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

func toDTO(c Category) CategoryDTO {
	return CategoryDTO{
		ID:          c.ID.String(),
		WorkspaceID: c.WorkspaceID.String(),
		Name:        c.Name,
		Icon:        c.Icon,
		Color:       c.Color,
		SortOrder:   c.SortOrder,
		IsSystem:    c.IsSystem,
		CreatedAt:   c.CreatedAt.Format(time.RFC3339),
		UpdatedAt:   c.UpdatedAt.Format(time.RFC3339),
	}
}

type oneResponse struct {
	Category CategoryDTO `json:"category"`
}

type listResponse struct {
	Categories []CategoryDTO `json:"categories"`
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

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	wsID, err := h.scope(r)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	cats, err := h.svc.List(r.Context(), wsID)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	out := make([]CategoryDTO, len(cats))
	for i := range cats {
		out[i] = toDTO(cats[i])
	}
	httpserver.WriteJSON(w, http.StatusOK, listResponse{Categories: out})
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
	c, err := h.svc.Create(r.Context(), wsID, in)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusCreated, oneResponse{Category: toDTO(c)})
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
	c, err := h.svc.Update(r.Context(), wsID, id, in)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusOK, oneResponse{Category: toDTO(c)})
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
