package subscription

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"

	"subtrack/internal/platform/webutil"
	pkgerrors "subtrack/pkg/errors"
	"subtrack/pkg/money"
	"subtrack/pkg/recurrence"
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

func datePtr(t time.Time) *time.Time { return &t }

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
	if in.BillingInterval == nil || in.BillingUnit == nil {
		return Subscription{}, webutil.Field("billing_interval", "billing_interval and billing_unit are required")
	}
	cycle := recurrence.Cycle{Interval: *in.BillingInterval, Unit: recurrence.Unit(*in.BillingUnit)}
	if err := cycle.Validate(); err != nil {
		return Subscription{}, webutil.Field("billing_interval", err.Error())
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
		trialEnd = datePtr(t)
	}

	categoryID, err := parseOptionalUUID(derefString(in.CategoryID))
	if err != nil {
		return Subscription{}, webutil.Field("category_id", "must be a UUID")
	}
	paymentMethodID, err := parseOptionalUUID(derefString(in.PaymentMethodID))
	if err != nil {
		return Subscription{}, webutil.Field("payment_method_id", "must be a UUID")
	}

	for name, u := range map[string]*string{
		"logo_url":       in.LogoURL,
		"website_url":    in.WebsiteURL,
		"management_url": in.ManagementURL,
	} {
		if u != nil {
			if err := validateURL(*u); err != nil {
				return Subscription{}, webutil.Field(name, err.Error())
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

	return s.repo.Create(ctx, Subscription{
		WorkspaceID:        workspaceID,
		Name:               name,
		LogoURL:            in.LogoURL,
		WebsiteURL:         in.WebsiteURL,
		ManagementURL:      in.ManagementURL,
		Description:        derefString(in.Description),
		CategoryID:         categoryID,
		PaymentMethodID:    paymentMethodID,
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
	})
}

// Get fetches one subscription within the workspace.
func (s *Service) Get(ctx context.Context, workspaceID, id uuid.UUID) (Subscription, error) {
	return s.repo.Get(ctx, workspaceID, id)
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
	total, err := s.repo.Count(ctx, workspaceID, q.Status)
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
			if err := validateURL(*u); err != nil {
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
	if in.PaymentMethodID != nil {
		pid, err := parseOptionalUUID(*in.PaymentMethodID)
		if err != nil {
			return Subscription{}, webutil.Field("payment_method_id", "must be a UUID or empty")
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
			merged.TrialEnd = datePtr(t)
		}
	}
	if in.StartDate != nil {
		t, err := parseDate(*in.StartDate)
		if err != nil {
			return Subscription{}, webutil.Field("start_date", "must be an ISO 8601 date")
		}
		merged.StartDate = t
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

	recomputePeriods := in.StartDate != nil || in.BillingInterval != nil || in.BillingUnit != nil
	if in.NextBillingDate != nil {
		// Manual adjustment: the chosen day becomes the new period start
		// AND the new anchor (v1.1 decision).
		t, err := parseDate(*in.NextBillingDate)
		if err != nil {
			return Subscription{}, webutil.Field("next_billing_date", "must be an ISO 8601 date")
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

	// Persist fields plus (when recomputed) period boundaries atomically:
	// a half-updated subscription is never observable (A3).
	if recomputePeriods {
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

// Renew advances the subscription by one billing cycle. Clears
// cancel_at_period_end because the user explicitly resubscribed.
func (s *Service) Renew(ctx context.Context, workspaceID, id uuid.UUID) (Subscription, error) {
	existing, err := s.repo.Get(ctx, workspaceID, id)
	if err != nil {
		return Subscription{}, err
	}

	periodStart := existing.CurrentPeriodStart
	if existing.CurrentPeriodEnd != nil {
		periodStart = *existing.CurrentPeriodEnd
	}
	periodEnd, nextBilling := computePeriods(existing.AnchorDate, existing.Cycle(), periodStart, true)

	renewed := existing
	renewed.CurrentPeriodStart = periodStart
	renewed.CurrentPeriodEnd = periodEnd
	renewed.NextBillingDate = nextBilling
	renewed.Status = string(StatusActive)
	renewed.CancelAtPeriodEnd = false
	if err := s.repo.SetPeriod(ctx, renewed); err != nil {
		return Subscription{}, err
	}
	return s.repo.Get(ctx, workspaceID, id)
}

// Archive soft-deletes the subscription (plan §12.8).
func (s *Service) Archive(ctx context.Context, workspaceID, id uuid.UUID) error {
	n, err := s.repo.Archive(ctx, workspaceID, id)
	if err != nil {
		return err
	}
	if n == 0 {
		return pkgerrors.ErrNotFound
	}
	return nil
}

func derefString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
