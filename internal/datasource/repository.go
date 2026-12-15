package datasource

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"gorm.io/datatypes"
	"gorm.io/gorm"

	"cadence/internal/platform/webutil"
)

// syncLease bounds how long a source may sit in "running" before another
// process may reclaim it.
const syncLease = 10 * time.Minute

// Repository persists data sources.
type Repository interface {
	List(ctx context.Context, workspaceID uuid.UUID, kind string) ([]Source, error)
	Get(ctx context.Context, workspaceID, id uuid.UUID) (Source, error)
	// GetByID is the cross-workspace accessor used by the sync worker.
	GetByID(ctx context.Context, id uuid.UUID) (Source, error)
	Create(ctx context.Context, s Source) (Source, error)
	Update(ctx context.Context, s Source) (Source, error)
	Delete(ctx context.Context, workspaceID, id uuid.UUID) error
	Enable(ctx context.Context, workspaceID, id uuid.UUID) error
	Disable(ctx context.Context, workspaceID, id uuid.UUID) error

	// ListDueExchange returns enabled exchange sources that are due.
	ListDueExchange(ctx context.Context, scheduledAt, retryBefore time.Time, maxFailures int) ([]Source, error)
	// ListEnabledExchange returns every enabled exchange source (forced sync).
	ListEnabledExchange(ctx context.Context, workspaceID *uuid.UUID) ([]Source, error)
	// ClaimSync flips a source to running; false means another process owns it.
	ClaimSync(ctx context.Context, id uuid.UUID) (bool, error)
	// FinishSync records the outcome. Failure increments sync_failures.
	FinishSync(ctx context.Context, id uuid.UUID, status, errMsg string) error
}

// GORMRepository is the PostgreSQL implementation.
type GORMRepository struct {
	db *gorm.DB
}

// NewRepository wraps a GORM handle.
func NewRepository(db *gorm.DB) *GORMRepository {
	return &GORMRepository{db: db}
}

var _ Repository = (*GORMRepository)(nil)

func (r *GORMRepository) List(ctx context.Context, workspaceID uuid.UUID, kind string) ([]Source, error) {
	var out []Source
	if err := r.db.WithContext(ctx).
		Where("workspace_id = ? AND kind = ?", workspaceID, kind).
		Order("created_at").
		Find(&out).Error; err != nil {
		return nil, webutil.MapDBError(err)
	}
	return out, nil
}

func (r *GORMRepository) Get(ctx context.Context, workspaceID, id uuid.UUID) (Source, error) {
	var s Source
	err := r.db.WithContext(ctx).
		Where("id = ? AND workspace_id = ?", id, workspaceID).
		First(&s).Error
	if err != nil {
		return Source{}, webutil.MapDBError(err)
	}
	return s, nil
}

func (r *GORMRepository) GetByID(ctx context.Context, id uuid.UUID) (Source, error) {
	var s Source
	err := r.db.WithContext(ctx).Where("id = ?", id).First(&s).Error
	if err != nil {
		return Source{}, webutil.MapDBError(err)
	}
	return s, nil
}

func (r *GORMRepository) Create(ctx context.Context, s Source) (Source, error) {
	if s.ID == uuid.Nil {
		s.ID = uuid.New()
	}
	if len(s.Config) == 0 {
		s.Config = datatypes.JSON([]byte("{}"))
	}
	now := time.Now().UTC()
	if s.CreatedAt.IsZero() {
		s.CreatedAt = now
	}
	if s.UpdatedAt.IsZero() {
		s.UpdatedAt = now
	}
	if err := r.db.WithContext(ctx).Create(&s).Error; err != nil {
		return Source{}, webutil.MapDBError(err)
	}
	return s, nil
}

func (r *GORMRepository) Update(ctx context.Context, s Source) (Source, error) {
	if len(s.Config) == 0 {
		s.Config = datatypes.JSON([]byte("{}"))
	}
	err := r.db.WithContext(ctx).
		Model(&Source{}).
		Where("id = ? AND workspace_id = ?", s.ID, s.WorkspaceID).
		Updates(map[string]any{
			"driver":           s.Driver,
			"name":             s.Name,
			"config":           s.Config,
			"encrypted_secret": s.EncryptedSecret,
			"updated_at":       time.Now().UTC(),
		}).Error
	if err != nil {
		return Source{}, webutil.MapDBError(err)
	}
	return r.Get(ctx, s.WorkspaceID, s.ID)
}

func (r *GORMRepository) Delete(ctx context.Context, workspaceID, id uuid.UUID) error {
	res := r.db.WithContext(ctx).
		Where("id = ? AND workspace_id = ?", id, workspaceID).
		Delete(&Source{})
	if res.Error != nil {
		return webutil.MapDBError(res.Error)
	}
	if res.RowsAffected == 0 {
		return webutil.MapDBError(gorm.ErrRecordNotFound)
	}
	return nil
}

// Enable atomically switches the workspace's active source of this kind.
// The partial unique index is the last line of defence: a concurrent
// enable surfaces as a unique violation, which MapDBError turns into 409.
func (r *GORMRepository) Enable(ctx context.Context, workspaceID, id uuid.UUID) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var s Source
		if err := tx.Where("id = ? AND workspace_id = ?", id, workspaceID).First(&s).Error; err != nil {
			return webutil.MapDBError(err)
		}
		now := time.Now().UTC()
		if err := tx.Model(&Source{}).
			Where("workspace_id = ? AND kind = ? AND enabled AND id <> ?", workspaceID, s.Kind, id).
			Updates(map[string]any{"enabled": false, "updated_at": now}).Error; err != nil {
			return webutil.MapDBError(err)
		}
		res := tx.Model(&Source{}).
			Where("id = ? AND workspace_id = ?", id, workspaceID).
			Updates(map[string]any{"enabled": true, "updated_at": now})
		if res.Error != nil {
			return webutil.MapDBError(res.Error)
		}
		if res.RowsAffected == 0 {
			return webutil.MapDBError(gorm.ErrRecordNotFound)
		}
		return nil
	})
}

func (r *GORMRepository) Disable(ctx context.Context, workspaceID, id uuid.UUID) error {
	res := r.db.WithContext(ctx).
		Model(&Source{}).
		Where("id = ? AND workspace_id = ?", id, workspaceID).
		Updates(map[string]any{"enabled": false, "updated_at": time.Now().UTC()})
	if res.Error != nil {
		return webutil.MapDBError(res.Error)
	}
	if res.RowsAffected == 0 {
		return webutil.MapDBError(gorm.ErrRecordNotFound)
	}
	return nil
}

func (r *GORMRepository) ListDueExchange(ctx context.Context, scheduledAt, retryBefore time.Time, maxFailures int) ([]Source, error) {
	now := time.Now().UTC()
	var out []Source
	err := r.db.WithContext(ctx).
		Where("kind = ? AND enabled", string(KindExchangeRate)).
		Where("(last_sync_status IS DISTINCT FROM 'running' OR last_sync_started_at IS NULL OR last_sync_started_at < ?)",
			now.Add(-syncLease)).
		Where("((last_sync_at IS NULL OR last_sync_at < ?) OR (last_sync_status = ? AND sync_failures < ? AND last_sync_at < ?))",
			scheduledAt, "failed", maxFailures, retryBefore).
		Order("last_sync_at NULLS FIRST").
		Limit(50).
		Find(&out).Error
	if err != nil {
		return nil, webutil.MapDBError(err)
	}
	return out, nil
}

// ListEnabledExchange returns every enabled exchange-rate source,
// regardless of when it last synced (used by a forced manual sync). A nil
// workspaceID means "all workspaces" (the scheduled pass).
func (r *GORMRepository) ListEnabledExchange(ctx context.Context, workspaceID *uuid.UUID) ([]Source, error) {
	q := r.db.WithContext(ctx).Where("kind = ? AND enabled", string(KindExchangeRate))
	if workspaceID != nil {
		q = q.Where("workspace_id = ?", *workspaceID)
	}
	var out []Source
	if err := q.Order("last_sync_at NULLS FIRST").Limit(50).Find(&out).Error; err != nil {
		return nil, webutil.MapDBError(err)
	}
	return out, nil
}

func (r *GORMRepository) ClaimSync(ctx context.Context, id uuid.UUID) (bool, error) {
	now := time.Now().UTC()
	res := r.db.WithContext(ctx).
		Model(&Source{}).
		Where("id = ? AND enabled AND kind = ?", id, string(KindExchangeRate)).
		Where("(last_sync_status IS DISTINCT FROM 'running' OR last_sync_started_at IS NULL OR last_sync_started_at < ?)",
			now.Add(-syncLease)).
		Updates(map[string]any{
			"last_sync_status":     "running",
			"last_sync_started_at": now,
			"updated_at":           now,
		})
	if res.Error != nil {
		return false, webutil.MapDBError(res.Error)
	}
	return res.RowsAffected == 1, nil
}

func (r *GORMRepository) FinishSync(ctx context.Context, id uuid.UUID, status, errMsg string) error {
	now := time.Now().UTC()
	updates := map[string]any{
		"last_sync_at":         now,
		"last_sync_status":     status,
		"last_sync_started_at": nil,
		"updated_at":           now,
	}
	if status == "success" {
		updates["last_success_at"] = now
		updates["last_sync_error"] = nil
		updates["sync_failures"] = 0
	} else {
		updates["last_sync_error"] = errMsg
		updates["sync_failures"] = gorm.Expr("sync_failures + 1")
	}
	if err := r.db.WithContext(ctx).
		Model(&Source{}).
		Where("id = ?", id).
		Updates(updates).Error; err != nil {
		return fmt.Errorf("finish sync %s: %w", id, err)
	}
	return nil
}
