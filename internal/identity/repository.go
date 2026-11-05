package identity

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"subtrack/internal/db/generated"
	"subtrack/internal/platform/database"
	"subtrack/internal/platform/webutil"
	pkgerrors "subtrack/pkg/errors"
)

// Repository persists identity data. The interface keeps the service
// unit-testable; the real implementation is sqlc-backed.
type Repository interface {
	// CreateRegistration atomically creates the user, a personal
	// workspace, the owner membership and the default categories and
	// payment methods (plan §3.1). Returns the persisted user (with ID)
	// and the workspace ID.
	CreateRegistration(ctx context.Context, user User) (User, uuid.UUID, error)
	GetUserByEmail(ctx context.Context, email string) (User, error)
	GetUserByID(ctx context.Context, id uuid.UUID) (User, error)
	UpdateUserPassword(ctx context.Context, id uuid.UUID, passwordHash string) error

	CreateSession(ctx context.Context, s Session) (Session, error)
	// SessionByTokenHash returns the session's user for a valid
	// (non-revoked, non-expired) token hash.
	SessionByTokenHash(ctx context.Context, tokenHash string) (User, uuid.UUID, error)
	RevokeSession(ctx context.Context, sessionID, userID uuid.UUID) error
	RevokeAllUserSessions(ctx context.Context, userID uuid.UUID) (int64, error)
}

// SQLCRepository is the PostgreSQL implementation.
type SQLCRepository struct {
	pool *pgxpool.Pool
}

// NewRepository wraps a pool.
func NewRepository(pool *pgxpool.Pool) *SQLCRepository {
	return &SQLCRepository{pool: pool}
}

// ErrEmailTaken maps the unique index violation to a domain error.
var ErrEmailTaken = pkgerrors.ErrConflict.WithDetails(pkgerrors.Field("email", "this email is already registered"))

// isUniqueViolation reports whether err is a Postgres unique violation.
func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

func (r *SQLCRepository) CreateRegistration(ctx context.Context, user User) (User, uuid.UUID, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return User{}, uuid.Nil, fmt.Errorf("begin registration tx: %w", err)
	}
	defer rollback(ctx, tx)

	q := generated.New(tx)

	userRow, err := q.CreateUser(ctx, generated.CreateUserParams{
		Email:        user.Email,
		PasswordHash: user.PasswordHash,
		DisplayName:  user.DisplayName,
	})
	if err != nil {
		if isUniqueViolation(err) {
			return User{}, uuid.Nil, ErrEmailTaken
		}
		return User{}, uuid.Nil, fmt.Errorf("create user: %w", err)
	}
	userID, err := database.UUIDFromPg(userRow.ID)
	if err != nil {
		return User{}, uuid.Nil, err
	}
	user.ID = userID
	user.CreatedAt = userRow.CreatedAt.Time
	user.UpdatedAt = userRow.UpdatedAt.Time

	wsRow, err := q.CreateWorkspace(ctx, generated.CreateWorkspaceParams{
		Name:         "Personal",
		Type:         "personal",
		BaseCurrency: "USD",
		Timezone:     "UTC",
	})
	if err != nil {
		return User{}, uuid.Nil, fmt.Errorf("create workspace: %w", err)
	}
	workspaceID, err := database.UUIDFromPg(wsRow.ID)
	if err != nil {
		return User{}, uuid.Nil, err
	}

	if err := q.AddWorkspaceMember(ctx, generated.AddWorkspaceMemberParams{
		WorkspaceID: database.PgUUID(workspaceID),
		UserID:      database.PgUUID(userID),
		Role:        "owner",
	}); err != nil {
		return User{}, uuid.Nil, fmt.Errorf("add workspace member: %w", err)
	}

	for i, c := range defaultCategories {
		if _, err := q.CreateCategory(ctx, generated.CreateCategoryParams{
			WorkspaceID: database.PgUUID(workspaceID),
			Name:        c.Name,
			Icon:        c.Icon,
			SortOrder:   int32(i),
			IsSystem:    true,
		}); err != nil {
			return User{}, uuid.Nil, fmt.Errorf("seed category %q: %w", c.Name, err)
		}
	}

	for i, m := range defaultPaymentMethods {
		if _, err := q.CreatePaymentMethod(ctx, generated.CreatePaymentMethodParams{
			WorkspaceID: database.PgUUID(workspaceID),
			Name:        m.Name,
			Description: m.Description,
			SortOrder:   int32(i),
			IsSystem:    true,
		}); err != nil {
			return User{}, uuid.Nil, fmt.Errorf("seed payment method %q: %w", m.Name, err)
		}
	}

	// Default reminder rules (plan §4.8: 30/7/1/0 days before renewal).
	for _, offset := range DefaultReminderOffsets {
		if _, err := q.CreateReminderRule(ctx, generated.CreateReminderRuleParams{
			WorkspaceID: database.PgUUID(workspaceID),
			OffsetDays:  int32(offset),
		}); err != nil {
			return User{}, uuid.Nil, fmt.Errorf("seed reminder rule %dd: %w", offset, err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return User{}, uuid.Nil, fmt.Errorf("commit registration tx: %w", err)
	}
	return user, workspaceID, nil
}

func rollback(ctx context.Context, tx pgx.Tx) {
	// Rollback after a successful commit is a no-op; errors here are
	// not actionable.
	_ = tx.Rollback(ctx)
}

func (r *SQLCRepository) GetUserByEmail(ctx context.Context, email string) (User, error) {
	row, err := generated.New(r.pool).GetUserByEmail(ctx, email)
	if err != nil {
		return User{}, webutil.MapDBError(err)
	}
	return userFromRow(row.ID, row.Email, row.PasswordHash, row.DisplayName, row.CreatedAt, row.UpdatedAt)
}

func (r *SQLCRepository) GetUserByID(ctx context.Context, id uuid.UUID) (User, error) {
	row, err := generated.New(r.pool).GetUserByID(ctx, database.PgUUID(id))
	if err != nil {
		return User{}, webutil.MapDBError(err)
	}
	return userFromRow(row.ID, row.Email, row.PasswordHash, row.DisplayName, row.CreatedAt, row.UpdatedAt)
}

func userFromRow(id pgtype.UUID, email, hash, name string, createdAt, updatedAt pgtype.Timestamptz) (User, error) {
	uid, err := database.UUIDFromPg(id)
	if err != nil {
		return User{}, err
	}
	return User{
		ID:           uid,
		Email:        email,
		PasswordHash: hash,
		DisplayName:  name,
		CreatedAt:    createdAt.Time,
		UpdatedAt:    updatedAt.Time,
	}, nil
}

func (r *SQLCRepository) UpdateUserPassword(ctx context.Context, id uuid.UUID, passwordHash string) error {
	if err := generated.New(r.pool).UpdateUserPassword(ctx, generated.UpdateUserPasswordParams{
		ID:           database.PgUUID(id),
		PasswordHash: passwordHash,
	}); err != nil {
		return fmt.Errorf("update password: %w", err)
	}
	return nil
}

func (r *SQLCRepository) CreateSession(ctx context.Context, s Session) (Session, error) {
	row, err := generated.New(r.pool).CreateSession(ctx, generated.CreateSessionParams{
		UserID:    database.PgUUID(s.UserID),
		TokenHash: s.TokenHash,
		ExpiresAt: pgtype.Timestamptz{Time: s.ExpiresAt, Valid: true},
	})
	if err != nil {
		return Session{}, fmt.Errorf("create session: %w", err)
	}
	id, err := database.UUIDFromPg(row.ID)
	if err != nil {
		return Session{}, err
	}
	s.ID = id
	return s, nil
}

func (r *SQLCRepository) SessionByTokenHash(ctx context.Context, tokenHash string) (User, uuid.UUID, error) {
	row, err := generated.New(r.pool).GetValidSessionByTokenHash(ctx, tokenHash)
	if err != nil {
		return User{}, uuid.Nil, webutil.MapDBError(err)
	}
	userID, err := database.UUIDFromPg(row.UserID)
	if err != nil {
		return User{}, uuid.Nil, err
	}
	sessionID, err := database.UUIDFromPg(row.ID)
	if err != nil {
		return User{}, uuid.Nil, err
	}
	// GetUserByEmail returns full rows incl. hash; here we build the
	// user from the join — password hash is not needed for a live
	// session principal.
	return User{
		ID:          userID,
		Email:       row.Email,
		DisplayName: row.DisplayName,
	}, sessionID, nil
}

func (r *SQLCRepository) RevokeSession(ctx context.Context, sessionID, userID uuid.UUID) error {
	if err := generated.New(r.pool).RevokeSession(ctx, generated.RevokeSessionParams{
		ID:     database.PgUUID(sessionID),
		UserID: database.PgUUID(userID),
	}); err != nil {
		return fmt.Errorf("revoke session: %w", err)
	}
	return nil
}

func (r *SQLCRepository) RevokeAllUserSessions(ctx context.Context, userID uuid.UUID) (int64, error) {
	n, err := generated.New(r.pool).RevokeAllUserSessions(ctx, database.PgUUID(userID))
	if err != nil {
		return 0, fmt.Errorf("revoke all sessions: %w", err)
	}
	return n, nil
}

// compile-time interface check.
var _ Repository = (*SQLCRepository)(nil)
