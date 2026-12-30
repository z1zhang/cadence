package subscription

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"cadence/internal/platform/webutil"
)

// Repository persists subscriptions. The interface keeps the service
// unit-testable; the implementation is GORM-backed.
type Repository interface {
	Create(ctx context.Context, s Subscription) (Subscription, error)
	Get(ctx context.Context, workspaceID, id uuid.UUID) (Subscription, error)
	// GetArchived fetches a business-archived subscription
	// (status cancelled/expired).
	GetArchived(ctx context.Context, workspaceID, id uuid.UUID) (Subscription, error)
	List(ctx context.Context, workspaceID uuid.UUID, q ListQuery) ([]Subscription, error)
	Count(ctx context.Context, workspaceID uuid.UUID, q ListQuery) (int64, error)
	Update(ctx context.Context, s Subscription) error
	// UpdateWithPeriod persists editable fields and period boundaries
	// atomically — a partial write is never observable.
	UpdateWithPeriod(ctx context.Context, s Subscription) error
	SetPeriod(ctx context.Context, s Subscription) error
	// SetArchived moves a live subscription into the business archive
	// (status cancelled); the row stays queryable.
	SetArchived(ctx context.Context, workspaceID, id uuid.UUID) (int64, error)
	// Delete permanently removes a subscription, its bills and its tag links.
	Delete(ctx context.Context, workspaceID, id uuid.UUID) (int64, error)
	// Restore clears the archived status and returns the subscription to active.
	Restore(ctx context.Context, workspaceID, id uuid.UUID) (int64, error)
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

// Create inserts a new subscription.
func (r *GORMRepository) Create(ctx context.Context, s Subscription) (Subscription, error) {
	if s.ID == uuid.Nil {
		s.ID = uuid.New()
	}
	now := time.Now().UTC()
	if s.CreatedAt.IsZero() {
		s.CreatedAt = now
	}
	if s.UpdatedAt.IsZero() {
		s.UpdatedAt = now
	}
	if err := r.db.WithContext(ctx).Create(&s).Error; err != nil {
		return Subscription{}, webutil.MapDBError(err)
	}
	s.PaidThroughDate = s.CurrentPeriodEnd
	return s, nil
}

// Get fetches one live subscription within the workspace.
func (r *GORMRepository) Get(ctx context.Context, workspaceID, id uuid.UUID) (Subscription, error) {
	var s Subscription
	err := r.db.WithContext(ctx).
		Where("id = ? AND workspace_id = ?", id, workspaceID).
		First(&s).Error
	if err != nil {
		return Subscription{}, webutil.MapDBError(err)
	}
	subs := []Subscription{s}
	if err := r.attachPaidThrough(ctx, workspaceID, subs); err != nil {
		return Subscription{}, err
	}
	return subs[0], nil
}

// GetArchived fetches one business-archived subscription within the
// workspace (cancelled/expired).
func (r *GORMRepository) GetArchived(ctx context.Context, workspaceID, id uuid.UUID) (Subscription, error) {
	var s Subscription
	err := r.db.WithContext(ctx).
		Where("id = ? AND workspace_id = ? AND status IN ('cancelled', 'expired')", id, workspaceID).
		First(&s).Error
	if err != nil {
		return Subscription{}, webutil.MapDBError(err)
	}
	subs := []Subscription{s}
	if err := r.attachPaidThrough(ctx, workspaceID, subs); err != nil {
		return Subscription{}, err
	}
	return subs[0], nil
}

// List returns one page of subscriptions (live by default, archived
// when q.Archived is set).
// scoped applies every list filter shared by List and Count. Keeping the
// two in sync is the point: a filter missing here made `total` disagree
// with the page (notably category_id) and broke pagination.
func (r *GORMRepository) scoped(ctx context.Context, workspaceID uuid.UUID, q ListQuery) (*gorm.DB, error) {
	tx := r.db.WithContext(ctx).
		Model(&Subscription{}).
		Where("workspace_id = ?", workspaceID)
	if q.Archived {
		tx = tx.Where("status IN ('cancelled', 'expired')")
	} else if !q.IncludeArchived {
		tx = tx.Where("status NOT IN ('cancelled', 'expired')")
	}

	if q.Status != nil && *q.Status != "" {
		tx = tx.Where("status = ?", *q.Status)
	}
	if len(q.CategoryIDs) > 0 {
		ids := make([]uuid.UUID, 0, len(q.CategoryIDs))
		for _, raw := range q.CategoryIDs {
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
			if q.ExactCategory {
				tx = tx.Where("category_id IN ?", ids)
			} else {
				// Any selected umbrella category also matches its children
				// (e.g. 基础设施 → 域名 / ECS / OSS). One level only.
				tx = tx.Where(
					"category_id IN ? OR category_id IN (SELECT id FROM cadence_dictionary_item WHERE workspace_id = ? AND kind = 'subscription_category' AND parent_id IN ?)",
					ids, workspaceID, ids)
			}
		}
	}
	if q.Search != nil && *q.Search != "" {
		// Case-insensitive substring match. escapeLike neutralises % and _
		// so a search for "50%" is a literal search, not a wildcard.
		tx = tx.Where(`name ILIKE ? ESCAPE '\'`, "%"+escapeLike(*q.Search)+"%")
	}
	return tx, nil
}

// escapeLike escapes LIKE metacharacters for use with an ESCAPE '\' clause.
func escapeLike(s string) string {
	r := strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`)
	return r.Replace(s)
}

func (r *GORMRepository) List(ctx context.Context, workspaceID uuid.UUID, q ListQuery) ([]Subscription, error) {
	tx, err := r.scoped(ctx, workspaceID, q)
	if err != nil {
		return nil, err
	}

	var out []Subscription
	if err := orderSubscriptions(tx, q.SortBy).
		Limit(q.PageSizeClamped()).
		Offset(q.Offset()).
		Find(&out).Error; err != nil {
		return nil, webutil.MapDBError(err)
	}
	if err := r.attachPaidThrough(ctx, workspaceID, out); err != nil {
		return nil, err
	}
	return out, nil
}

// attachPaidThrough loads the newest retained cycle-bill end for the page in
// one grouped query, then combines it with each subscription's running period
// end. This avoids one aggregate query per subscription when bills are many.
func (r *GORMRepository) attachPaidThrough(ctx context.Context, workspaceID uuid.UUID, subs []Subscription) error {
	if len(subs) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, 0, len(subs))
	for i := range subs {
		ids = append(ids, subs[i].ID)
	}
	var rows []struct {
		SubscriptionID uuid.UUID  `gorm:"column:subscription_id"`
		MaxEnd         *time.Time `gorm:"column:max_end"`
	}
	if err := r.db.WithContext(ctx).
		Table("cadence_subscription_bill").
		Select("subscription_id, MAX(billing_period_end) AS max_end").
		Where("workspace_id = ? AND subscription_id IN ?", workspaceID, ids).
		Where("record_type = 'charge' AND billing_kind = 'cycle' AND billing_period_end IS NOT NULL").
		Group("subscription_id").
		Scan(&rows).Error; err != nil {
		return webutil.MapDBError(err)
	}
	maxBySub := make(map[uuid.UUID]time.Time, len(rows))
	for i := range rows {
		if rows[i].MaxEnd != nil {
			maxBySub[rows[i].SubscriptionID] = *rows[i].MaxEnd
		}
	}
	for i := range subs {
		if subs[i].Permanent {
			subs[i].PaidThroughDate = nil
			continue
		}
		var end *time.Time
		if subs[i].CurrentPeriodEnd != nil {
			copyEnd := *subs[i].CurrentPeriodEnd
			end = &copyEnd
		}
		if billedEnd, ok := maxBySub[subs[i].ID]; ok && (end == nil || billedEnd.After(*end)) {
			copyEnd := billedEnd
			end = &copyEnd
		}
		subs[i].PaidThroughDate = end
	}
	return nil
}

// orderSubscriptions applies a whitelisted ORDER BY. The sort key is
// validated by the service; anything unrecognised falls back to the
// default (next billing date), never to interpolated user input.
func orderSubscriptions(tx *gorm.DB, sortBy string) *gorm.DB {
	switch sortBy {
	case "name":
		return tx.Order("name ASC")
	case "name_desc":
		return tx.Order("name DESC")
	case "amount":
		return tx.Order("amount ASC")
	case "amount_desc":
		return tx.Order("amount DESC")
	case "created_at":
		return tx.Order("created_at ASC")
	case "created_at_desc":
		return tx.Order("created_at DESC")
	default: // "", "next_renewal_date"
		// Sort by the effective coverage end: the later of the running period
		// and the newest cycle bill. Paused/ended subscriptions and ones
		// already scheduled to stop have no next renewal and sort last.
		return tx.
			Order(nextRenewalOrderSQL + " ASC NULLS LAST").
			Order("name ASC, id ASC")
	}
}

// nextRenewalOrderSQL computes the next renewal date from the running period
// end and the newest retained cycle bill. Only live subscriptions that are
// not scheduled to stop have a next renewal. The coverage index keeps both
// the correlated sort key and the batched page hydration fast with many bills.
const nextRenewalOrderSQL = `CASE
	WHEN permanent OR current_period_end IS NULL THEN NULL
	WHEN status NOT IN ('active', 'trial') OR cancel_at_period_end THEN NULL
	ELSE GREATEST(
		current_period_end,
		COALESCE((
			SELECT MAX(b.billing_period_end)
			FROM cadence_subscription_bill b
			WHERE b.workspace_id = cadence_subscription.workspace_id
			  AND b.subscription_id = cadence_subscription.id
			  AND b.record_type = 'charge'
			  AND b.billing_kind = 'cycle'
			  AND b.billing_period_end IS NOT NULL
		), current_period_end)
	)
END`

// Count returns the total matching rows, using the same filters as List.
func (r *GORMRepository) Count(ctx context.Context, workspaceID uuid.UUID, q ListQuery) (int64, error) {
	tx, err := r.scoped(ctx, workspaceID, q)
	if err != nil {
		return 0, err
	}

	var n int64
	if err := tx.Count(&n).Error; err != nil {
		return 0, webutil.MapDBError(err)
	}
	return n, nil
}

// Update persists editable fields (periods go through SetPeriod).
func (r *GORMRepository) Update(ctx context.Context, s Subscription) error {
	return r.update(ctx, r.db.WithContext(ctx), s)
}

func (r *GORMRepository) update(ctx context.Context, tx *gorm.DB, s Subscription) error {
	err := tx.Model(&Subscription{}).
		Where("id = ? AND workspace_id = ?", s.ID, s.WorkspaceID).
		Updates(subscriptionEditableFields(s)).
		Error
	if err != nil {
		return webutil.MapDBError(err)
	}
	return nil
}

func subscriptionEditableFields(s Subscription) map[string]any {
	return map[string]any{
		"name":             s.Name,
		"logo_url":         s.LogoURL,
		"logo_provider":    s.LogoProvider,
		"logo_slug":        s.LogoSlug,
		"website_url":      s.WebsiteURL,
		"management_url":   s.ManagementURL,
		"description":      s.Description,
		"category_id":      s.CategoryID,
		"amount":           s.Amount,
		"currency":         s.Currency,
		"billing_interval": s.BillingInterval,
		"billing_unit":     s.BillingUnit,
		"start_date":       s.StartDate,
		"trial_end":        s.TrialEnd,
		"auto_renew":       s.AutoRenew,
		"notes":            s.Notes,
		"permanent":        s.Permanent,
		"updated_at":       time.Now().UTC(),
	}
}

// UpdateWithPeriod persists editable fields and period boundaries in one
// statement. A two-step transaction would trip the permanent-subscription
// check constraint when switching between recurring and permanent modes,
// because the flag and the period must change together.
func (r *GORMRepository) UpdateWithPeriod(ctx context.Context, s Subscription) error {
	fields := subscriptionEditableFields(s)
	for key, value := range subscriptionPeriodFields(s) {
		fields[key] = value
	}
	err := r.db.WithContext(ctx).
		Model(&Subscription{}).
		Where("id = ? AND workspace_id = ?", s.ID, s.WorkspaceID).
		Updates(fields).
		Error
	if err != nil {
		return webutil.MapDBError(err)
	}
	return nil
}

// SetPeriod persists period boundaries and status flags.
func (r *GORMRepository) SetPeriod(ctx context.Context, s Subscription) error {
	return r.setPeriod(ctx, r.db.WithContext(ctx), s)
}

func (r *GORMRepository) setPeriod(ctx context.Context, tx *gorm.DB, s Subscription) error {
	err := tx.Model(&Subscription{}).
		Where("id = ? AND workspace_id = ?", s.ID, s.WorkspaceID).
		Updates(subscriptionPeriodFields(s)).
		Error
	if err != nil {
		return webutil.MapDBError(err)
	}
	return nil
}

func subscriptionPeriodFields(s Subscription) map[string]any {
	return map[string]any{
		"anchor_date":          s.AnchorDate,
		"current_period_start": s.CurrentPeriodStart,
		"current_period_end":   s.CurrentPeriodEnd,
		"status":               s.Status,
		"cancel_at_period_end": s.CancelAtPeriodEnd,
		"updated_at":           time.Now().UTC(),
	}
}

// SetArchived moves a live subscription into the business archive by
// cancelling it. The row stays visible in the archive view.
func (r *GORMRepository) SetArchived(ctx context.Context, workspaceID, id uuid.UUID) (int64, error) {
	now := time.Now().UTC()
	res := r.db.WithContext(ctx).
		Model(&Subscription{}).
		Where("id = ? AND workspace_id = ? AND status NOT IN ('cancelled', 'expired')", id, workspaceID).
		Updates(map[string]any{
			"status":     string(StatusCancelled),
			"updated_at": now,
		})
	if res.Error != nil {
		return 0, webutil.MapDBError(res.Error)
	}
	return res.RowsAffected, nil
}

// Delete permanently removes a subscription, its bills and its tag links.
func (r *GORMRepository) Delete(ctx context.Context, workspaceID, id uuid.UUID) (int64, error) {
	var affected int64
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Refunds reference their parent charge with ON DELETE RESTRICT, so
		// remove refunds first. Include refunds whose subscription link is
		// already NULL but whose parent charge still belongs to this
		// subscription.
		if err := tx.Exec(`
			DELETE FROM cadence_subscription_bill
			WHERE workspace_id = ?
			  AND record_type = 'refund'
			  AND (
				subscription_id = ?
				OR parent_payment_id IN (
					SELECT id FROM cadence_subscription_bill
					WHERE workspace_id = ? AND subscription_id = ?
				)
			  )`,
			workspaceID, id, workspaceID, id,
		).Error; err != nil {
			return webutil.MapDBError(err)
		}
		if err := tx.Exec(
			`DELETE FROM cadence_subscription_bill WHERE workspace_id = ? AND subscription_id = ?`,
			workspaceID, id,
		).Error; err != nil {
			return webutil.MapDBError(err)
		}
		if err := tx.Exec(
			`DELETE FROM cadence_tag WHERE workspace_id = ? AND target_type = 'subscription' AND target_id = ?`,
			workspaceID, id,
		).Error; err != nil {
			return webutil.MapDBError(err)
		}
		res := tx.Where("id = ? AND workspace_id = ?", id, workspaceID).
			Delete(&Subscription{})
		if res.Error != nil {
			return webutil.MapDBError(res.Error)
		}
		affected = res.RowsAffected
		return nil
	})
	if err != nil {
		return 0, err
	}
	return affected, nil
}

// Restore un-archives a subscription: cancel the scheduled cancellation and
// make it active again.
func (r *GORMRepository) Restore(ctx context.Context, workspaceID, id uuid.UUID) (int64, error) {
	now := time.Now().UTC()
	res := r.db.WithContext(ctx).
		Model(&Subscription{}).
		Where("id = ? AND workspace_id = ? AND status IN ('cancelled', 'expired')", id, workspaceID).
		Updates(map[string]any{
			"status":               string(StatusActive),
			"cancel_at_period_end": false,
			"updated_at":           now,
		})
	if res.Error != nil {
		return 0, webutil.MapDBError(res.Error)
	}
	return res.RowsAffected, nil
}
