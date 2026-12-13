package workspace

import (
	"context"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"cadence/internal/platform/webutil"
)

// Repository resolves workspaces and membership.
type Repository interface {
	PersonalForUser(ctx context.Context, userID uuid.UUID) (Workspace, error)
	GetByID(ctx context.Context, id uuid.UUID) (Workspace, error)
	RoleFor(ctx context.Context, workspaceID, userID uuid.UUID) (string, error)
	Update(ctx context.Context, w Workspace) error
}

// GORMRepository is the PostgreSQL implementation.
type GORMRepository struct {
	db *gorm.DB
}

// NewRepository wraps a GORM handle.
func NewRepository(db *gorm.DB) *GORMRepository {
	return &GORMRepository{db: db}
}

func (r *GORMRepository) PersonalForUser(ctx context.Context, userID uuid.UUID) (Workspace, error) {
	var w Workspace
	err := r.db.WithContext(ctx).
		Table("cadence_workspace AS w").
		Select("w.*").
		Joins("JOIN cadence_workspace_member AS m ON m.workspace_id = w.id").
		Where("m.user_id = ? AND w.type = 'personal'", userID).
		Order("m.created_at").
		First(&w).Error
	if err != nil {
		return Workspace{}, webutil.MapDBError(err)
	}
	return w, nil
}

func (r *GORMRepository) GetByID(ctx context.Context, id uuid.UUID) (Workspace, error) {
	var w Workspace
	err := r.db.WithContext(ctx).Where("id = ?", id).First(&w).Error
	if err != nil {
		return Workspace{}, webutil.MapDBError(err)
	}
	return w, nil
}

func (r *GORMRepository) RoleFor(ctx context.Context, workspaceID, userID uuid.UUID) (string, error) {
	var row struct {
		Role string `gorm:"column:role"`
	}
	err := r.db.WithContext(ctx).
		Table("cadence_workspace_member").
		Select("role").
		Where("workspace_id = ? AND user_id = ?", workspaceID, userID).
		Take(&row).Error
	if err != nil {
		return "", webutil.MapDBError(err)
	}
	return row.Role, nil
}

func (r *GORMRepository) Update(ctx context.Context, w Workspace) error {
	err := r.db.WithContext(ctx).
		Model(&Workspace{}).
		Where("id = ?", w.ID).
		Updates(map[string]any{
			"name":              w.Name,
			"base_currency":     w.BaseCurrency,
			"timezone":          w.Timezone,
			"display_converted": w.DisplayConverted,
			"updated_at":        time.Now().UTC(),
		}).Error
	if err != nil {
		return webutil.MapDBError(err)
	}
	return nil
}

var _ Repository = (*GORMRepository)(nil)
