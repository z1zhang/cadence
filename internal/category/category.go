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
	"gorm.io/gorm"

	"cadence/internal/platform/httpserver"
	"cadence/internal/platform/webutil"
	"cadence/internal/workspace"
	pkgerrors "cadence/pkg/errors"
)

// Category groups subscriptions for analytics and display. Categories
// form a two-level tree: a top-level category (parent_id IS NULL) may
// carry children such as 域名 / ECS / OSS under 基础设施.
type Category struct {
	ID          uuid.UUID  `gorm:"column:id;type:uuid;primaryKey"`
	WorkspaceID uuid.UUID  `gorm:"column:workspace_id;type:uuid"`
	ParentID    *uuid.UUID `gorm:"column:parent_id;type:uuid"`
	Name        string     `gorm:"column:name"`
	Icon        string     `gorm:"column:icon"`
	Color       string     `gorm:"column:color"`
	SortOrder   int        `gorm:"column:sort_order"`
	IsSystem    bool       `gorm:"column:is_system"`
	// Scope is "subscription" or "equipment"; one table serves both.
	Scope     string    `gorm:"column:scope"`
	CreatedAt time.Time `gorm:"column:created_at;type:timestamptz"`
	UpdatedAt time.Time `gorm:"column:updated_at;type:timestamptz"`

	// ItemCount is a read-only aggregate filled by List: live
	// subscriptions for a subscription category, equipment for an
	// equipment category.
	ItemCount int64 `gorm:"column:item_count;->"`
}

// TableName pins the singular table name (migration 0007).
func (Category) TableName() string { return "cadence_category" }

// Scopes partition one category table into subscription and equipment
// lists; the scope is fixed when the category is created.
const (
	ScopeSubscription = "subscription"
	ScopeEquipment    = "equipment"
)

// ValidScope reports whether the string is a known scope.
func ValidScope(scope string) bool {
	return scope == ScopeSubscription || scope == ScopeEquipment
}

// Input is the create/update payload shape. PATCH semantics: nil
// fields are left unchanged; Name is required on create. ParentID ""
// moves the category back to the top level.
type Input struct {
	Name      *string `json:"name"`
	Scope     *string `json:"scope"`
	Icon      *string `json:"icon"`
	Color     *string `json:"color"`
	SortOrder *int    `json:"sort_order"`
	ParentID  *string `json:"parent_id"`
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
	db *gorm.DB
}

// NewService builds the service.
func NewService(db *gorm.DB) *Service {
	return &Service{db: db}
}

// List returns the workspace's categories with a live count of whatever
// they group (subscriptions or equipment), ordered. An empty scope returns
// both scopes.
func (s *Service) List(ctx context.Context, workspaceID uuid.UUID, scope string) ([]Category, error) {
	if scope != "" && !ValidScope(scope) {
		return nil, webutil.Field("scope", "must be subscription or equipment")
	}
	var out []Category
	q := `
SELECT c.id, c.workspace_id, c.parent_id, c.name, c.icon, c.color, c.sort_order,
       c.is_system, c.scope, c.created_at, c.updated_at,
       CASE c.scope
         WHEN 'equipment' THEN (SELECT COUNT(*) FROM cadence_equipment e
                                 WHERE e.category_id = c.id
                                   AND e.workspace_id = c.workspace_id)
         ELSE (SELECT COUNT(*) FROM cadence_subscription s
                WHERE s.category_id = c.id
                  AND s.workspace_id = c.workspace_id
                  AND s.deleted_at IS NULL)
       END AS item_count
FROM cadence_category c
WHERE c.workspace_id = ?`
	args := []any{workspaceID}
	if scope != "" {
		q += ` AND c.scope = ?`
		args = append(args, scope)
	}
	q += ` ORDER BY c.scope, c.sort_order, c.name`
	if err := s.db.WithContext(ctx).Raw(q, args...).Scan(&out).Error; err != nil {
		return nil, fmt.Errorf("list categories: %w", err)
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
	scope := ScopeSubscription
	if in.Scope != nil && strings.TrimSpace(*in.Scope) != "" {
		scope = strings.TrimSpace(*in.Scope)
	}
	if !ValidScope(scope) {
		return Category{}, pkgerrors.ErrValidation.WithDetails(
			pkgerrors.Field("scope", "must be subscription or equipment"))
	}
	c := Category{
		ID:          uuid.New(),
		WorkspaceID: workspaceID,
		Name:        name,
		Scope:       scope,
		Icon:        icon,
		Color:       color,
		SortOrder:   sortOrder,
		IsSystem:    false,
	}
	parentID, err := s.resolveParent(ctx, workspaceID, in.ParentID, uuid.Nil, scope)
	if err != nil {
		return Category{}, err
	}
	c.ParentID = parentID
	if err := s.db.WithContext(ctx).Create(&c).Error; err != nil {
		return Category{}, mapUnique(err, name)
	}
	return c, nil
}

// Update applies a partial patch (nil fields unchanged) and returns the
// updated category.
func (s *Service) Update(ctx context.Context, workspaceID, id uuid.UUID, in Input) (Category, error) {
	existing, err := s.Get(ctx, workspaceID, id)
	if err != nil {
		return Category{}, err
	}

	if in.Scope != nil && *in.Scope != existing.Scope {
		return Category{}, webutil.Field("scope", "the scope of a category cannot change")
	}
	name := existing.Name
	icon := existing.Icon
	color := existing.Color
	sortOrder := existing.SortOrder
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

	updates := map[string]any{
		"name":       name,
		"icon":       icon,
		"color":      color,
		"sort_order": sortOrder,
		"updated_at": time.Now().UTC(),
	}
	if in.ParentID != nil && strings.TrimSpace(*in.ParentID) != "" {
		// Moving a parent under another category would create a third
		// level; make the user detach its children first.
		var children int64
		if err := s.db.WithContext(ctx).
			Model(&Category{}).
			Where("workspace_id = ? AND parent_id = ?", workspaceID, id).
			Count(&children).Error; err != nil {
			return Category{}, fmt.Errorf("count sub-categories: %w", err)
		}
		if children > 0 {
			return Category{}, webutil.Field(
				"parent_id", "this category has sub-categories; move them out first")
		}
	}
	if in.ParentID != nil {
		parentID, err := s.resolveParent(ctx, workspaceID, in.ParentID, id, existing.Scope)
		if err != nil {
			return Category{}, err
		}
		updates["parent_id"] = parentID
	}

	if err := s.db.WithContext(ctx).
		Model(&Category{}).
		Where("id = ? AND workspace_id = ?", id, workspaceID).
		Updates(updates).Error; err != nil {
		return Category{}, mapUnique(err, name)
	}
	return s.Get(ctx, workspaceID, id)
}

// resolveParent validates an optional parent reference: same workspace,
// same scope (subscription categories only nest under subscription ones,
// equipment under equipment), top level itself (one level only), and never
// the category itself. A nil pointer means "unchanged"; an empty string
// means "no parent".
func (s *Service) resolveParent(ctx context.Context, workspaceID uuid.UUID, raw *string, self uuid.UUID, scope string) (*uuid.UUID, error) {
	if raw == nil {
		return nil, nil
	}
	value := strings.TrimSpace(*raw)
	if value == "" {
		return nil, nil
	}
	id, err := uuid.Parse(value)
	if err != nil {
		return nil, webutil.Field("parent_id", "must be a UUID")
	}
	if id == self {
		return nil, webutil.Field("parent_id", "a category cannot be its own parent")
	}
	var parent Category
	err = s.db.WithContext(ctx).
		Where("id = ? AND workspace_id = ?", id, workspaceID).
		First(&parent).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, webutil.Field("parent_id", "references an unknown category in this workspace")
		}
		return nil, webutil.MapDBError(err)
	}
	if parent.ParentID != nil {
		return nil, webutil.Field("parent_id", "categories are two levels deep; pick a top-level category")
	}
	if parent.Scope != scope {
		return nil, webutil.Field("parent_id", "the parent must belong to the same scope")
	}
	return &id, nil
}

// Get fetches one category, including its live subscription count.
func (s *Service) Get(ctx context.Context, workspaceID, id uuid.UUID) (Category, error) {
	var c Category
	err := s.db.WithContext(ctx).
		Select(`cadence_category.*,
			CASE cadence_category.scope
			  WHEN 'equipment' THEN (SELECT COUNT(*) FROM cadence_equipment e
			                          WHERE e.category_id = cadence_category.id
			                            AND e.workspace_id = cadence_category.workspace_id)
			  ELSE (SELECT COUNT(*) FROM cadence_subscription s
			         WHERE s.category_id = cadence_category.id
			           AND s.workspace_id = cadence_category.workspace_id
			           AND s.deleted_at IS NULL)
			END AS item_count`).
		Where("id = ? AND workspace_id = ?", id, workspaceID).
		First(&c).Error
	if err != nil {
		return Category{}, webutil.MapDBError(err)
	}
	return c, nil
}

// Delete removes a category. Subscriptions referencing it fall back to
// no category (FK ON DELETE SET NULL (category_id), migration 0009).
// System categories are deletable too — the user owns their workspace.
func (s *Service) Delete(ctx context.Context, workspaceID, id uuid.UUID) error {
	res := s.db.WithContext(ctx).
		Where("id = ? AND workspace_id = ?", id, workspaceID).
		Delete(&Category{})
	if res.Error != nil {
		return fmt.Errorf("delete category: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return pkgerrors.ErrNotFound
	}
	return nil
}

func mapUnique(err error, name string) error {
	if webutil.IsUniqueViolation(err) {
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
	ID          string  `json:"id"`
	WorkspaceID string  `json:"workspace_id"`
	ParentID    *string `json:"parent_id"`
	Name        string  `json:"name"`
	Icon        string  `json:"icon"`
	Color       string  `json:"color"`
	SortOrder   int     `json:"sort_order"`
	Scope       string  `json:"scope"`
	IsSystem    bool    `json:"is_system"`
	CreatedAt   string  `json:"created_at"`
	UpdatedAt   string  `json:"updated_at"`

	ItemCount int64 `json:"item_count"`
}

func toDTO(c Category) CategoryDTO {
	dto := CategoryDTO{
		ID:          c.ID.String(),
		WorkspaceID: c.WorkspaceID.String(),
		Name:        c.Name,
		Icon:        c.Icon,
		Color:       c.Color,
		SortOrder:   c.SortOrder,
		IsSystem:    c.IsSystem,
		Scope:       c.Scope,
		CreatedAt:   c.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt:   c.UpdatedAt.UTC().Format(time.RFC3339),

		ItemCount: c.ItemCount,
	}
	if c.ParentID != nil {
		dto.ParentID = new(c.ParentID.String())
	}
	return dto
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
	cats, err := h.svc.List(r.Context(), wsID, r.URL.Query().Get("scope"))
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
