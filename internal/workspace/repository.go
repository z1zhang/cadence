package workspace

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"subtrack/internal/db/generated"
	"subtrack/internal/platform/database"
	pkgerrors "subtrack/pkg/errors"
)

// Repository resolves workspaces and membership.
type Repository interface {
	PersonalForUser(ctx context.Context, userID uuid.UUID) (Workspace, error)
	GetByID(ctx context.Context, id uuid.UUID) (Workspace, error)
	RoleFor(ctx context.Context, workspaceID, userID uuid.UUID) (string, error)
	Update(ctx context.Context, w Workspace) error
}

// SQLCRepository is the PostgreSQL implementation.
type SQLCRepository struct {
	pool *pgxpool.Pool
}

// NewRepository wraps a pool.
func NewRepository(pool *pgxpool.Pool) *SQLCRepository {
	return &SQLCRepository{pool: pool}
}

func mapNoRows(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return pkgerrors.ErrNotFound
	}
	return err
}

func fromGenerated(g generated.Workspace) (Workspace, error) {
	id, err := database.UUIDFromPg(g.ID)
	if err != nil {
		return Workspace{}, err
	}
	return Workspace{
		ID:               id,
		Name:             g.Name,
		Type:             g.Type,
		BaseCurrency:     g.BaseCurrency,
		Timezone:         g.Timezone,
		DisplayConverted: g.DisplayConverted,
		CreatedAt:        g.CreatedAt.Time,
		UpdatedAt:        g.UpdatedAt.Time,
	}, nil
}

func (r *SQLCRepository) PersonalForUser(ctx context.Context, userID uuid.UUID) (Workspace, error) {
	row, err := generated.New(r.pool).GetPersonalWorkspaceForUser(ctx, database.PgUUID(userID))
	if err != nil {
		return Workspace{}, mapNoRows(err)
	}
	return fromGenerated(row)
}

func (r *SQLCRepository) GetByID(ctx context.Context, id uuid.UUID) (Workspace, error) {
	row, err := generated.New(r.pool).GetWorkspaceByID(ctx, database.PgUUID(id))
	if err != nil {
		return Workspace{}, mapNoRows(err)
	}
	return fromGenerated(row)
}

func (r *SQLCRepository) RoleFor(ctx context.Context, workspaceID, userID uuid.UUID) (string, error) {
	role, err := generated.New(r.pool).GetUserRole(ctx, generated.GetUserRoleParams{
		WorkspaceID: database.PgUUID(workspaceID),
		UserID:      database.PgUUID(userID),
	})
	if err != nil {
		return "", mapNoRows(err)
	}
	return role, nil
}

func (r *SQLCRepository) Update(ctx context.Context, w Workspace) error {
	err := generated.New(r.pool).UpdateWorkspace(ctx, generated.UpdateWorkspaceParams{
		ID:               database.PgUUID(w.ID),
		Name:             w.Name,
		BaseCurrency:     w.BaseCurrency,
		Timezone:         w.Timezone,
		DisplayConverted: w.DisplayConverted,
	})
	if err != nil {
		return fmt.Errorf("update workspace: %w", err)
	}
	return nil
}

var _ Repository = (*SQLCRepository)(nil)
