package identity

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"cadence/internal/platform/webutil"
	pkgerrors "cadence/pkg/errors"
)

// Repository persists identity data. The interface keeps the service
// unit-testable; the real implementation is GORM-backed.
type Repository interface {
	// CreateUser atomically creates the user, a personal workspace, the
	// owner membership and the default dictionary data (plan §3.1).
	// Returns the persisted user (with ID) and the workspace ID.
	CreateUser(ctx context.Context, user User) (User, uuid.UUID, error)
	GetUserByEmail(ctx context.Context, email string) (User, error)
	GetUserByUserName(ctx context.Context, userName string) (User, error)
	GetUserByID(ctx context.Context, id uuid.UUID) (User, error)
	UpdateUserPassword(ctx context.Context, id uuid.UUID, passwordHash string) error

	CreateSession(ctx context.Context, s Session) (Session, error)
	// SessionByTokenHash returns the session's user for a valid
	// (non-revoked, non-expired) token hash.
	SessionByTokenHash(ctx context.Context, tokenHash string) (User, uuid.UUID, error)
	RevokeSession(ctx context.Context, sessionID, userID uuid.UUID) error
	RevokeAllUserSessions(ctx context.Context, userID uuid.UUID) (int64, error)
}

// GORMRepository is the PostgreSQL implementation.
type GORMRepository struct {
	db *gorm.DB
}

// NewRepository wraps a GORM handle.
func NewRepository(db *gorm.DB) *GORMRepository {
	return &GORMRepository{db: db}
}

var (
	// ErrUsernameTaken reports an existing case-insensitive username.
	ErrUsernameTaken = pkgerrors.ErrConflict.WithDetails(pkgerrors.Field("username", "this username is already registered"))
	// ErrEmailTaken reports an existing case-insensitive email.
	ErrEmailTaken = pkgerrors.ErrConflict.WithDetails(pkgerrors.Field("email", "this email is already registered"))
	// ErrUserTaken covers a unique-constraint race after the pre-checks.
	ErrUserTaken = pkgerrors.ErrConflict.WithDetails(pkgerrors.Field("username", "username or email is already registered"))
)

func (r *GORMRepository) CreateUser(ctx context.Context, user User) (User, uuid.UUID, error) {
	var workspaceID uuid.UUID

	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		user.ID = uuid.New()
		if err := tx.Create(&user).Error; err != nil {
			if webutil.IsUniqueViolation(err) {
				return ErrUserTaken
			}
			return fmt.Errorf("create user: %w", err)
		}

		ws := seedWorkspace{
			ID:           uuid.New(),
			Name:         "Personal",
			Type:         "personal",
			BaseCurrency: "USD",
			Timezone:     "UTC",
		}
		if err := tx.Create(&ws).Error; err != nil {
			return fmt.Errorf("create workspace: %w", err)
		}
		workspaceID = ws.ID

		member := seedWorkspaceMember{
			WorkspaceID: workspaceID,
			UserID:      user.ID,
			Role:        "owner",
		}
		if err := tx.Create(&member).Error; err != nil {
			return fmt.Errorf("add workspace member: %w", err)
		}

		for i, c := range defaultCategories {
			cat := seedCategory{
				ID:          uuid.New(),
				WorkspaceID: workspaceID,
				Name:        c.Name,
				Icon:        c.Icon,
				SortOrder:   i,
				IsSystem:    true,
				Kind:        "subscription_category",
			}
			if err := tx.Create(&cat).Error; err != nil {
				return fmt.Errorf("seed category %q: %w", c.Name, err)
			}
		}
		for i, c := range defaultEquipmentCategories {
			cat := seedCategory{
				ID:          uuid.New(),
				WorkspaceID: workspaceID,
				Name:        c.Name,
				Icon:        c.Icon,
				SortOrder:   i,
				IsSystem:    true,
				Kind:        "equipment_category",
			}
			if err := tx.Create(&cat).Error; err != nil {
				return fmt.Errorf("seed equipment category %q: %w", c.Name, err)
			}
		}
		for i, name := range DefaultPurchaseChannels {
			item := seedCategory{
				ID:          uuid.New(),
				WorkspaceID: workspaceID,
				Kind:        "purchase_channel",
				Name:        name,
				SortOrder:   i,
				IsSystem:    true,
			}
			if err := tx.Create(&item).Error; err != nil {
				return fmt.Errorf("seed purchase channel %q: %w", name, err)
			}
		}

		// Default reminder rules (plan §4.8: 30/7/1/0 days before renewal).
		for _, offset := range DefaultReminderOffsets {
			rule := seedReminderRule{
				ID:          uuid.New(),
				WorkspaceID: workspaceID,
				OffsetDays:  offset,
				Enabled:     true,
			}
			if err := tx.Create(&rule).Error; err != nil {
				return fmt.Errorf("seed reminder rule %dd: %w", offset, err)
			}
		}

		return nil
	})
	if err != nil {
		return User{}, uuid.Nil, err
	}
	return user, workspaceID, nil
}

func (r *GORMRepository) GetUserByEmail(ctx context.Context, email string) (User, error) {
	var u User
	err := r.db.WithContext(ctx).
		Where("lower(email) = lower(?)", email).
		First(&u).Error
	if err != nil {
		return User{}, webutil.MapDBError(err)
	}
	return u, nil
}

func (r *GORMRepository) GetUserByUserName(ctx context.Context, userName string) (User, error) {
	var u User
	err := r.db.WithContext(ctx).
		Where("lower(user_name) = lower(?)", userName).
		First(&u).Error
	if err != nil {
		return User{}, webutil.MapDBError(err)
	}
	return u, nil
}

func (r *GORMRepository) GetUserByID(ctx context.Context, id uuid.UUID) (User, error) {
	var u User
	err := r.db.WithContext(ctx).Where("id = ?", id).First(&u).Error
	if err != nil {
		return User{}, webutil.MapDBError(err)
	}
	return u, nil
}

func (r *GORMRepository) UpdateUserPassword(ctx context.Context, id uuid.UUID, passwordHash string) error {
	err := r.db.WithContext(ctx).
		Model(&User{}).
		Where("id = ?", id).
		Updates(map[string]any{
			"password_hash": passwordHash,
			"updated_at":    time.Now().UTC(),
		}).Error
	if err != nil {
		return fmt.Errorf("update password: %w", err)
	}
	return nil
}

func (r *GORMRepository) CreateSession(ctx context.Context, s Session) (Session, error) {
	if s.ID == uuid.Nil {
		s.ID = uuid.New()
	}
	if err := r.db.WithContext(ctx).Create(&s).Error; err != nil {
		return Session{}, fmt.Errorf("create session: %w", err)
	}
	return s, nil
}

// sessionUserRow is the join projection for a live session.
type sessionUserRow struct {
	SessionID uuid.UUID `gorm:"column:session_id"`
	UserID    uuid.UUID `gorm:"column:user_id"`
	Email     *string   `gorm:"column:email"`
	UserName  string    `gorm:"column:user_name"`
	CreatedAt time.Time `gorm:"column:created_at"`
}

func (r *GORMRepository) SessionByTokenHash(ctx context.Context, tokenHash string) (User, uuid.UUID, error) {
	var row sessionUserRow
	err := r.db.WithContext(ctx).
		Table("cadence_session AS s").
		Select("s.id AS session_id, s.user_id, u.email, u.user_name, u.created_at").
		Joins(`JOIN "cadence_user" AS u ON u.id = s.user_id`).
		Where("s.token_hash = ? AND s.revoked_at IS NULL AND s.expires_at > now()", tokenHash).
		Take(&row).Error
	if err != nil {
		return User{}, uuid.Nil, webutil.MapDBError(err)
	}
	// Password hash is not needed for a live session principal, but the
	// profile fields are: /auth/session returns this user verbatim.
	return User{
		ID:        row.UserID,
		Email:     row.Email,
		UserName:  row.UserName,
		CreatedAt: row.CreatedAt,
	}, row.SessionID, nil
}

func (r *GORMRepository) RevokeSession(ctx context.Context, sessionID, userID uuid.UUID) error {
	err := r.db.WithContext(ctx).
		Model(&Session{}).
		Where("id = ? AND user_id = ?", sessionID, userID).
		Update("revoked_at", time.Now().UTC()).Error
	if err != nil {
		return fmt.Errorf("revoke session: %w", err)
	}
	return nil
}

func (r *GORMRepository) RevokeAllUserSessions(ctx context.Context, userID uuid.UUID) (int64, error) {
	res := r.db.WithContext(ctx).
		Model(&Session{}).
		Where("user_id = ? AND revoked_at IS NULL", userID).
		Update("revoked_at", time.Now().UTC())
	if res.Error != nil {
		return 0, fmt.Errorf("revoke all sessions: %w", res.Error)
	}
	return res.RowsAffected, nil
}

// User-creation seed rows. These are persistence-only shapes used inside
// the atomic user-creation transaction; they are not domain entities.
type seedWorkspace struct {
	ID           uuid.UUID `gorm:"column:id;type:uuid;primaryKey"`
	Name         string    `gorm:"column:name"`
	Type         string    `gorm:"column:type"`
	BaseCurrency string    `gorm:"column:base_currency"`
	Timezone     string    `gorm:"column:timezone"`
}

func (seedWorkspace) TableName() string { return "cadence_workspace" }

type seedWorkspaceMember struct {
	WorkspaceID uuid.UUID `gorm:"column:workspace_id;type:uuid;primaryKey"`
	UserID      uuid.UUID `gorm:"column:user_id;type:uuid;primaryKey"`
	Role        string    `gorm:"column:role"`
}

func (seedWorkspaceMember) TableName() string { return "cadence_workspace_member" }

type seedCategory struct {
	ID          uuid.UUID `gorm:"column:id;type:uuid;primaryKey"`
	WorkspaceID uuid.UUID `gorm:"column:workspace_id;type:uuid"`
	Kind        string    `gorm:"column:kind"`
	Name        string    `gorm:"column:name"`
	Icon        string    `gorm:"column:icon"`
	SortOrder   int       `gorm:"column:sort_order"`
	IsSystem    bool      `gorm:"column:is_system"`
}

func (seedCategory) TableName() string { return "cadence_dictionary_item" }

type seedReminderRule struct {
	ID          uuid.UUID `gorm:"column:id;type:uuid;primaryKey"`
	WorkspaceID uuid.UUID `gorm:"column:workspace_id;type:uuid"`
	OffsetDays  int       `gorm:"column:offset_days"`
	Enabled     bool      `gorm:"column:enabled"`
}

func (seedReminderRule) TableName() string { return "cadence_reminder_rule" }

// compile-time interface check.
var _ Repository = (*GORMRepository)(nil)
