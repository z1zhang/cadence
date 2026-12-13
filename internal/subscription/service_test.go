package subscription_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"

	"cadence/internal/subscription"
	pkgerrors "cadence/pkg/errors"
)

// stubRepo implements subscription.Repository against in-memory state;
// every write records the received entity for assertions.
type stubRepo struct {
	subscription.Repository // panics on unexpected calls

	stored subscription.Subscription
	getErr error

	updates         []subscription.Subscription // via Update
	updatesWithPrio []subscription.Subscription // via UpdateWithPeriod
	setPeriods      []subscription.Subscription
}

func (r *stubRepo) Get(_ context.Context, _, _ uuid.UUID) (subscription.Subscription, error) {
	if r.getErr != nil {
		return subscription.Subscription{}, r.getErr
	}
	return r.stored, nil
}

func (r *stubRepo) Update(_ context.Context, s subscription.Subscription) error {
	r.updates = append(r.updates, s)
	return nil
}

func (r *stubRepo) UpdateWithPeriod(_ context.Context, s subscription.Subscription) error {
	r.updatesWithPrio = append(r.updatesWithPrio, s)
	return nil
}

func (r *stubRepo) SetPeriod(_ context.Context, s subscription.Subscription) error {
	r.setPeriods = append(r.setPeriods, s)
	return nil
}

var (
	wsID  = uuid.New()
	subID = uuid.New()
)

// base is a live monthly subscription: started and anchored 2025-01-31,
// current period 2025-01-31 -> 2025-02-28 (month-end clamp).
func base() subscription.Subscription {
	periodStart := time.Date(2025, 1, 31, 0, 0, 0, 0, time.UTC)
	periodEnd := time.Date(2025, 2, 28, 0, 0, 0, 0, time.UTC)
	return subscription.Subscription{
		ID:                 subID,
		WorkspaceID:        wsID,
		Name:               "JetBrains",
		Amount:             decimal.RequireFromString("289.00"),
		Currency:           "USD",
		BillingInterval:    1,
		BillingUnit:        "month",
		StartDate:          periodStart,
		AnchorDate:         periodStart,
		CurrentPeriodStart: periodStart,
		CurrentPeriodEnd:   &periodEnd,
		AutoRenew:          true,
		Status:             string(subscription.StatusActive),
	}
}

// TestUpdateValidationRejectsBadPatches: each invalid patch must fail
// with a field-level validation error naming the offending field.
func TestUpdateValidationRejectsBadPatches(t *testing.T) {
	tests := []struct {
		name  string
		patch subscription.Input
		field string
	}{
		{"empty name", subscription.Input{Name: new("  ")}, "name"},
		{"long name", subscription.Input{Name: new(string(make([]byte, 201)))}, "name"},
		{"bad amount", subscription.Input{Amount: new("12,34")}, "amount"},
		{"unknown currency", subscription.Input{Currency: new("CYN")}, "currency"},
		{"bad start date", subscription.Input{StartDate: new("31-01-2025")}, "start_date"},
		{"bad trial end", subscription.Input{TrialEnd: new("not-a-date")}, "trial_end"},
		{"bad cycle unit", subscription.Input{BillingUnit: new("decade")}, "billing_interval"},
		{"bad cycle interval", subscription.Input{BillingInterval: new(0)}, "billing_interval"},
		{"bad category uuid", subscription.Input{CategoryID: new("nope")}, "category_id"},
		{"bad next billing date", subscription.Input{NextBillingDate: new("x")}, "next_billing_date"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := subscription.NewService(&stubRepo{stored: base()})
			_, err := svc.Update(context.Background(), wsID, subID, tt.patch)
			require.Error(t, err)
			e := pkgerrors.AsError(err)
			require.NotNil(t, e)
			require.Equal(t, tt.field, firstField(e))
		})
	}
}

func firstField(e *pkgerrors.Error) string {
	for f := range e.Details {
		return f
	}
	return ""
}

// TestUpdateCycleChangeRecomputesPeriods: patching the cycle goes
// through the ATOMIC UpdateWithPeriod path and recomputes boundaries
// from the anchor.
func TestUpdateCycleChangeRecomputesPeriods(t *testing.T) {
	repo := &stubRepo{stored: base()}
	svc := subscription.NewService(repo)

	out, err := svc.Update(context.Background(), wsID, subID, subscription.Input{
		BillingInterval: new(2),
	})
	require.NoError(t, err)

	require.Empty(t, repo.updates, "period recomputation must not use the non-atomic path")
	require.Len(t, repo.updatesWithPrio, 1)
	merged := repo.updatesWithPrio[0]
	require.Equal(t, 2, merged.BillingInterval)

	// Anchor 2025-01-31, 2-month cycle, period start 2025-01-31:
	// end = 2025-03-31 (no clamping needed).
	require.Equal(t, "2025-03-31 00:00:00 +0000 UTC", merged.CurrentPeriodEnd.String())
	require.NotNil(t, out.CurrentPeriodEnd)
}

// TestUpdateManualNextBillingResetsAnchor: setting next_billing_date
// moves both the period start AND the cycle anchor (v1.1 rule).
func TestUpdateManualNextBillingResetsAnchor(t *testing.T) {
	repo := &stubRepo{stored: base()}
	svc := subscription.NewService(repo)

	_, err := svc.Update(context.Background(), wsID, subID, subscription.Input{
		NextBillingDate: new("2025-03-15"),
	})
	require.NoError(t, err)

	merged := repo.updatesWithPrio[0]
	// The chosen day becomes the anchor, so later cycles follow it…
	require.Equal(t, "2025-03-15 00:00:00 +0000 UTC", merged.AnchorDate.String())
	// …but the running period keeps its start; only its end moves.
	require.Equal(t, "2025-01-31 00:00:00 +0000 UTC", merged.CurrentPeriodStart.String())
	require.Equal(t, "2025-03-15 00:00:00 +0000 UTC", merged.CurrentPeriodEnd.String())
	require.Equal(t, "2025-03-15 00:00:00 +0000 UTC", merged.NextBillingDate.String())
}

// TestUpdatePlainPatchSkipsPeriodWrite: a metadata-only patch uses the
// plain Update path — no period recomputation, no SetPeriod.
func TestUpdatePlainPatchSkipsPeriodWrite(t *testing.T) {
	repo := &stubRepo{stored: base()}
	svc := subscription.NewService(repo)

	_, err := svc.Update(context.Background(), wsID, subID, subscription.Input{
		Notes: new("family plan"),
	})
	require.NoError(t, err)

	require.Len(t, repo.updates, 1)
	require.Empty(t, repo.updatesWithPrio)
	require.Empty(t, repo.setPeriods)
}

// TestUpdateTrialWithoutEndBecomesActive: clearing trial_end promotes
// a trial subscription to active.
func TestUpdateTrialWithoutEndBecomesActive(t *testing.T) {
	trial := base()
	trial.Status = string(subscription.StatusTrial)
	trialEnd := time.Date(2025, 2, 15, 0, 0, 0, 0, time.UTC)
	trial.TrialEnd = &trialEnd
	repo := &stubRepo{stored: trial}
	svc := subscription.NewService(repo)

	_, err := svc.Update(context.Background(), wsID, subID, subscription.Input{
		TrialEnd: new(""),
	})
	require.NoError(t, err)
	require.Equal(t, string(subscription.StatusActive), repo.updates[0].Status)
}

// TestUpdateLogoProvenance: a logo patch stores the provider/slug pair
// (provider lowercased); clearing the logo clears its provenance.
func TestUpdateLogoProvenance(t *testing.T) {
	repo := &stubRepo{stored: base()}
	svc := subscription.NewService(repo)

	_, err := svc.Update(context.Background(), wsID, subID, subscription.Input{
		LogoURL:      new("https://cdn.simpleicons.org/jetbrains"),
		LogoProvider: new(" SimpleIcons "),
		LogoSlug:     new("jetbrains"),
	})
	require.NoError(t, err)
	merged := repo.updates[0]
	require.Equal(t, "https://cdn.simpleicons.org/jetbrains", *merged.LogoURL)
	require.Equal(t, "simpleicons", *merged.LogoProvider)
	require.Equal(t, "jetbrains", *merged.LogoSlug)

	repo = &stubRepo{stored: merged}
	svc = subscription.NewService(repo)
	_, err = svc.Update(context.Background(), wsID, subID, subscription.Input{
		LogoURL: new(""),
	})
	require.NoError(t, err)
	cleared := repo.updates[0]
	require.Nil(t, cleared.LogoProvider)
	require.Nil(t, cleared.LogoSlug)
}

// TestUpdateLogoValidation: provider/slug are a pair and need a logo_url.
func TestUpdateLogoValidation(t *testing.T) {
	tests := []struct {
		name  string
		patch subscription.Input
		field string
	}{
		{
			"provider without slug",
			subscription.Input{LogoURL: new("https://x.test/a.svg"), LogoProvider: new("iconify")},
			"logo_provider",
		},
		{
			"slug without provider",
			subscription.Input{LogoURL: new("https://x.test/a.svg"), LogoSlug: new("github")},
			"logo_provider",
		},
		{
			"provenance without logo",
			subscription.Input{LogoProvider: new("iconify"), LogoSlug: new("github")},
			"logo_provider",
		},
		{
			"slug too long",
			subscription.Input{
				LogoURL:      new("https://x.test/a.svg"),
				LogoProvider: new("iconify"),
				LogoSlug:     new(string(make([]byte, 201))),
			},
			"logo_slug",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := subscription.NewService(&stubRepo{stored: base()})
			_, err := svc.Update(context.Background(), wsID, subID, tt.patch)
			require.Error(t, err)
			e := pkgerrors.AsError(err)
			require.NotNil(t, e)
			require.Equal(t, tt.field, firstField(e))
		})
	}
}

// TestStatusTransitionGuards: pause/cancel accept only live states,
// resume accepts only paused; violations are 409 conflicts.
func TestStatusTransitionGuards(t *testing.T) {
	paused := base()
	paused.Status = string(subscription.StatusPaused)

	tests := []struct {
		name  string
		from  subscription.Subscription
		call  func(svc *subscription.Service) error
		field string
	}{
		{
			"pause from paused",
			paused,
			func(svc *subscription.Service) error {
				_, err := svc.Pause(context.Background(), wsID, subID)
				return err
			},
			"status",
		},
		{
			"resume from active",
			base(),
			func(svc *subscription.Service) error {
				_, err := svc.Resume(context.Background(), wsID, subID)
				return err
			},
			"status",
		},
		{
			"cancel from paused",
			paused,
			func(svc *subscription.Service) error {
				_, err := svc.Cancel(context.Background(), wsID, subID)
				return err
			},
			"status",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := subscription.NewService(&stubRepo{stored: tt.from})
			err := tt.call(svc)
			require.Error(t, err)
			e := pkgerrors.AsError(err)
			require.NotNil(t, e)
			require.Equal(t, 409, e.Status)
		})
	}
}

// TestPauseWritesStatus: pausing a live subscription persists paused.
func TestPauseWritesStatus(t *testing.T) {
	repo := &stubRepo{stored: base()}
	svc := subscription.NewService(repo)

	_, err := svc.Pause(context.Background(), wsID, subID)
	require.NoError(t, err)
	require.Len(t, repo.setPeriods, 1)
	require.Equal(t, string(subscription.StatusPaused), repo.setPeriods[0].Status)
}

// TestResumePromotesExpiredTrialToActive: a paused subscription whose
// trial has elapsed resumes as active, not trial.
func TestResumePromotesExpiredTrialToActive(t *testing.T) {
	paused := base()
	paused.Status = string(subscription.StatusPaused)
	past := time.Date(2024, 12, 1, 0, 0, 0, 0, time.UTC)
	paused.TrialEnd = &past
	repo := &stubRepo{stored: paused}
	svc := subscription.NewService(repo)

	_, err := svc.Resume(context.Background(), wsID, subID)
	require.NoError(t, err)
	require.Equal(t, string(subscription.StatusActive), repo.setPeriods[0].Status)
}

// TestRenewAdvancesOneCycle: renew moves the period to
// [current period end, next occurrence from the anchor) and clears
// cancel_at_period_end.
func TestRenewAdvancesOneCycle(t *testing.T) {
	existing := base()
	existing.CancelAtPeriodEnd = true
	repo := &stubRepo{stored: existing}
	svc := subscription.NewService(repo)

	_, err := svc.Renew(context.Background(), wsID, subID)
	require.NoError(t, err)
	renewed := repo.setPeriods[0]

	// Period start = old end (2025-02-28); end = next occurrence from
	// the 2025-01-31 anchor = 2025-03-31.
	require.Equal(t, "2025-02-28 00:00:00 +0000 UTC", renewed.CurrentPeriodStart.String())
	require.Equal(t, "2025-03-31 00:00:00 +0000 UTC", renewed.CurrentPeriodEnd.String())
	require.False(t, renewed.CancelAtPeriodEnd)
	require.Equal(t, string(subscription.StatusActive), renewed.Status)
}
