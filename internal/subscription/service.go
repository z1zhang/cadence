package subscription

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"cadence/internal/platform/webutil"
	pkgerrors "cadence/pkg/errors"
	"cadence/pkg/money"
	"cadence/pkg/recurrence"
)

// Service implements the business rules. It owns flows and decisions;
// persistence lives in the Repository.
type Service struct {
	repo Repository
}

// NewService builds the service.
func NewService(repo Repository) *Service {
	return &Service{repo: repo}
}

// ---------- helpers ----------

func parseDate(raw string) (time.Time, error) {
	return webutil.ParseDate(raw)
}

func parseOptionalUUID(raw string) (*uuid.UUID, error) {
	if raw == "" {
		return nil, nil
	}
	id, err := uuid.Parse(raw)
	if err != nil {
		return nil, err
	}
	return &id, nil
}

// computePeriods derives period boundaries from the anchor and cycle.
// next billing is only set for live, renewing subscriptions.
func computePeriods(anchor time.Time, cycle recurrence.Cycle, periodStart time.Time, live bool) (periodEnd, nextBilling *time.Time) {
	end := recurrence.PeriodEnd(anchor, cycle, periodStart)
	periodEnd = new(end)
	if live {
		nextBilling = new(end)
	}
	return periodEnd, nextBilling
}

// ---------- commands ----------

// Create validates the input and derives the first billing period from
// the start date.
func (s *Service) Create(ctx context.Context, workspaceID uuid.UUID, in Input) (Subscription, error) {
	if in.Name == nil || strings.TrimSpace(*in.Name) == "" {
		return Subscription{}, webutil.Field("name", "is required")
	}
	name := strings.TrimSpace(*in.Name)
	if len(name) > 200 {
		return Subscription{}, webutil.Field("name", "must be at most 200 characters")
	}
	if in.Amount == nil || in.Currency == nil {
		return Subscription{}, webutil.Field("amount", "amount and currency are required")
	}
	m, err := money.FromString(*in.Amount, *in.Currency)
	if err != nil {
		return Subscription{}, webutil.Field("amount", "must be a decimal amount with an ISO 4217 currency")
	}
	// Guard against plausible typos (CYN vs CNY): the code must exist
	// in the built-in ISO 4217 table, not just look like one.
	if !money.Known(m.Currency) {
		return Subscription{}, webutil.Field("currency", "must be a known ISO 4217 currency code")
	}
	permanent := in.Permanent != nil && *in.Permanent
	var cycle recurrence.Cycle
	if permanent {
		// The DB still requires a valid cycle shape, but it is inert for a
		// permanent subscription (the fields are hidden in the UI).
		interval, unit := 1, "month"
		if in.BillingInterval != nil {
			interval = *in.BillingInterval
		}
		if in.BillingUnit != nil {
			unit = *in.BillingUnit
		}
		cycle = recurrence.Cycle{Interval: interval, Unit: recurrence.Unit(unit)}
		if err := cycle.Validate(); err != nil {
			return Subscription{}, webutil.Field("billing_interval", err.Error())
		}
	} else {
		if in.BillingInterval == nil || in.BillingUnit == nil {
			return Subscription{}, webutil.Field("billing_interval", "billing_interval and billing_unit are required")
		}
		cycle = recurrence.Cycle{Interval: *in.BillingInterval, Unit: recurrence.Unit(*in.BillingUnit)}
		if err := cycle.Validate(); err != nil {
			return Subscription{}, webutil.Field("billing_interval", err.Error())
		}
	}
	if in.StartDate == nil {
		return Subscription{}, webutil.Field("start_date", "is required")
	}
	start, err := parseDate(*in.StartDate)
	if err != nil {
		return Subscription{}, webutil.Field("start_date", "must be an ISO 8601 date")
	}

	var trialEnd *time.Time
	if in.TrialEnd != nil && strings.TrimSpace(*in.TrialEnd) != "" {
		t, err := parseDate(*in.TrialEnd)
		if err != nil {
			return Subscription{}, webutil.Field("trial_end", "must be an ISO 8601 date")
		}
		trialEnd = new(t)
	}
	if permanent {
		trialEnd = nil
	}

	categoryID, err := parseOptionalUUID(derefString(in.CategoryID))
	if err != nil {
		return Subscription{}, webutil.Field("category_id", "must be a UUID")
	}

	for name, u := range map[string]*string{
		"logo_url":       in.LogoURL,
		"website_url":    in.WebsiteURL,
		"management_url": in.ManagementURL,
	} {
		if u != nil {
			if name == "logo_url" {
				if err := validateLogoURL(*u); err != nil {
					return Subscription{}, webutil.Field(name, err.Error())
				}
				continue
			}
			if err := validateURL(*u); err != nil {
				return Subscription{}, webutil.Field(name, err.Error())
			}
		}
	}

	logoProvider, logoSlug, err := normalizeLogoMeta(in.LogoProvider, in.LogoSlug)
	if err != nil {
		return Subscription{}, err
	}
	if logoProvider != nil && (in.LogoURL == nil || strings.TrimSpace(*in.LogoURL) == "") {
		return Subscription{}, webutil.Field("logo_provider", "requires logo_url")
	}

	autoRenew := true
	if in.AutoRenew != nil {
		autoRenew = *in.AutoRenew
	}
	if permanent {
		autoRenew = false
	}

	status := string(StatusActive)
	if trialEnd != nil {
		status = string(StatusTrial)
	}

	// First period: anchored at the start date. Permanent subscriptions do
	// not have one.
	var periodEnd, nextBilling *time.Time
	if !permanent {
		periodEnd, nextBilling = computePeriods(start, cycle, start, autoRenew)
	}

	return s.repo.Create(ctx, Subscription{
		WorkspaceID:        workspaceID,
		Name:               name,
		LogoURL:            in.LogoURL,
		LogoProvider:       logoProvider,
		LogoSlug:           logoSlug,
		WebsiteURL:         in.WebsiteURL,
		ManagementURL:      in.ManagementURL,
		Description:        derefString(in.Description),
		CategoryID:         categoryID,
		Amount:             m.Amount,
		Currency:           m.Currency,
		BillingInterval:    cycle.Interval,
		BillingUnit:        string(cycle.Unit),
		StartDate:          start,
		AnchorDate:         start,
		CurrentPeriodStart: start,
		CurrentPeriodEnd:   periodEnd,
		NextBillingDate:    nextBilling,
		TrialEnd:           trialEnd,
		AutoRenew:          autoRenew,
		CancelAtPeriodEnd:  false,
		Status:             status,
		Notes:              derefString(in.Notes),
		Permanent:          permanent,
	})
}

// Get fetches one live subscription within the workspace.
func (s *Service) Get(ctx context.Context, workspaceID, id uuid.UUID) (Subscription, error) {
	return s.repo.Get(ctx, workspaceID, id)
}

// GetArchived fetches an archived subscription for the read-only view.
func (s *Service) GetArchived(ctx context.Context, workspaceID, id uuid.UUID) (Subscription, error) {
	return s.repo.GetArchived(ctx, workspaceID, id)
}

// List returns a page of subscriptions plus the total count.
func (s *Service) List(ctx context.Context, workspaceID uuid.UUID, q ListQuery) ([]Subscription, int64, error) {
	if !ValidSortBy(q.SortBy) {
		return nil, 0, webutil.Field("sort_by", "invalid sort field")
	}
	if q.Status != nil && *q.Status != "" && !ValidStatus(*q.Status) {
		return nil, 0, webutil.Field("status", "invalid status filter")
	}
	subs, err := s.repo.List(ctx, workspaceID, q)
	if err != nil {
		return nil, 0, err
	}
	total, err := s.repo.Count(ctx, workspaceID, q)
	if err != nil {
		return nil, 0, err
	}
	return subs, total, nil
}

// Update applies a partial patch. Cycle or start-date changes recompute
// period boundaries; a manual next_billing_date resets the anchor
// (plan §4.3 v1.1).
func (s *Service) Update(ctx context.Context, workspaceID, id uuid.UUID, in Input) (Subscription, error) {
	existing, err := s.repo.Get(ctx, workspaceID, id)
	if err != nil {
		return Subscription{}, err
	}
	merged := existing // copy
	wasPermanent := merged.Permanent
	if in.Permanent != nil {
		merged.Permanent = *in.Permanent
	}
	permanentChanged := wasPermanent != merged.Permanent

	if in.Name != nil {
		if strings.TrimSpace(*in.Name) == "" || len(*in.Name) > 200 {
			return Subscription{}, webutil.Field("name", "must be 1-200 characters")
		}
		merged.Name = strings.TrimSpace(*in.Name)
	}
	for field, u := range map[string]*string{
		"logo_url":       in.LogoURL,
		"website_url":    in.WebsiteURL,
		"management_url": in.ManagementURL,
	} {
		if u != nil {
			validate := validateURL
			if field == "logo_url" {
				validate = validateLogoURL
			}
			if err := validate(*u); err != nil {
				return Subscription{}, webutil.Field(field, err.Error())
			}
			switch field {
			case "logo_url":
				merged.LogoURL = u
			case "website_url":
				merged.WebsiteURL = u
			case "management_url":
				merged.ManagementURL = u
			}
		}
	}
	logoProvider, logoSlug, err := normalizeLogoMeta(in.LogoProvider, in.LogoSlug)
	if err != nil {
		return Subscription{}, err
	}
	if logoProvider != nil {
		if merged.LogoURL == nil || strings.TrimSpace(*merged.LogoURL) == "" {
			return Subscription{}, webutil.Field("logo_provider", "requires logo_url")
		}
		merged.LogoProvider, merged.LogoSlug = logoProvider, logoSlug
	}
	// Clearing the logo clears its provenance too, so a stale provider
	// slug never outlives the image it described.
	if in.LogoURL != nil && strings.TrimSpace(*in.LogoURL) == "" {
		merged.LogoProvider, merged.LogoSlug = nil, nil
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
			return Subscription{}, webutil.Field("category_id", "must be a UUID or empty")
		}
		merged.CategoryID = cid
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
			return Subscription{}, webutil.Field("amount", "must be a decimal amount with an ISO 4217 currency")
		}
		if !money.Known(m.Currency) {
			return Subscription{}, webutil.Field("currency", "must be a known ISO 4217 currency code")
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
				return Subscription{}, webutil.Field("trial_end", "must be an ISO 8601 date")
			}
			merged.TrialEnd = new(t)
		}
	}
	if in.StartDate != nil {
		t, err := parseDate(*in.StartDate)
		if err != nil {
			return Subscription{}, webutil.Field("start_date", "must be an ISO 8601 date")
		}
		merged.StartDate = t
		if merged.Permanent {
			merged.AnchorDate = t
			merged.CurrentPeriodStart = t
		}
	}

	// Cycle: merged from existing unless patched.
	cycle := merged.Cycle()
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
			return Subscription{}, webutil.Field("billing_interval", err.Error())
		}
		merged.BillingInterval, merged.BillingUnit = cycle.Interval, string(cycle.Unit)
	}

	if merged.Permanent && in.NextBillingDate != nil {
		return Subscription{}, webutil.Field("next_billing_date", "is not valid for permanent subscriptions")
	}
	if merged.Permanent {
		merged.AutoRenew = false
		merged.CancelAtPeriodEnd = false
		merged.TrialEnd = nil
		if merged.Status == string(StatusTrial) || merged.Status == string(StatusPaused) {
			merged.Status = string(StatusActive)
		}
		merged.CurrentPeriodEnd = nil
		merged.NextBillingDate = nil
	}

	recomputePeriods := in.StartDate != nil || in.BillingInterval != nil || in.BillingUnit != nil
	if merged.Permanent {
		recomputePeriods = false
	}
	if wasPermanent && !merged.Permanent {
		recomputePeriods = true
	}
	if in.NextBillingDate != nil {
		// "Next renewal is on this date": the chosen date closes the current
		// period and becomes the anchor, so later cycles land on the same
		// day-of-month. This is how a non-calendar renewal (e.g. the 23rd
		// instead of the 20th) is expressed.
		t, err := parseDate(*in.NextBillingDate)
		if err != nil {
			return Subscription{}, webutil.Field("next_billing_date", "must be an ISO 8601 date")
		}
		if !t.After(merged.CurrentPeriodStart) {
			return Subscription{}, webutil.Field("next_billing_date", fmt.Sprintf(
				"must be after the current period start (%s)",
				merged.CurrentPeriodStart.Format(time.DateOnly)))
		}
		merged.AnchorDate = t
		merged.CurrentPeriodEnd = &t
		if merged.AutoRenew &&
			(merged.Status == string(StatusActive) || merged.Status == string(StatusTrial)) {
			merged.NextBillingDate = &t
		} else {
			merged.NextBillingDate = nil
		}
		// The period is explicit now: don't let computePeriods overwrite it.
		recomputePeriods = false
		if err := s.repo.UpdateWithPeriod(ctx, merged); err != nil {
			return Subscription{}, err
		}
		return s.repo.Get(ctx, workspaceID, id)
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

	// Persist fields plus (when recomputed) period boundaries atomically:
	// a half-updated subscription is never observable (A3).
	if recomputePeriods {
		if err := s.repo.UpdateWithPeriod(ctx, merged); err != nil {
			return Subscription{}, err
		}
	} else if merged.Permanent || permanentChanged {
		if err := s.repo.UpdateWithPeriod(ctx, merged); err != nil {
			return Subscription{}, err
		}
	} else {
		if err := s.repo.Update(ctx, merged); err != nil {
			return Subscription{}, err
		}
	}
	return s.repo.Get(ctx, workspaceID, id)
}

// Pause moves a live subscription to paused.
func (s *Service) Pause(ctx context.Context, workspaceID, id uuid.UUID) (Subscription, error) {
	existing, err := s.repo.Get(ctx, workspaceID, id)
	if err != nil {
		return Subscription{}, err
	}
	if existing.Permanent {
		return Subscription{}, pkgerrors.ErrConflict.WithDetails(
			pkgerrors.Field("permanent", "permanent subscriptions cannot be paused"))
	}
	switch existing.Status {
	case string(StatusActive), string(StatusTrial):
	default:
		return Subscription{}, pkgerrors.ErrConflict.WithDetails(
			pkgerrors.Field("status", "only trial/active subscriptions can be paused"))
	}
	existing.Status = string(StatusPaused)
	if err := s.repo.SetPeriod(ctx, existing); err != nil {
		return Subscription{}, err
	}
	return s.repo.Get(ctx, workspaceID, id)
}

// Resume moves a paused subscription back to live.
func (s *Service) Resume(ctx context.Context, workspaceID, id uuid.UUID) (Subscription, error) {
	existing, err := s.repo.Get(ctx, workspaceID, id)
	if err != nil {
		return Subscription{}, err
	}
	if existing.Status != string(StatusPaused) {
		return Subscription{}, pkgerrors.ErrConflict.WithDetails(
			pkgerrors.Field("status", "only paused subscriptions can be resumed"))
	}
	if existing.TrialEnd != nil && existing.TrialEnd.After(time.Now()) {
		existing.Status = string(StatusTrial)
	} else {
		existing.Status = string(StatusActive)
	}
	if err := s.repo.SetPeriod(ctx, existing); err != nil {
		return Subscription{}, err
	}
	return s.repo.Get(ctx, workspaceID, id)
}

// Cancel keeps the paid period alive and schedules cancellation at its
// end (plan §4.2: cancelling auto-renew does not kill the period).
func (s *Service) Cancel(ctx context.Context, workspaceID, id uuid.UUID) (Subscription, error) {
	existing, err := s.repo.Get(ctx, workspaceID, id)
	if err != nil {
		return Subscription{}, err
	}
	if existing.Permanent {
		return Subscription{}, pkgerrors.ErrConflict.WithDetails(
			pkgerrors.Field("permanent", "permanent subscriptions cannot be cancelled"))
	}
	switch existing.Status {
	case string(StatusActive), string(StatusTrial):
	default:
		return Subscription{}, pkgerrors.ErrConflict.WithDetails(
			pkgerrors.Field("status", "only live subscriptions can be cancelled"))
	}
	existing.CancelAtPeriodEnd = true
	if err := s.repo.SetPeriod(ctx, existing); err != nil {
		return Subscription{}, err
	}
	return s.repo.Get(ctx, workspaceID, id)
}

// UndoCancel clears a scheduled cancellation while the paid period is
// still running, returning the subscription to normal auto-renewal.
func (s *Service) UndoCancel(ctx context.Context, workspaceID, id uuid.UUID) (Subscription, error) {
	existing, err := s.repo.Get(ctx, workspaceID, id)
	if err != nil {
		return Subscription{}, err
	}
	switch existing.Status {
	case string(StatusActive), string(StatusTrial):
	default:
		return Subscription{}, pkgerrors.ErrConflict.WithDetails(
			pkgerrors.Field("status", "only live subscriptions can undo cancellation"))
	}
	if !existing.CancelAtPeriodEnd {
		return Subscription{}, pkgerrors.ErrConflict.WithDetails(
			pkgerrors.Field("status", "subscription is not scheduled for cancellation"))
	}
	existing.CancelAtPeriodEnd = false
	if err := s.repo.SetPeriod(ctx, existing); err != nil {
		return Subscription{}, err
	}
	return s.repo.Get(ctx, workspaceID, id)
}

// Renew buys one more billing cycle. When the current period is still
// running, the purchase is queued (pending_renewals) so the current
// period and its progress stay untouched; otherwise it starts now.
// Cycles already queued and due are consumed first. Clears
// cancel_at_period_end because the user explicitly resubscribed.
func (s *Service) Renew(ctx context.Context, workspaceID, id uuid.UUID) (Subscription, error) {
	existing, err := s.repo.Get(ctx, workspaceID, id)
	if err != nil {
		return Subscription{}, err
	}
	if existing.Permanent {
		return Subscription{}, pkgerrors.ErrConflict.WithDetails(
			pkgerrors.Field("permanent", "permanent subscriptions do not renew"))
	}

	now := time.Now().UTC()
	cycle := existing.Cycle()
	pending := existing.PendingRenewals
	if pending < 0 {
		pending = 0
	}

	// A queued (already paid) cycle may be due before the background worker
	// ticks. Consume those first so the new purchase is evaluated against the
	// correct current period.
	for pending > 0 && existing.CurrentPeriodEnd != nil && !existing.CurrentPeriodEnd.After(now) {
		nextStart := *existing.CurrentPeriodEnd
		nextEnd := recurrence.PeriodEnd(existing.AnchorDate, cycle, nextStart)
		existing.CurrentPeriodStart = nextStart
		existing.CurrentPeriodEnd = &nextEnd
		pending--
	}

	var renewalStart, renewalEnd time.Time
	if existing.CurrentPeriodEnd != nil && existing.CurrentPeriodEnd.After(now) {
		// Current period still running: queue this purchase after any
		// already queued cycles.
		start := *existing.CurrentPeriodEnd
		for i := 0; i < pending; i++ {
			start = recurrence.PeriodEnd(existing.AnchorDate, cycle, start)
		}
		end := recurrence.PeriodEnd(existing.AnchorDate, cycle, start)
		pending++
		renewalStart, renewalEnd = start, end
	} else {
		// Due (or missing period): start the purchased cycle now.
		start := existing.CurrentPeriodStart
		if existing.CurrentPeriodEnd != nil {
			start = *existing.CurrentPeriodEnd
		}
		end := recurrence.PeriodEnd(existing.AnchorDate, cycle, start)
		existing.CurrentPeriodStart = start
		existing.CurrentPeriodEnd = &end
		renewalStart, renewalEnd = start, end
	}

	// A manual-renew subscription must stay manual after renewal: it gets a
	// new period but no next_billing_date, otherwise the worker would start
	// auto-advancing it and it would never need/expire for a decision.
	existing.PendingRenewals = pending
	existing.Status = string(StatusActive)
	existing.CancelAtPeriodEnd = false
	if existing.AutoRenew {
		existing.NextBillingDate = existing.CurrentPeriodEnd
	} else {
		existing.NextBillingDate = nil
	}
	if err := s.repo.SetPeriod(ctx, existing); err != nil {
		return Subscription{}, err
	}
	renewed, err := s.repo.Get(ctx, workspaceID, id)
	if err != nil {
		return Subscription{}, err
	}
	renewed.RenewalPeriodStart = &renewalStart
	renewed.RenewalPeriodEnd = &renewalEnd
	return renewed, nil
}

// Restore un-archives a subscription and returns it to active.
func (s *Service) Restore(ctx context.Context, workspaceID, id uuid.UUID) (Subscription, error) {
	n, err := s.repo.Restore(ctx, workspaceID, id)
	if err != nil {
		return Subscription{}, err
	}
	if n == 0 {
		return Subscription{}, pkgerrors.ErrNotFound
	}
	return s.repo.Get(ctx, workspaceID, id)
}

// Archive moves a live subscription into the business archive: it
// leaves the default list but stays visible under the archive filter.
func (s *Service) Archive(ctx context.Context, workspaceID, id uuid.UUID) (Subscription, error) {
	n, err := s.repo.SetArchived(ctx, workspaceID, id)
	if err != nil {
		return Subscription{}, err
	}
	if n == 0 {
		return Subscription{}, pkgerrors.ErrConflict.WithDetails(
			pkgerrors.Field("status", "subscription is already archived"))
	}
	return s.repo.Get(ctx, workspaceID, id)
}

// Delete permanently removes the subscription, its bills, tag links and
// notifications.
func (s *Service) Delete(ctx context.Context, workspaceID, id uuid.UUID) error {
	n, err := s.repo.Delete(ctx, workspaceID, id)
	if err != nil {
		return err
	}
	if n == 0 {
		return pkgerrors.ErrNotFound
	}
	return nil
}

// normalizeLogoMeta validates the optional icon provenance: provider
// and slug are a pair, stored lowercase, and only meaningful with a
// logo_url. Empty strings mean "not provided".
func normalizeLogoMeta(provider, slug *string) (normalizedProvider, normalizedSlug *string, err error) {
	if provider == nil && slug == nil {
		return nil, nil, nil
	}
	var p, s string
	if provider != nil {
		p = strings.ToLower(strings.TrimSpace(*provider))
	}
	if slug != nil {
		s = strings.TrimSpace(*slug)
	}
	if p == "" && s == "" {
		return nil, nil, nil
	}
	if p == "" || s == "" {
		return nil, nil, webutil.Field("logo_provider", "logo_provider and logo_slug must be set together")
	}
	if len(p) > 64 {
		return nil, nil, webutil.Field("logo_provider", "must be at most 64 characters")
	}
	if len(s) > 200 {
		return nil, nil, webutil.Field("logo_slug", "must be at most 200 characters")
	}
	return &p, &s, nil
}

func derefString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
