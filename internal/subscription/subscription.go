// Package subscription implements the subscription domain (plan §4.2,
// §4.3): CRUD, status transitions and billing-period computation. All
// period math goes through pkg/recurrence — nothing here adds months.
package subscription

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"

	"subtrack/internal/db/generated"
	"subtrack/internal/platform/database"
	pkgerrors "subtrack/pkg/errors"
	"subtrack/pkg/money"
	"subtrack/pkg/recurrence"
)

// Status is the subscription lifecycle state (plan §4.2).
type Status string

const (
	StatusTrial     Status = "trial"
	StatusActive    Status = "active"
	StatusPaused    Status = "paused"
	StatusCancelled Status = "cancelled"
	StatusExpired   Status = "expired"
)

func validStatus(s string) bool {
	switch Status(s) {
	case StatusTrial, StatusActive, StatusPaused, StatusCancelled, StatusExpired:
		return true
	}
	return false
}

// Subscription is the domain entity.
type Subscription struct {
	ID                 uuid.UUID
	WorkspaceID        uuid.UUID
	Name               string
	LogoURL            *string
	WebsiteURL         *string
	ManagementURL      *string
	Description        string
	CategoryID         *uuid.UUID
	PaymentMethodID    *uuid.UUID
	Amount             decimal.Decimal
	Currency           string
	BillingInterval    int
	BillingUnit        string
	StartDate          time.Time
	AnchorDate         time.Time
	CurrentPeriodStart time.Time
	CurrentPeriodEnd   *time.Time
	NextBillingDate    *time.Time
	TrialEnd           *time.Time
	AutoRenew          bool
	CancelAtPeriodEnd  bool
	Status             string
	Notes              string
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

func (s Subscription) cycle() recurrence.Cycle {
	return recurrence.Cycle{Interval: s.BillingInterval, Unit: recurrence.Unit(s.BillingUnit)}
}

// Input is the create/patch payload. PATCH semantics: nil fields are
// unchanged. Create requires the non-nil set marked required.
type Input struct {
	Name            *string `json:"name"`
	LogoURL         *string `json:"logo_url"`
	WebsiteURL      *string `json:"website_url"`
	ManagementURL   *string `json:"management_url"`
	Description     *string `json:"description"`
	CategoryID      *string `json:"category_id"`
	PaymentMethodID *string `json:"payment_method_id"`
	Amount          *string `json:"amount"`
	Currency        *string `json:"currency"`
	BillingInterval *int    `json:"billing_interval"`
	BillingUnit     *string `json:"billing_unit"`
	StartDate       *string `json:"start_date"`
	TrialEnd        *string `json:"trial_end"`
	AutoRenew       *bool   `json:"auto_renew"`
	Notes           *string `json:"notes"`
	// NextBillingDate is the manual adjustment path (plan §4.3 v1.1):
	// setting it resets the cycle anchor to the chosen day.
	NextBillingDate *string `json:"next_billing_date"`
}

// ListQuery filters and orders the list endpoint.
type ListQuery struct {
	Status     *string
	CategoryID *string
	SortBy     string // name|name_desc|amount|amount_desc|created_at|created_at_desc|next_billing_date
	Page       int    // 1-based
	PageSize   int
}

func (q ListQuery) offset() int32 {
	if q.Page < 1 {
		q.Page = 1
	}
	return int32((q.Page - 1) * q.pageSize())
}

func (q ListQuery) pageSize() int {
	if q.PageSize < 1 {
		return 50
	}
	if q.PageSize > 100 {
		return 100
	}
	return q.PageSize
}

func validSortBy(s string) bool {
	switch s {
	case "", "name", "name_desc", "amount", "amount_desc",
		"created_at", "created_at_desc", "next_billing_date":
		return true
	}
	return false
}

// Service implements the business rules.
type Service struct {
	pool *pgxpool.Pool
}

// NewService builds the service.
func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

// ---------- helpers ----------

func parseDate(raw string) (time.Time, error) {
	raw = strings.TrimSpace(raw)
	if t, err := time.Parse("2006-01-02", raw); err == nil {
		return t, nil
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return t, nil
	}
	return time.Time{}, fmt.Errorf("unparseable date %q", raw)
}

func parseOptionalUUID(raw string) (*uuid.UUID, error) {
	if raw == "" {
		return nil, nil
	}
	id, err := uuid.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid uuid %q", raw)
	}
	return &id, nil
}

func validateURL(raw string) error {
	if raw == "" {
		return nil
	}
	if !strings.HasPrefix(raw, "http://") && !strings.HasPrefix(raw, "https://") {
		return fmt.Errorf("url must start with http:// or https://")
	}
	if len(raw) > 2048 {
		return fmt.Errorf("url too long")
	}
	return nil
}

func datePtr(t time.Time) *time.Time { return &t }

func field(name, msg string) error {
	return pkgerrors.ErrValidation.WithDetails(pkgerrors.Field(name, msg))
}

// mapDBError converts repository errors to the unified model.
func mapDBError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return pkgerrors.ErrNotFound
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		// 23503 foreign key violation: e.g. category from another
		// workspace — the composite FK makes this impossible to store.
		if pgErr.Code == "23503" {
			return field("category_id", "references an unknown category in this workspace")
		}
	}
	return err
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
		s.CurrentPeriodEnd = datePtr(g.CurrentPeriodEnd.Time)
	}
	if g.NextBillingDate.Valid {
		s.NextBillingDate = datePtr(g.NextBillingDate.Time)
	}
	if g.TrialEnd.Valid {
		s.TrialEnd = datePtr(g.TrialEnd.Time)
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

// ---------- period computation (all via pkg/recurrence) ----------

// computePeriods derives period boundaries from the anchor and cycle.
// next billing is only set for live, renewing subscriptions.
func computePeriods(anchor time.Time, cycle recurrence.Cycle, periodStart time.Time, live bool) (periodEnd, nextBilling *time.Time) {
	end := recurrence.PeriodEnd(anchor, cycle, periodStart)
	periodEnd = datePtr(end)
	if live {
		nextBilling = datePtr(end)
	}
	return periodEnd, nextBilling
}

// ---------- commands ----------

// Create validates and stores a new subscription, deriving its first
// billing period from the start date.
func (s *Service) Create(ctx context.Context, workspaceID uuid.UUID, in Input) (Subscription, error) {
	if in.Name == nil || strings.TrimSpace(*in.Name) == "" {
		return Subscription{}, field("name", "is required")
	}
	if len(*in.Name) > 200 {
		return Subscription{}, field("name", "must be at most 200 characters")
	}
	if in.Amount == nil || in.Currency == nil {
		return Subscription{}, field("amount", "amount and currency are required")
	}
	m, err := money.FromString(*in.Amount, *in.Currency)
	if err != nil {
		return Subscription{}, field("amount", "must be a decimal amount with an ISO 4217 currency")
	}
	if in.BillingInterval == nil || in.BillingUnit == nil {
		return Subscription{}, field("billing_interval", "billing_interval and billing_unit are required")
	}
	cycle := recurrence.Cycle{Interval: *in.BillingInterval, Unit: recurrence.Unit(*in.BillingUnit)}
	if err := cycle.Validate(); err != nil {
		return Subscription{}, field("billing_interval", err.Error())
	}
	if in.StartDate == nil {
		return Subscription{}, field("start_date", "is required")
	}
	start, err := parseDate(*in.StartDate)
	if err != nil {
		return Subscription{}, field("start_date", "must be an ISO 8601 date")
	}

	var trialEnd *time.Time
	if in.TrialEnd != nil && strings.TrimSpace(*in.TrialEnd) != "" {
		t, err := parseDate(*in.TrialEnd)
		if err != nil {
			return Subscription{}, field("trial_end", "must be an ISO 8601 date")
		}
		trialEnd = datePtr(t)
	}

	categoryID, err := parseOptionalUUID(derefString(in.CategoryID))
	if err != nil {
		return Subscription{}, field("category_id", "must be a UUID")
	}
	paymentMethodID, err := parseOptionalUUID(derefString(in.PaymentMethodID))
	if err != nil {
		return Subscription{}, field("payment_method_id", "must be a UUID")
	}

	for name, u := range map[string]*string{
		"logo_url":       in.LogoURL,
		"website_url":    in.WebsiteURL,
		"management_url": in.ManagementURL,
	} {
		if u != nil {
			if err := validateURL(*u); err != nil {
				return Subscription{}, field(name, err.Error())
			}
		}
	}

	autoRenew := true
	if in.AutoRenew != nil {
		autoRenew = *in.AutoRenew
	}

	status := string(StatusActive)
	if trialEnd != nil {
		status = string(StatusTrial)
	}

	// First period: anchored at the start date.
	periodEnd, nextBilling := computePeriods(start, cycle, start, autoRenew)

	row, err := generated.New(s.pool).CreateSubscription(ctx, generated.CreateSubscriptionParams{
		WorkspaceID:        database.PgUUID(workspaceID),
		Name:               strings.TrimSpace(*in.Name),
		LogoUrl:            in.LogoURL,
		WebsiteUrl:         in.WebsiteURL,
		ManagementUrl:      in.ManagementURL,
		Description:        derefString(in.Description),
		CategoryID:         pgUUIDPtr(categoryID),
		PaymentMethodID:    pgUUIDPtr(paymentMethodID),
		Amount:             m.Amount,
		Currency:           m.Currency,
		BillingInterval:    int32(cycle.Interval),
		BillingUnit:        string(cycle.Unit),
		StartDate:          ts(start),
		AnchorDate:         ts(start),
		CurrentPeriodStart: ts(start),
		CurrentPeriodEnd:   tsPtr(periodEnd),
		NextBillingDate:    tsPtr(nextBilling),
		TrialEnd:           tsPtr(trialEnd),
		AutoRenew:          autoRenew,
		CancelAtPeriodEnd:  false,
		Status:             status,
		Notes:              derefString(in.Notes),
	})
	if err != nil {
		return Subscription{}, mapDBError(err)
	}
	return fromGenerated(row)
}

// Get fetches one subscription within the workspace.
func (s *Service) Get(ctx context.Context, workspaceID, id uuid.UUID) (Subscription, error) {
	row, err := generated.New(s.pool).GetSubscription(ctx, generated.GetSubscriptionParams{
		ID:          database.PgUUID(id),
		WorkspaceID: database.PgUUID(workspaceID),
	})
	if err != nil {
		return Subscription{}, mapDBError(err)
	}
	return fromGenerated(row)
}

// List returns a page of subscriptions plus the total count.
func (s *Service) List(ctx context.Context, workspaceID uuid.UUID, q ListQuery) ([]Subscription, int64, error) {
	if !validSortBy(q.SortBy) {
		return nil, 0, field("sort_by", "invalid sort field")
	}
	if q.Status != nil && *q.Status != "" && !validStatus(*q.Status) {
		return nil, 0, field("status", "invalid status filter")
	}
	var statusFilter *string
	if q.Status != nil && *q.Status != "" {
		statusFilter = q.Status
	}

	var categoryID pgtype.UUID
	if q.CategoryID != nil && *q.CategoryID != "" {
		id, err := uuid.Parse(*q.CategoryID)
		if err != nil {
			return nil, 0, field("category_id", "must be a UUID")
		}
		categoryID = database.PgUUID(id)
	}

	params := generated.ListSubscriptionsParams{
		WorkspaceID: database.PgUUID(workspaceID),
		Status:      statusFilter,
		CategoryID:  categoryID,
		SortBy:      q.SortBy,
		Limit:       int32(q.pageSize()),
		Offset:      q.offset(),
	}
	rows, err := generated.New(s.pool).ListSubscriptions(ctx, params)
	if err != nil {
		return nil, 0, mapDBError(err)
	}
	out := make([]Subscription, 0, len(rows))
	for i := range rows {
		sub, err := fromGenerated(rows[i])
		if err != nil {
			return nil, 0, err
		}
		out = append(out, sub)
	}
	total, err := generated.New(s.pool).CountSubscriptions(ctx, generated.CountSubscriptionsParams{
		WorkspaceID: database.PgUUID(workspaceID),
		Status:      statusFilter,
	})
	if err != nil {
		return nil, 0, mapDBError(err)
	}
	return out, total, nil
}

// Update applies a partial patch. Cycle or start-date changes recompute
// period boundaries; a manual next_billing_date resets the anchor
// (plan §4.3 v1.1).
func (s *Service) Update(ctx context.Context, workspaceID, id uuid.UUID, in Input) (Subscription, error) {
	existing, err := s.Get(ctx, workspaceID, id)
	if err != nil {
		return Subscription{}, err
	}
	merged := existing // copy

	if in.Name != nil {
		if strings.TrimSpace(*in.Name) == "" || len(*in.Name) > 200 {
			return Subscription{}, field("name", "must be 1-200 characters")
		}
		merged.Name = strings.TrimSpace(*in.Name)
	}
	if in.LogoURL != nil {
		if err := validateURL(*in.LogoURL); err != nil {
			return Subscription{}, field("logo_url", err.Error())
		}
		merged.LogoURL = in.LogoURL
	}
	if in.WebsiteURL != nil {
		if err := validateURL(*in.WebsiteURL); err != nil {
			return Subscription{}, field("website_url", err.Error())
		}
		merged.WebsiteURL = in.WebsiteURL
	}
	if in.ManagementURL != nil {
		if err := validateURL(*in.ManagementURL); err != nil {
			return Subscription{}, field("management_url", err.Error())
		}
		merged.ManagementURL = in.ManagementURL
	}
	if in.Description != nil {
		merged.Description = *in.Description
	}
	if in.Notes != nil {
		merged.Notes = *in.Notes
	}
	if in.CategoryID != nil {
		cid, err := parseOptionalUUID(*in.CategoryID)
		if err != nil {
			return Subscription{}, field("category_id", "must be a UUID or empty")
		}
		merged.CategoryID = cid
	}
	if in.PaymentMethodID != nil {
		pid, err := parseOptionalUUID(*in.PaymentMethodID)
		if err != nil {
			return Subscription{}, field("payment_method_id", "must be a UUID or empty")
		}
		merged.PaymentMethodID = pid
	}
	if in.Amount != nil || in.Currency != nil {
		amountStr, currency := merged.Amount.String(), merged.Currency
		if in.Amount != nil {
			amountStr = *in.Amount
		}
		if in.Currency != nil {
			currency = *in.Currency
		}
		m, err := money.FromString(amountStr, currency)
		if err != nil {
			return Subscription{}, field("amount", "must be a decimal amount with an ISO 4217 currency")
		}
		merged.Amount, merged.Currency = m.Amount, m.Currency
	}
	if in.AutoRenew != nil {
		merged.AutoRenew = *in.AutoRenew
	}
	if in.TrialEnd != nil {
		if strings.TrimSpace(*in.TrialEnd) == "" {
			merged.TrialEnd = nil
		} else {
			t, err := parseDate(*in.TrialEnd)
			if err != nil {
				return Subscription{}, field("trial_end", "must be an ISO 8601 date")
			}
			merged.TrialEnd = datePtr(t)
		}
	}
	if in.StartDate != nil {
		t, err := parseDate(*in.StartDate)
		if err != nil {
			return Subscription{}, field("start_date", "must be an ISO 8601 date")
		}
		merged.StartDate = t
	}

	// Cycle: merged from existing unless patched.
	cycle := merged.cycle()
	if in.BillingInterval != nil || in.BillingUnit != nil {
		interval, unit := merged.BillingInterval, merged.BillingUnit
		if in.BillingInterval != nil {
			interval = *in.BillingInterval
		}
		if in.BillingUnit != nil {
			unit = *in.BillingUnit
		}
		cycle = recurrence.Cycle{Interval: interval, Unit: recurrence.Unit(unit)}
		if err := cycle.Validate(); err != nil {
			return Subscription{}, field("billing_interval", err.Error())
		}
		merged.BillingInterval, merged.BillingUnit = cycle.Interval, string(cycle.Unit)
	}

	recomputePeriods := in.StartDate != nil || in.BillingInterval != nil || in.BillingUnit != nil
	if in.NextBillingDate != nil {
		// Manual adjustment: the chosen day becomes the new period start
		// AND the new anchor (v1.1 decision).
		t, err := parseDate(*in.NextBillingDate)
		if err != nil {
			return Subscription{}, field("next_billing_date", "must be an ISO 8601 date")
		}
		merged.AnchorDate = t
		merged.CurrentPeriodStart = t
		recomputePeriods = true
	}

	if recomputePeriods {
		live := merged.AutoRenew && !merged.CancelAtPeriodEnd &&
			(merged.Status == string(StatusActive) || merged.Status == string(StatusTrial))
		merged.CurrentPeriodEnd, merged.NextBillingDate = computePeriods(
			merged.AnchorDate, cycle, merged.CurrentPeriodStart, live)
	}

	// Status follows the trial flag: a trial without an end date is not
	// a trial anymore.
	if merged.Status == string(StatusTrial) && merged.TrialEnd == nil {
		merged.Status = string(StatusActive)
	}

	if err := generated.New(s.pool).UpdateSubscription(ctx, generated.UpdateSubscriptionParams{
		Name:            merged.Name,
		LogoUrl:         merged.LogoURL,
		WebsiteUrl:      merged.WebsiteURL,
		ManagementUrl:   merged.ManagementURL,
		Description:     merged.Description,
		CategoryID:      pgUUIDPtr(merged.CategoryID),
		PaymentMethodID: pgUUIDPtr(merged.PaymentMethodID),
		Amount:          merged.Amount,
		Currency:        merged.Currency,
		BillingInterval: int32(merged.BillingInterval),
		BillingUnit:     merged.BillingUnit,
		StartDate:       ts(merged.StartDate),
		TrialEnd:        tsPtr(merged.TrialEnd),
		AutoRenew:       merged.AutoRenew,
		Notes:           merged.Notes,
		ID:              database.PgUUID(id),
		WorkspaceID:     database.PgUUID(workspaceID),
	}); err != nil {
		return Subscription{}, mapDBError(err)
	}

	// Persist recomputed period boundaries (cycle change, start-date
	// change or manual next-billing-date reset).
	if recomputePeriods {
		if err := generated.New(s.pool).SetSubscriptionPeriod(ctx, generated.SetSubscriptionPeriodParams{
			AnchorDate:        ts(merged.AnchorDate),
			PeriodStart:       ts(merged.CurrentPeriodStart),
			PeriodEnd:         tsPtr(merged.CurrentPeriodEnd),
			NextBillingDate:   tsPtr(merged.NextBillingDate),
			Status:            merged.Status,
			CancelAtPeriodEnd: merged.CancelAtPeriodEnd,
			ID:                database.PgUUID(id),
			WorkspaceID:       database.PgUUID(workspaceID),
		}); err != nil {
			return Subscription{}, mapDBError(err)
		}
	}
	return s.Get(ctx, workspaceID, id)
}

// Pause moves a live subscription to paused.
func (s *Service) Pause(ctx context.Context, workspaceID, id uuid.UUID) (Subscription, error) {
	existing, err := s.Get(ctx, workspaceID, id)
	if err != nil {
		return Subscription{}, err
	}
	switch existing.Status {
	case string(StatusActive), string(StatusTrial):
	default:
		return Subscription{}, pkgerrors.ErrConflict.WithDetails(
			pkgerrors.Field("status", "only trial/active subscriptions can be paused"))
	}
	if err := s.setPeriod(ctx, workspaceID, id, existing, string(StatusPaused), existing.CancelAtPeriodEnd); err != nil {
		return Subscription{}, err
	}
	return s.Get(ctx, workspaceID, id)
}

// Resume moves a paused subscription back to live.
func (s *Service) Resume(ctx context.Context, workspaceID, id uuid.UUID) (Subscription, error) {
	existing, err := s.Get(ctx, workspaceID, id)
	if err != nil {
		return Subscription{}, err
	}
	if existing.Status != string(StatusPaused) {
		return Subscription{}, pkgerrors.ErrConflict.WithDetails(
			pkgerrors.Field("status", "only paused subscriptions can be resumed"))
	}
	status := string(StatusActive)
	if existing.TrialEnd != nil && existing.TrialEnd.After(time.Now()) {
		status = string(StatusTrial)
	}
	if err := s.setPeriod(ctx, workspaceID, id, existing, status, existing.CancelAtPeriodEnd); err != nil {
		return Subscription{}, err
	}
	return s.Get(ctx, workspaceID, id)
}

// Cancel keeps the paid period alive and schedules cancellation at its
// end (plan §4.2: cancelling auto-renew does not kill the period).
func (s *Service) Cancel(ctx context.Context, workspaceID, id uuid.UUID) (Subscription, error) {
	existing, err := s.Get(ctx, workspaceID, id)
	if err != nil {
		return Subscription{}, err
	}
	switch existing.Status {
	case string(StatusActive), string(StatusTrial):
	default:
		return Subscription{}, pkgerrors.ErrConflict.WithDetails(
			pkgerrors.Field("status", "only live subscriptions can be cancelled"))
	}
	if err := s.setPeriod(ctx, workspaceID, id, existing, existing.Status, true); err != nil {
		return Subscription{}, err
	}
	return s.Get(ctx, workspaceID, id)
}

// Renew advances the subscription by one billing cycle (typically after
// a real payment — see the payment domain). Clears cancel_at_period_end
// because the user explicitly resubscribed.
func (s *Service) Renew(ctx context.Context, workspaceID, id uuid.UUID) (Subscription, error) {
	existing, err := s.Get(ctx, workspaceID, id)
	if err != nil {
		return Subscription{}, err
	}
	switch existing.Status {
	case string(StatusActive), string(StatusTrial), string(StatusExpired), string(StatusCancelled), string(StatusPaused):
		// All states may renew; the cycle restarts.
	default:
		return Subscription{}, pkgerrors.ErrConflict.WithDetails(pkgerrors.Field("status", "unknown status"))
	}

	periodStart := existing.CurrentPeriodStart
	if existing.CurrentPeriodEnd != nil {
		periodStart = *existing.CurrentPeriodEnd
	}
	periodEnd, nextBilling := computePeriods(existing.AnchorDate, existing.cycle(), periodStart, true)

	if err := generated.New(s.pool).SetSubscriptionPeriod(ctx, generated.SetSubscriptionPeriodParams{
		AnchorDate:        ts(existing.AnchorDate),
		PeriodStart:       ts(periodStart),
		PeriodEnd:         tsPtr(periodEnd),
		NextBillingDate:   tsPtr(nextBilling),
		Status:            string(StatusActive),
		CancelAtPeriodEnd: false,
		ID:                database.PgUUID(id),
		WorkspaceID:       database.PgUUID(workspaceID),
	}); err != nil {
		return Subscription{}, mapDBError(err)
	}
	return s.Get(ctx, workspaceID, id)
}

// Archive soft-deletes the subscription (plan §12.8).
func (s *Service) Archive(ctx context.Context, workspaceID, id uuid.UUID) error {
	n, err := generated.New(s.pool).ArchiveSubscription(ctx, generated.ArchiveSubscriptionParams{
		ID:          database.PgUUID(id),
		WorkspaceID: database.PgUUID(workspaceID),
	})
	if err != nil {
		return mapDBError(err)
	}
	if n == 0 {
		return pkgerrors.ErrNotFound
	}
	return nil
}

func (s *Service) setPeriod(ctx context.Context, workspaceID, id uuid.UUID, existing Subscription, status string, cancelAtEnd bool) error {
	// Period fields are preserved on pause/resume/cancel; only status
	// and the cancel flag change here.
	_ = existing
	if err := generated.New(s.pool).SetSubscriptionPeriod(ctx, generated.SetSubscriptionPeriodParams{
		AnchorDate:        ts(existing.AnchorDate),
		PeriodStart:       ts(existing.CurrentPeriodStart),
		PeriodEnd:         tsPtr(existing.CurrentPeriodEnd),
		NextBillingDate:   tsPtr(existing.NextBillingDate),
		Status:            status,
		CancelAtPeriodEnd: cancelAtEnd,
		ID:                database.PgUUID(id),
		WorkspaceID:       database.PgUUID(workspaceID),
	}); err != nil {
		return mapDBError(err)
	}
	return nil
}

// ---------- pgtype plumbing ----------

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

func derefString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
