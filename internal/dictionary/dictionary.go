// Package dictionary owns the workspace-configurable option lists: category
// trees, brands, purchase channels, equipment bundles and tags.
package dictionary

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
	"gorm.io/gorm/clause"

	"cadence/internal/platform/httpserver"
	"cadence/internal/platform/webutil"
	"cadence/internal/workspace"
	pkgerrors "cadence/pkg/errors"
)

// Kind values stored in cadence_dictionary_item.kind. The application owns
// the list; users configure entries within a kind.
const (
	KindSubscriptionCategory = "subscription_category"
	KindEquipmentCategory    = "equipment_category"
	KindBrand                = "brand"
	KindPurchaseChannel      = "purchase_channel"
	KindEquipmentBundle      = "equipment_bundle"
	KindTag                  = "tag"
)

var allKinds = []string{
	KindSubscriptionCategory,
	KindEquipmentCategory,
	KindBrand,
	KindPurchaseChannel,
	KindEquipmentBundle,
	KindTag,
}

// ValidKind reports whether kind names a dictionary kind the app understands.
func ValidKind(kind string) bool {
	for _, candidate := range allKinds {
		if candidate == kind {
			return true
		}
	}
	return false
}

// IsCategoryKind reports whether items of this kind may form a two-level tree.
func IsCategoryKind(kind string) bool {
	return kind == KindSubscriptionCategory || kind == KindEquipmentCategory
}

// Item is one dictionary entry. Only category kinds use ParentID and the
// tree fields (icon/color/sort are harmless for flat kinds).
type Item struct {
	ID          uuid.UUID  `gorm:"column:id;type:uuid;primaryKey"`
	WorkspaceID uuid.UUID  `gorm:"column:workspace_id;type:uuid"`
	Kind        string     `gorm:"column:kind"`
	ParentID    *uuid.UUID `gorm:"column:parent_id;type:uuid"`
	Name        string     `gorm:"column:name"`
	Icon        string     `gorm:"column:icon"`
	Color       string     `gorm:"column:color"`
	SortOrder   int        `gorm:"column:sort_order"`
	IsSystem    bool       `gorm:"column:is_system"`
	CreatedAt   time.Time  `gorm:"column:created_at;type:timestamptz"`
	UpdatedAt   time.Time  `gorm:"column:updated_at;type:timestamptz"`

	// ItemCount is a read-only aggregate filled by List/Get.
	ItemCount int64 `gorm:"column:item_count;->"`
}

// TableName pins the singular, prefixed table name.
func (Item) TableName() string { return "cadence_dictionary_item" }

// Input is the create/update payload. Kind is required on create and fixed
// on update. PATCH semantics: nil fields are unchanged; an empty parent_id
// clears the parent.
type Input struct {
	Kind      *string `json:"kind"`
	Name      *string `json:"name"`
	Icon      *string `json:"icon"`
	Color     *string `json:"color"`
	SortOrder *int    `json:"sort_order"`
	ParentID  *string `json:"parent_id"`
}

func maxNameLength(kind string) int {
	switch kind {
	case KindSubscriptionCategory, KindEquipmentCategory, KindTag:
		return 100
	case KindBrand, KindEquipmentBundle:
		return 120
	case KindPurchaseChannel:
		return 160
	default:
		return 100
	}
}

func validateMerged(kind, name, icon, color string, sortOrder int) error {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > maxNameLength(kind) {
		return pkgerrors.ErrValidation.WithDetails(
			pkgerrors.Field("name", fmt.Sprintf("must be 1-%d characters", maxNameLength(kind))))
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

const itemCountExpr = `CASE di.kind
    WHEN 'subscription_category' THEN (
        SELECT COUNT(*) FROM cadence_subscription s
        WHERE s.category_id = di.id
          AND s.workspace_id = di.workspace_id
          AND s.deleted_at IS NULL)
    WHEN 'equipment_category' THEN (
        SELECT COUNT(*) FROM cadence_equipment e
        WHERE e.category_id = di.id
          AND e.workspace_id = di.workspace_id)
    WHEN 'brand' THEN (
        SELECT COUNT(*) FROM cadence_equipment e
        WHERE e.brand_id = di.id
          AND e.workspace_id = di.workspace_id)
    WHEN 'purchase_channel' THEN (
        SELECT COUNT(*) FROM cadence_equipment e
        WHERE e.purchase_channel_id = di.id
          AND e.workspace_id = di.workspace_id)
    WHEN 'equipment_bundle' THEN (
        SELECT COUNT(*) FROM cadence_equipment e
        WHERE e.bundle_id = di.id
          AND e.workspace_id = di.workspace_id)
    WHEN 'tag' THEN (
        (SELECT COUNT(*) FROM cadence_tag ct
         JOIN cadence_subscription s
           ON s.id = ct.target_id AND s.workspace_id = ct.workspace_id
         WHERE ct.tag_id = di.id AND ct.workspace_id = di.workspace_id
           AND ct.target_type = 'subscription'
           AND s.deleted_at IS NULL)
        + (SELECT COUNT(*) FROM cadence_tag ct
           WHERE ct.tag_id = di.id AND ct.workspace_id = di.workspace_id
             AND ct.target_type = 'equipment'))
    ELSE 0
END`

const itemSelect = `SELECT di.id, di.workspace_id, di.kind, di.parent_id, di.name,
       di.icon, di.color, di.sort_order, di.is_system,
       di.created_at, di.updated_at, ` + itemCountExpr + ` AS item_count
FROM cadence_dictionary_item di`

// Service implements the dictionary rules.
type Service struct {
	db *gorm.DB
}

// NewService builds the service.
func NewService(db *gorm.DB) *Service {
	return &Service{db: db}
}

// List returns the workspace's dictionary items. An empty kind returns all
// kinds; a non-empty kind must be valid.
func (s *Service) List(ctx context.Context, workspaceID uuid.UUID, kind string) ([]Item, error) {
	if kind != "" && !ValidKind(kind) {
		return nil, webutil.Field("kind", "must be a known dictionary kind")
	}
	query := itemSelect + ` WHERE di.workspace_id = ?`
	args := []any{workspaceID}
	if kind != "" {
		query += ` AND di.kind = ?`
		args = append(args, kind)
	}
	query += ` ORDER BY di.kind, di.sort_order, di.name`
	var out []Item
	if err := s.db.WithContext(ctx).Raw(query, args...).Scan(&out).Error; err != nil {
		return nil, fmt.Errorf("list dictionary: %w", err)
	}
	return out, nil
}

// Get fetches one dictionary item with its usage count.
func (s *Service) Get(ctx context.Context, workspaceID, id uuid.UUID) (Item, error) {
	var out []Item
	if err := s.db.WithContext(ctx).
		Raw(itemSelect+` WHERE di.workspace_id = ? AND di.id = ?`, workspaceID, id).
		Scan(&out).Error; err != nil {
		return Item{}, webutil.MapDBError(err)
	}
	if len(out) == 0 {
		return Item{}, webutil.MapDBError(gorm.ErrRecordNotFound)
	}
	return out[0], nil
}

// Resolve finds a dictionary item by kind/name or creates it. It is used by
// equipment and tags for user-entered names (auto-creating a new entry).
func (s *Service) Resolve(ctx context.Context, workspaceID uuid.UUID, kind, name string) (Item, error) {
	if !ValidKind(kind) {
		return Item{}, webutil.Field("kind", "must be a known dictionary kind")
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return Item{}, pkgerrors.ErrValidation.WithDetails(pkgerrors.Field("name", "is required"))
	}
	if err := validateMerged(kind, name, "", "", 0); err != nil {
		return Item{}, err
	}

	var item Item
	err := s.db.WithContext(ctx).
		Where("workspace_id = ? AND kind = ? AND name = ?", workspaceID, kind, name).
		First(&item).Error
	if err == nil {
		return item, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return Item{}, webutil.MapDBError(err)
	}

	candidate := Item{ID: uuid.New(), WorkspaceID: workspaceID, Kind: kind, Name: name}
	if err := s.db.WithContext(ctx).
		Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "workspace_id"}, {Name: "kind"}, {Name: "name"}},
			DoNothing: true,
		}).
		Create(&candidate).Error; err != nil {
		return Item{}, webutil.MapDBError(err)
	}
	if err := s.db.WithContext(ctx).
		Where("workspace_id = ? AND kind = ? AND name = ?", workspaceID, kind, name).
		First(&item).Error; err != nil {
		return Item{}, webutil.MapDBError(err)
	}
	return item, nil
}

// Create adds a user-defined dictionary item.
func (s *Service) Create(ctx context.Context, workspaceID uuid.UUID, in Input) (Item, error) {
	if in.Kind == nil || strings.TrimSpace(*in.Kind) == "" {
		return Item{}, pkgerrors.ErrValidation.WithDetails(pkgerrors.Field("kind", "is required"))
	}
	kind := strings.TrimSpace(*in.Kind)
	if !ValidKind(kind) {
		return Item{}, pkgerrors.ErrValidation.WithDetails(pkgerrors.Field("kind", "must be a known dictionary kind"))
	}
	if in.Name == nil {
		return Item{}, pkgerrors.ErrValidation.WithDetails(pkgerrors.Field("name", "is required"))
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
	if err := validateMerged(kind, name, icon, color, sortOrder); err != nil {
		return Item{}, err
	}

	var parentID *uuid.UUID
	if in.ParentID != nil && strings.TrimSpace(*in.ParentID) != "" {
		if !IsCategoryKind(kind) {
			return Item{}, pkgerrors.ErrValidation.WithDetails(
				pkgerrors.Field("parent_id", "is only valid for category kinds"))
		}
		var err error
		parentID, err = s.resolveParent(ctx, workspaceID, in.ParentID, uuid.Nil, kind)
		if err != nil {
			return Item{}, err
		}
	}

	item := Item{
		ID:          uuid.New(),
		WorkspaceID: workspaceID,
		Kind:        kind,
		ParentID:    parentID,
		Name:        name,
		Icon:        icon,
		Color:       color,
		SortOrder:   sortOrder,
		IsSystem:    false,
	}
	if err := s.db.WithContext(ctx).Create(&item).Error; err != nil {
		return Item{}, mapUnique(err, name)
	}
	return s.Get(ctx, workspaceID, item.ID)
}

// Update applies a partial patch. Kind is immutable.
func (s *Service) Update(ctx context.Context, workspaceID, id uuid.UUID, in Input) (Item, error) {
	existing, err := s.Get(ctx, workspaceID, id)
	if err != nil {
		return Item{}, err
	}
	if in.Kind != nil && strings.TrimSpace(*in.Kind) != existing.Kind {
		return Item{}, webutil.Field("kind", "the kind of a dictionary item cannot change")
	}

	name, icon, color, sortOrder := existing.Name, existing.Icon, existing.Color, existing.SortOrder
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
	if err := validateMerged(existing.Kind, name, icon, color, sortOrder); err != nil {
		return Item{}, err
	}

	updates := map[string]any{
		"name":       name,
		"icon":       icon,
		"color":      color,
		"sort_order": sortOrder,
		"updated_at": time.Now().UTC(),
	}
	if in.ParentID != nil {
		if strings.TrimSpace(*in.ParentID) == "" {
			updates["parent_id"] = nil
		} else {
			if !IsCategoryKind(existing.Kind) {
				return Item{}, pkgerrors.ErrValidation.WithDetails(
					pkgerrors.Field("parent_id", "is only valid for category kinds"))
			}
			var children int64
			if err := s.db.WithContext(ctx).
				Model(&Item{}).
				Where("workspace_id = ? AND parent_id = ?", workspaceID, id).
				Count(&children).Error; err != nil {
				return Item{}, fmt.Errorf("count sub-items: %w", err)
			}
			if children > 0 {
				return Item{}, webutil.Field(
					"parent_id", "this item has sub-items; move them out first")
			}
			parentID, err := s.resolveParent(ctx, workspaceID, in.ParentID, id, existing.Kind)
			if err != nil {
				return Item{}, err
			}
			updates["parent_id"] = parentID
		}
	}

	if err := s.db.WithContext(ctx).
		Model(&Item{}).
		Where("id = ? AND workspace_id = ?", id, workspaceID).
		Updates(updates).Error; err != nil {
		return Item{}, mapUnique(err, name)
	}
	return s.Get(ctx, workspaceID, id)
}

func (s *Service) resolveParent(ctx context.Context, workspaceID uuid.UUID, raw *string, self uuid.UUID, kind string) (*uuid.UUID, error) {
	value := strings.TrimSpace(*raw)
	if value == "" {
		return nil, nil
	}
	id, err := uuid.Parse(value)
	if err != nil {
		return nil, webutil.Field("parent_id", "must be a UUID")
	}
	if id == self {
		return nil, webutil.Field("parent_id", "an item cannot be its own parent")
	}
	var parent Item
	err = s.db.WithContext(ctx).
		Where("id = ? AND workspace_id = ?", id, workspaceID).
		First(&parent).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, webutil.Field("parent_id", "references an unknown item in this workspace")
		}
		return nil, webutil.MapDBError(err)
	}
	if parent.ParentID != nil {
		return nil, webutil.Field("parent_id", "categories are two levels deep; pick a top-level category")
	}
	if parent.Kind != kind {
		return nil, webutil.Field("parent_id", "the parent must belong to the same kind")
	}
	return &id, nil
}

// Delete removes one dictionary item. Referencing rows are handled by the
// database (SET NULL for categories/brands/channels/bundles, CASCADE for tags).
func (s *Service) Delete(ctx context.Context, workspaceID, id uuid.UUID) error {
	res := s.db.WithContext(ctx).
		Where("id = ? AND workspace_id = ?", id, workspaceID).
		Delete(&Item{})
	if res.Error != nil {
		return fmt.Errorf("delete dictionary item: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return pkgerrors.ErrNotFound
	}
	return nil
}

// NormalizeTagNames trims, drops blanks and deduplicates tag names.
func NormalizeTagNames(names []string) ([]string, error) {
	out := make([]string, 0, len(names))
	seen := map[string]struct{}{}
	for _, raw := range names {
		name := strings.TrimSpace(raw)
		if name == "" {
			continue
		}
		if len(name) > maxNameLength(KindTag) {
			return nil, pkgerrors.ErrValidation.WithDetails(
				pkgerrors.Field("tags", fmt.Sprintf("each tag must be 1-%d characters", maxNameLength(KindTag))))
		}
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		out = append(out, name)
	}
	if len(out) > 50 {
		return nil, pkgerrors.ErrValidation.WithDetails(pkgerrors.Field("tags", "at most 50 tags"))
	}
	return out, nil
}

func (s *Service) resolveTagIDs(ctx context.Context, workspaceID uuid.UUID, names []string) ([]uuid.UUID, error) {
	ids := make([]uuid.UUID, 0, len(names))
	for _, name := range names {
		item, err := s.Resolve(ctx, workspaceID, KindTag, name)
		if err != nil {
			return nil, err
		}
		ids = append(ids, item.ID)
	}
	return ids, nil
}

// SetSubscriptionTags replaces the tag set for one subscription. Tags are
// identified by name; unknown names create tag dictionary entries.
func (s *Service) SetSubscriptionTags(ctx context.Context, workspaceID, subscriptionID uuid.UUID, names []string) error {
	normalized, err := NormalizeTagNames(names)
	if err != nil {
		return err
	}
	ids, err := s.resolveTagIDs(ctx, workspaceID, normalized)
	if err != nil {
		return err
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(
			`DELETE FROM cadence_tag WHERE workspace_id = ? AND target_type = 'subscription' AND target_id = ?`,
			workspaceID, subscriptionID,
		).Error; err != nil {
			return webutil.MapDBError(err)
		}
		for _, tagID := range ids {
			if err := tx.Exec(
				`INSERT INTO cadence_tag (workspace_id, tag_id, target_type, target_id) VALUES (?, ?, 'subscription', ?)`,
				workspaceID, tagID, subscriptionID,
			).Error; err != nil {
				return webutil.MapDBError(err)
			}
		}
		return nil
	})
}

// SetEquipmentTags replaces the tag set for one piece of equipment.
func (s *Service) SetEquipmentTags(ctx context.Context, workspaceID, equipmentID uuid.UUID, names []string) error {
	normalized, err := NormalizeTagNames(names)
	if err != nil {
		return err
	}
	ids, err := s.resolveTagIDs(ctx, workspaceID, normalized)
	if err != nil {
		return err
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(
			`DELETE FROM cadence_tag WHERE workspace_id = ? AND target_type = 'equipment' AND target_id = ?`,
			workspaceID, equipmentID,
		).Error; err != nil {
			return webutil.MapDBError(err)
		}
		for _, tagID := range ids {
			if err := tx.Exec(
				`INSERT INTO cadence_tag (workspace_id, tag_id, target_type, target_id) VALUES (?, ?, 'equipment', ?)`,
				workspaceID, tagID, equipmentID,
			).Error; err != nil {
				return webutil.MapDBError(err)
			}
		}
		return nil
	})
}

// SubscriptionTags loads tag names for a batch of subscriptions.
func (s *Service) SubscriptionTags(ctx context.Context, workspaceID uuid.UUID, ids []uuid.UUID) (map[uuid.UUID][]string, error) {
	out := make(map[uuid.UUID][]string, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	var rows []struct {
		ID   uuid.UUID `gorm:"column:id"`
		Name string    `gorm:"column:name"`
	}
	err := s.db.WithContext(ctx).Raw(`
		SELECT ct.target_id AS id, di.name
		FROM cadence_tag ct
		JOIN cadence_dictionary_item di
		  ON di.id = ct.tag_id AND di.workspace_id = ct.workspace_id AND di.kind = 'tag'
		WHERE ct.workspace_id = ? AND ct.target_type = 'subscription'
		  AND ct.target_id IN ?
		ORDER BY di.sort_order, di.name`, workspaceID, ids).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("load subscription tags: %w", err)
	}
	for _, row := range rows {
		out[row.ID] = append(out[row.ID], row.Name)
	}
	return out, nil
}

// EquipmentTags loads tag names for a batch of equipment rows.
func (s *Service) EquipmentTags(ctx context.Context, workspaceID uuid.UUID, ids []uuid.UUID) (map[uuid.UUID][]string, error) {
	out := make(map[uuid.UUID][]string, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	var rows []struct {
		ID   uuid.UUID `gorm:"column:id"`
		Name string    `gorm:"column:name"`
	}
	err := s.db.WithContext(ctx).Raw(`
		SELECT ct.target_id AS id, di.name
		FROM cadence_tag ct
		JOIN cadence_dictionary_item di
		  ON di.id = ct.tag_id AND di.workspace_id = ct.workspace_id AND di.kind = 'tag'
		WHERE ct.workspace_id = ? AND ct.target_type = 'equipment'
		  AND ct.target_id IN ?
		ORDER BY di.sort_order, di.name`, workspaceID, ids).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("load equipment tags: %w", err)
	}
	for _, row := range rows {
		out[row.ID] = append(out[row.ID], row.Name)
	}
	return out, nil
}

func mapUnique(err error, name string) error {
	if webutil.IsUniqueViolation(err) {
		return pkgerrors.ErrConflict.WithDetails(
			pkgerrors.Field("name", fmt.Sprintf("dictionary item %q already exists", name)))
	}
	return err
}

// Handler exposes /dictionary. Requires auth + workspace scope.
type Handler struct {
	svc *Service
	log *slog.Logger
}

// NewHandler builds the handler.
func NewHandler(svc *Service, log *slog.Logger) *Handler {
	return &Handler{svc: svc, log: log}
}

// Routes mounts /dictionary endpoints.
func (h *Handler) Routes(r chi.Router) {
	r.Get("/dictionary", h.list)
	r.Post("/dictionary", h.create)
	r.Patch("/dictionary/{id}", h.update)
	r.Delete("/dictionary/{id}", h.delete)
	// Compatibility surface for the pre-dictionary category endpoints.
	r.Get("/categories", h.listCategories)
	r.Post("/categories", h.createCategory)
	r.Patch("/categories/{id}", h.updateCategory)
	r.Delete("/categories/{id}", h.deleteCategory)
}

// ItemDTO is the wire representation.
type ItemDTO struct {
	ID          string  `json:"id"`
	WorkspaceID string  `json:"workspace_id"`
	Kind        string  `json:"kind"`
	ParentID    *string `json:"parent_id"`
	Name        string  `json:"name"`
	Icon        string  `json:"icon"`
	Color       string  `json:"color"`
	SortOrder   int     `json:"sort_order"`
	IsSystem    bool    `json:"is_system"`
	CreatedAt   string  `json:"created_at"`
	UpdatedAt   string  `json:"updated_at"`
	ItemCount   int64   `json:"item_count"`
}

func toDTO(item Item) ItemDTO {
	dto := ItemDTO{
		ID:          item.ID.String(),
		WorkspaceID: item.WorkspaceID.String(),
		Kind:        item.Kind,
		Name:        item.Name,
		Icon:        item.Icon,
		Color:       item.Color,
		SortOrder:   item.SortOrder,
		IsSystem:    item.IsSystem,
		CreatedAt:   item.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt:   item.UpdatedAt.UTC().Format(time.RFC3339),
		ItemCount:   item.ItemCount,
	}
	if item.ParentID != nil {
		dto.ParentID = new(item.ParentID.String())
	}
	return dto
}

type oneResponse struct {
	Item ItemDTO `json:"item"`
}

type listResponse struct {
	Items []ItemDTO `json:"items"`
}

type statusResponse struct {
	Status string `json:"status"`
}

// CategoryDTO is the legacy /categories wire representation. New clients use
// ItemDTO and the /dictionary endpoints.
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
	ItemCount   int64   `json:"item_count"`
}

type categoryInput struct {
	Scope     *string `json:"scope"`
	Name      *string `json:"name"`
	Icon      *string `json:"icon"`
	Color     *string `json:"color"`
	SortOrder *int    `json:"sort_order"`
	ParentID  *string `json:"parent_id"`
}

type categoryOneResponse struct {
	Category CategoryDTO `json:"category"`
}

type categoryListResponse struct {
	Categories []CategoryDTO `json:"categories"`
}

func scopeKind(scope string) (string, bool) {
	switch scope {
	case "subscription":
		return KindSubscriptionCategory, true
	case "equipment":
		return KindEquipmentCategory, true
	default:
		return "", false
	}
}

func kindScope(kind string) string {
	if kind == KindEquipmentCategory {
		return "equipment"
	}
	return "subscription"
}

func toCategoryDTO(item Item) CategoryDTO {
	dto := CategoryDTO{
		ID:          item.ID.String(),
		WorkspaceID: item.WorkspaceID.String(),
		Name:        item.Name,
		Icon:        item.Icon,
		Color:       item.Color,
		SortOrder:   item.SortOrder,
		Scope:       kindScope(item.Kind),
		IsSystem:    item.IsSystem,
		CreatedAt:   item.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt:   item.UpdatedAt.UTC().Format(time.RFC3339),
		ItemCount:   item.ItemCount,
	}
	if item.ParentID != nil {
		dto.ParentID = new(item.ParentID.String())
	}
	return dto
}

func (h *Handler) listCategories(w http.ResponseWriter, r *http.Request) {
	wsID, err := h.scope(r)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	scope := r.URL.Query().Get("scope")
	var items []Item
	if scope == "" {
		for _, kind := range []string{KindSubscriptionCategory, KindEquipmentCategory} {
			part, err := h.svc.List(r.Context(), wsID, kind)
			if err != nil {
				httpserver.RespondError(w, r, h.log, err)
				return
			}
			items = append(items, part...)
		}
	} else {
		kind, ok := scopeKind(scope)
		if !ok {
			httpserver.RespondError(w, r, h.log,
				pkgerrors.ErrValidation.WithDetails(pkgerrors.Field("scope", "must be subscription or equipment")))
			return
		}
		items, err = h.svc.List(r.Context(), wsID, kind)
		if err != nil {
			httpserver.RespondError(w, r, h.log, err)
			return
		}
	}
	out := make([]CategoryDTO, len(items))
	for i := range items {
		out[i] = toCategoryDTO(items[i])
	}
	httpserver.WriteJSON(w, http.StatusOK, categoryListResponse{Categories: out})
}

func (h *Handler) createCategory(w http.ResponseWriter, r *http.Request) {
	wsID, err := h.scope(r)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	var in categoryInput
	if err := httpserver.DecodeJSON(w, r, &in); err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	scope := "subscription"
	if in.Scope != nil && strings.TrimSpace(*in.Scope) != "" {
		scope = strings.TrimSpace(*in.Scope)
	}
	kind, ok := scopeKind(scope)
	if !ok {
		httpserver.RespondError(w, r, h.log,
			pkgerrors.ErrValidation.WithDetails(pkgerrors.Field("scope", "must be subscription or equipment")))
		return
	}
	item, err := h.svc.Create(r.Context(), wsID, Input{
		Kind: &kind, Name: in.Name, Icon: in.Icon, Color: in.Color,
		SortOrder: in.SortOrder, ParentID: in.ParentID,
	})
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusCreated, categoryOneResponse{Category: toCategoryDTO(item)})
}

func (h *Handler) updateCategory(w http.ResponseWriter, r *http.Request) {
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
	existing, err := h.svc.Get(r.Context(), wsID, id)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	var in categoryInput
	if err := httpserver.DecodeJSON(w, r, &in); err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	if in.Scope != nil && strings.TrimSpace(*in.Scope) != "" {
		kind, ok := scopeKind(strings.TrimSpace(*in.Scope))
		if !ok {
			httpserver.RespondError(w, r, h.log,
				pkgerrors.ErrValidation.WithDetails(pkgerrors.Field("scope", "must be subscription or equipment")))
			return
		}
		if kind != existing.Kind {
			httpserver.RespondError(w, r, h.log,
				webutil.Field("scope", "the scope of a category cannot change"))
			return
		}
	}
	item, err := h.svc.Update(r.Context(), wsID, id, Input{
		Name: in.Name, Icon: in.Icon, Color: in.Color,
		SortOrder: in.SortOrder, ParentID: in.ParentID,
	})
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusOK, categoryOneResponse{Category: toCategoryDTO(item)})
}

func (h *Handler) deleteCategory(w http.ResponseWriter, r *http.Request) {
	h.delete(w, r)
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
	items, err := h.svc.List(r.Context(), wsID, r.URL.Query().Get("kind"))
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	out := make([]ItemDTO, len(items))
	for i := range items {
		out[i] = toDTO(items[i])
	}
	httpserver.WriteJSON(w, http.StatusOK, listResponse{Items: out})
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
	item, err := h.svc.Create(r.Context(), wsID, in)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusCreated, oneResponse{Item: toDTO(item)})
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
	item, err := h.svc.Update(r.Context(), wsID, id, in)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusOK, oneResponse{Item: toDTO(item)})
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
