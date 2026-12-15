package equipment

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"cadence/internal/platform/webutil"
)

// Filter narrows a list query. Empty fields mean "no filter".
type Filter struct {
	// Status filters by life-cycle state ("in_use", "retired", …).
	Status string
	// CategoryIDs filters by equipment category ids (multi-select). Each
	// selected category includes its sub-categories unless ExactCategory is
	// set.
	CategoryIDs []string
	// ExactCategory matches CategoryIDs only, ignoring their children.
	ExactCategory bool
	// Q is a case-insensitive substring match on name/brand/model.
	Q string
	// BundleID filters to members of one bundle.
	BundleID string
	// Archived selects terminal items (retired/sold/lost) when true and
	// active ones (in_use/idle) when false. nil includes every status, which
	// aggregate consumers like the dashboard rely on.
	Archived *bool
	// Sort is one of purchase_desc, daily_asc, daily_desc, price_desc, name.
	// Daily sorts happen in the service (they depend on today's date).
	Sort string
	// Page is the 1-based page number for the list endpoint.
	Page int
	// PageSize is clamped to 1..100 (default 50).
	PageSize int
}

// PageSizeClamped clamps the page size to the allowed range.
func (f Filter) PageSizeClamped() int {
	if f.PageSize < 1 {
		return 50
	}
	if f.PageSize > 100 {
		return 100
	}
	return f.PageSize
}

// Offset is the row offset for the page.
func (f Filter) Offset() int {
	return (max(f.Page, 1) - 1) * f.PageSizeClamped()
}

// Repository is the persistence boundary for equipment.
type Repository interface {
	// List returns the workspace's equipment, newest purchase first.
	List(ctx context.Context, workspaceID uuid.UUID, f Filter) ([]Equipment, error)
	// Get returns one item or a mapped not-found error.
	Get(ctx context.Context, workspaceID, id uuid.UUID) (Equipment, error)
	// Create inserts one row.
	Create(ctx context.Context, e Equipment) (Equipment, error)
	// Update writes the editable columns of one row.
	Update(ctx context.Context, e Equipment) (Equipment, error)
	// Delete removes one row.
	Delete(ctx context.Context, workspaceID, id uuid.UUID) error
}

// GORMRepository is the *gorm.DB-backed implementation.
type GORMRepository struct {
	db *gorm.DB
}

// NewRepository builds the repository.
func NewRepository(db *gorm.DB) *GORMRepository { return &GORMRepository{db: db} }

// List implements Repository.
func (r *GORMRepository) List(ctx context.Context, workspaceID uuid.UUID, f Filter) ([]Equipment, error) {
	q := r.db.WithContext(ctx).
		Where("workspace_id = ?", workspaceID)
	if f.Status != "" {
		q = q.Where("status = ?", f.Status)
	}
	if f.Archived != nil {
		if *f.Archived {
			q = q.Where("status IN ?", []string{"retired", "sold", "lost"})
		} else {
			q = q.Where("status IN ?", []string{"in_use", "idle"})
		}
	}
	if len(f.CategoryIDs) > 0 {
		ids := make([]uuid.UUID, 0, len(f.CategoryIDs))
		for _, raw := range f.CategoryIDs {
			if strings.TrimSpace(raw) == "" {
				continue
			}
			id, err := uuid.Parse(raw)
			if err != nil {
				return nil, webutil.Field("category_id", "must be UUIDs")
			}
			ids = append(ids, id)
		}
		if len(ids) > 0 {
			if f.ExactCategory {
				q = q.Where("category_id IN ?", ids)
			} else {
				// Any selected umbrella category includes its children
				// (e.g. 数码 -> 手机 / 平板), one level deep.
				q = q.Where(
					"category_id IN ? OR category_id IN (SELECT id FROM cadence_dictionary_item WHERE workspace_id = ? AND kind = 'equipment_category' AND parent_id IN ?)",
					ids, workspaceID, ids)
			}
		}
	}
	if f.Q != "" {
		like := "%" + f.Q + "%"
		q = q.Where(
			"name ILIKE ? OR model ILIKE ? OR brand_id IN (SELECT id FROM cadence_dictionary_item WHERE workspace_id = ? AND kind = 'brand' AND name ILIKE ?)",
			like, like, workspaceID, like)
	}
	if f.BundleID != "" {
		id, err := uuid.Parse(f.BundleID)
		if err != nil {
			return nil, webutil.Field("bundle_id", "must be a UUID")
		}
		q = q.Where("bundle_id = ?", id)
	}
	// Deterministic base order; cost sorts are applied by the service.
	q = q.Order("purchase_date DESC, created_at DESC")

	var out []Equipment
	if err := q.
		Preload("Category").
		Preload("Brand").
		Preload("PurchaseChannel").
		Preload("Bundle").
		Find(&out).Error; err != nil {
		return nil, webutil.MapDBError(err)
	}
	return out, nil
}

// Get implements Repository.
func (r *GORMRepository) Get(ctx context.Context, workspaceID, id uuid.UUID) (Equipment, error) {
	var e Equipment
	err := r.db.WithContext(ctx).
		Preload("Category").
		Preload("Brand").
		Preload("PurchaseChannel").
		Preload("Bundle").
		Where("id = ? AND workspace_id = ?", id, workspaceID).
		First(&e).Error
	if err != nil {
		return Equipment{}, webutil.MapDBError(err)
	}
	return e, nil
}

// Create implements Repository.
func (r *GORMRepository) Create(ctx context.Context, e Equipment) (Equipment, error) {
	if err := r.db.WithContext(ctx).Create(&e).Error; err != nil {
		return Equipment{}, webutil.MapDBError(err)
	}
	return e, nil
}

// Update implements Repository.
func (r *GORMRepository) Update(ctx context.Context, e Equipment) (Equipment, error) {
	err := r.db.WithContext(ctx).
		Model(&Equipment{}).
		Where("id = ? AND workspace_id = ?", e.ID, e.WorkspaceID).
		Updates(map[string]any{
			"name":                     e.Name,
			"category_id":              e.CategoryID,
			"brand_id":                 e.BrandID,
			"purchase_channel_id":      e.PurchaseChannelID,
			"bundle_id":                e.BundleID,
			"model":                    e.Model,
			"image_url":                e.ImageURL,
			"serial_number":            e.SerialNumber,
			"purchase_date":            e.PurchaseDate,
			"purchase_price":           e.PurchasePrice,
			"currency":                 e.Currency,
			"base_amount":              e.BaseAmount,
			"base_currency":            e.BaseCurrency,
			"exchange_rate":            e.ExchangeRate,
			"expected_lifespan_months": e.ExpectedLifespanMonths,
			"warranty_end":             e.WarrantyEnd,
			"notes":                    e.Notes,
			"status":                   e.Status,
			"retired_at":               e.RetiredAt,
			"resale_amount":            e.ResaleAmount,
		}).Error
	if err != nil {
		return Equipment{}, webutil.MapDBError(err)
	}
	return e, nil
}

// Delete implements Repository.
func (r *GORMRepository) Delete(ctx context.Context, workspaceID, id uuid.UUID) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(
			`DELETE FROM cadence_tag WHERE workspace_id = ? AND target_type = 'equipment' AND target_id = ?`,
			workspaceID, id,
		).Error; err != nil {
			return webutil.MapDBError(err)
		}
		res := tx.Where("id = ? AND workspace_id = ?", id, workspaceID).
			Delete(&Equipment{})
		if res.Error != nil {
			return webutil.MapDBError(res.Error)
		}
		if res.RowsAffected == 0 {
			return webutil.MapDBError(gorm.ErrRecordNotFound)
		}
		return nil
	})
}
