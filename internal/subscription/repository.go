package subscription

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"subtrack/internal/db/generated"
	"subtrack/internal/platform/database"
	"subtrack/internal/platform/webutil"
)

// Repository persists subscriptions. The interface keeps the service
// unit-testable; the implementation is sqlc-backed.
type Repository interface {
	Create(ctx context.Context, s Subscription) (Subscription, error)
	Get(ctx context.Context, workspaceID, id uuid.UUID) (Subscription, error)
	List(ctx context.Context, workspaceID uuid.UUID, q ListQuery) ([]Subscription, error)
	Count(ctx context.Context, workspaceID uuid.UUID, status *string) (int64, error)
	Update(ctx context.Context, s Subscription) error
	// UpdateWithPeriod persists editable fields and period boundaries
	// atomically — a partial write is never observable.
	UpdateWithPeriod(ctx context.Context, s Subscription) error
	SetPeriod(ctx context.Context, s Subscription) error
	Archive(ctx context.Context, workspaceID, id uuid.UUID) (int64, error)
}

// SQLCRepository is the PostgreSQL implementation.
type SQLCRepository struct {
	pool *pgxpool.Pool
}

// NewRepository wraps a pool.
func NewRepository(pool *pgxpool.Pool) *SQLCRepository {
	return &SQLCRepository{pool: pool}
}

func pgUUIDPtr(id *uuid.UUID) pgtype.UUID {
	if id == nil {
		return pgtype.UUID{}
	}
	return database.PgUUID(*id)
}

func ts(t time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: t, Valid: true}
}

func tsPtr(t *time.Time) pgtype.Timestamptz {
	if t == nil {
		return pgtype.Timestamptz{}
	}
	return pgtype.Timestamptz{Time: *t, Valid: true}
}

func fromGenerated(g generated.Subscription) (Subscription, error) {
	id, err := database.UUIDFromPg(g.ID)
	if err != nil {
		return Subscription{}, err
	}
	wsID, err := database.UUIDFromPg(g.WorkspaceID)
	if err != nil {
		return Subscription{}, err
	}
	s := Subscription{
		ID:                 id,
		WorkspaceID:        wsID,
		Name:               g.Name,
		LogoURL:            g.LogoUrl,
		WebsiteURL:         g.WebsiteUrl,
		ManagementURL:      g.ManagementUrl,
		Description:        g.Description,
		Amount:             g.Amount,
		Currency:           g.Currency,
		BillingInterval:    int(g.BillingInterval),
		BillingUnit:        g.BillingUnit,
		StartDate:          g.StartDate.Time,
		AnchorDate:         g.AnchorDate.Time,
		CurrentPeriodStart: g.CurrentPeriodStart.Time,
		AutoRenew:          g.AutoRenew,
		CancelAtPeriodEnd:  g.CancelAtPeriodEnd,
		Status:             g.Status,
		Notes:              g.Notes,
		CreatedAt:          g.CreatedAt.Time,
		UpdatedAt:          g.UpdatedAt.Time,
	}
	if g.CurrentPeriodEnd.Valid {
		s.CurrentPeriodEnd = &g.CurrentPeriodEnd.Time
	}
	if g.NextBillingDate.Valid {
		s.NextBillingDate = &g.NextBillingDate.Time
	}
	if g.TrialEnd.Valid {
		s.TrialEnd = &g.TrialEnd.Time
	}
	if g.CategoryID.Valid {
		cid, err := database.UUIDFromPg(g.CategoryID)
		if err != nil {
			return Subscription{}, err
		}
		s.CategoryID = &cid
	}
	if g.PaymentMethodID.Valid {
		pid, err := database.UUIDFromPg(g.PaymentMethodID)
		if err != nil {
			return Subscription{}, err
		}
		s.PaymentMethodID = &pid
	}
	return s, nil
}

func mapDBError(err error) error {
	return webutil.MapDBError(err)
}

// Create inserts a new subscription.
func (r *SQLCRepository) Create(ctx context.Context, s Subscription) (Subscription, error) {
	row, err := generated.New(r.pool).CreateSubscription(ctx, generated.CreateSubscriptionParams{
		WorkspaceID:        database.PgUUID(s.WorkspaceID),
		Name:               s.Name,
		LogoUrl:            s.LogoURL,
		WebsiteUrl:         s.WebsiteURL,
		ManagementUrl:      s.ManagementURL,
		Description:        s.Description,
		CategoryID:         pgUUIDPtr(s.CategoryID),
		PaymentMethodID:    pgUUIDPtr(s.PaymentMethodID),
		Amount:             s.Amount,
		Currency:           s.Currency,
		BillingInterval:    int32(s.BillingInterval),
		BillingUnit:        s.BillingUnit,
		StartDate:          ts(s.StartDate),
		AnchorDate:         ts(s.AnchorDate),
		CurrentPeriodStart: ts(s.CurrentPeriodStart),
		CurrentPeriodEnd:   tsPtr(s.CurrentPeriodEnd),
		NextBillingDate:    tsPtr(s.NextBillingDate),
		TrialEnd:           tsPtr(s.TrialEnd),
		AutoRenew:          s.AutoRenew,
		CancelAtPeriodEnd:  s.CancelAtPeriodEnd,
		Status:             s.Status,
		Notes:              s.Notes,
	})
	if err != nil {
		return Subscription{}, mapDBError(err)
	}
	return fromGenerated(row)
}

// Get fetches one live subscription within the workspace.
func (r *SQLCRepository) Get(ctx context.Context, workspaceID, id uuid.UUID) (Subscription, error) {
	row, err := generated.New(r.pool).GetSubscription(ctx, generated.GetSubscriptionParams{
		ID:          database.PgUUID(id),
		WorkspaceID: database.PgUUID(workspaceID),
	})
	if err != nil {
		return Subscription{}, mapDBError(err)
	}
	return fromGenerated(row)
}

// List returns one page of subscriptions.
func (r *SQLCRepository) List(ctx context.Context, workspaceID uuid.UUID, q ListQuery) ([]Subscription, error) {
	var categoryID pgtype.UUID
	if q.CategoryID != nil && *q.CategoryID != "" {
		id, err := uuid.Parse(*q.CategoryID)
		if err != nil {
			return nil, webutil.Field("category_id", "must be a UUID")
		}
		categoryID = database.PgUUID(id)
	}

	rows, err := generated.New(r.pool).ListSubscriptions(ctx, generated.ListSubscriptionsParams{
		WorkspaceID: database.PgUUID(workspaceID),
		Status:      q.Status,
		CategoryID:  categoryID,
		SortBy:      q.SortBy,
		Limit:       int32(q.PageSizeClamped()),
		Offset:      int32(q.Offset()),
	})
	if err != nil {
		return nil, mapDBError(err)
	}
	out := make([]Subscription, 0, len(rows))
	for i := range rows {
		s, err := fromGenerated(rows[i])
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}

// Count returns the total matching rows.
func (r *SQLCRepository) Count(ctx context.Context, workspaceID uuid.UUID, status *string) (int64, error) {
	n, err := generated.New(r.pool).CountSubscriptions(ctx, generated.CountSubscriptionsParams{
		WorkspaceID: database.PgUUID(workspaceID),
		Status:      status,
	})
	if err != nil {
		return 0, mapDBError(err)
	}
	return n, nil
}

// Update persists editable fields (periods go through SetPeriod).
func (r *SQLCRepository) Update(ctx context.Context, s Subscription) error {
	return r.update(ctx, generated.New(r.pool), s)
}

func (r *SQLCRepository) update(ctx context.Context, q *generated.Queries, s Subscription) error {
	err := q.UpdateSubscription(ctx, generated.UpdateSubscriptionParams{
		Name:            s.Name,
		LogoUrl:         s.LogoURL,
		WebsiteUrl:      s.WebsiteURL,
		ManagementUrl:   s.ManagementURL,
		Description:     s.Description,
		CategoryID:      pgUUIDPtr(s.CategoryID),
		PaymentMethodID: pgUUIDPtr(s.PaymentMethodID),
		Amount:          s.Amount,
		Currency:        s.Currency,
		BillingInterval: int32(s.BillingInterval),
		BillingUnit:     s.BillingUnit,
		StartDate:       ts(s.StartDate),
		TrialEnd:        tsPtr(s.TrialEnd),
		AutoRenew:       s.AutoRenew,
		Notes:           s.Notes,
		ID:              database.PgUUID(s.ID),
		WorkspaceID:     database.PgUUID(s.WorkspaceID),
	})
	if err != nil {
		return mapDBError(err)
	}
	return nil
}

// UpdateWithPeriod persists editable fields and period boundaries in
// one transaction: Update then SetPeriod, commit or roll back as a
// unit.
func (r *SQLCRepository) UpdateWithPeriod(ctx context.Context, s Subscription) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin subscription update tx: %w", err)
	}
	defer rollback(ctx, tx)
	q := generated.New(tx)

	if err := r.update(ctx, q, s); err != nil {
		return err
	}
	if err := r.setPeriod(ctx, q, s); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit subscription update tx: %w", err)
	}
	return nil
}

// rollback aborts a transaction; after a successful commit it is a
// no-op and errors are not actionable.
func rollback(ctx context.Context, tx pgx.Tx) {
	_ = tx.Rollback(ctx)
}

// SetPeriod persists period boundaries and status flags.
func (r *SQLCRepository) SetPeriod(ctx context.Context, s Subscription) error {
	return r.setPeriod(ctx, generated.New(r.pool), s)
}

func (r *SQLCRepository) setPeriod(ctx context.Context, q *generated.Queries, s Subscription) error {
	err := q.SetSubscriptionPeriod(ctx, generated.SetSubscriptionPeriodParams{
		AnchorDate:        ts(s.AnchorDate),
		PeriodStart:       ts(s.CurrentPeriodStart),
		PeriodEnd:         tsPtr(s.CurrentPeriodEnd),
		NextBillingDate:   tsPtr(s.NextBillingDate),
		Status:            s.Status,
		CancelAtPeriodEnd: s.CancelAtPeriodEnd,
		ID:                database.PgUUID(s.ID),
		WorkspaceID:       database.PgUUID(s.WorkspaceID),
	})
	if err != nil {
		return mapDBError(err)
	}
	return nil
}

// Archive soft-deletes the subscription; returns matched rows.
func (r *SQLCRepository) Archive(ctx context.Context, workspaceID, id uuid.UUID) (int64, error) {
	n, err := generated.New(r.pool).ArchiveSubscription(ctx, generated.ArchiveSubscriptionParams{
		ID:          database.PgUUID(id),
		WorkspaceID: database.PgUUID(workspaceID),
	})
	if err != nil {
		return 0, mapDBError(err)
	}
	return n, nil
}
