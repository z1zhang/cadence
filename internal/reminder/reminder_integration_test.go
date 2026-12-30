//go:build integration

package reminder_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cadence/internal/reminder"
	"cadence/internal/testsupport"
)

func date(daysFromNow int) string {
	return time.Now().UTC().AddDate(0, 0, daysFromNow).Format("2006-01-02")
}

func monthDate(monthsAgo, daysForward int) string {
	return time.Now().UTC().AddDate(0, -monthsAgo, daysForward).Format("2006-01-02")
}

func createSub(t *testing.T, c *testsupport.Client, s *testsupport.Server, start string) string {
	t.Helper()
	status, body := c.Do("POST", s.URL+"/api/v1/subscriptions", map[string]any{
		"name": "Reminder Test", "amount": "15.00", "currency": "USD",
		"billing_interval": 1, "billing_unit": "month", "start_date": start,
	}, nil)
	require.Equal(t, 201, status, "create failed: %v", body)
	return body["subscription"].(map[string]any)["id"].(string)
}

// TestReminderTickAdvanceAndIdempotency: a subscription whose current
// period has ended advances into the future, and a second tick is a no-op.
func TestReminderTickAdvanceAndIdempotency(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)
	ctx := t.Context()

	// Started 2 months ago: the current period end is 1 month in the past.
	subID := createSub(t, c, s, monthDate(2, 0))

	advanced, _, _, err := reminder.Tick(ctx, s.DB)
	require.NoError(t, err)
	require.GreaterOrEqual(t, advanced, 1)

	status, body := c.Do("GET", s.URL+"/api/v1/subscriptions/"+subID, nil, nil)
	require.Equal(t, 200, status, "body: %v", body)
	sub := body["subscription"].(map[string]any)
	next, err := time.Parse(time.RFC3339, sub["current_period_end"].(string))
	require.NoError(t, err)
	require.True(t, next.After(time.Now().UTC().Add(-24*time.Hour)),
		"current period end must be in the future after advancing, got %v", next)
	require.Equal(t, "active", sub["status"])

	// Second tick: global counts may include other workspaces' data in
	// the shared dev DB — what must hold is that OUR subscription did
	// not move again.
	_, _, _, err = reminder.Tick(ctx, s.DB)
	require.NoError(t, err)
	status, body = c.Do("GET", s.URL+"/api/v1/subscriptions/"+subID, nil, nil)
	require.Equal(t, 200, status)
	require.Equal(t, next.Format(time.RFC3339), body["subscription"].(map[string]any)["current_period_end"])
}

// TestReminderTickExpiresCancelled: a cancelled subscription does not
// advance — its passed period parks it in expired.
func TestReminderTickExpiresCancelled(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)
	ctx := t.Context()

	subID := createSub(t, c, s, monthDate(2, 0))
	status, body := c.Do("POST", s.URL+"/api/v1/subscriptions/"+subID+"/cancel", nil, nil)
	require.Equal(t, 200, status, "cancel failed: %v", body)

	_, expired, _, err := reminder.Tick(ctx, s.DB)
	require.NoError(t, err)
	require.GreaterOrEqual(t, expired, 1)

	status, body = c.Do("GET", s.URL+"/api/v1/subscriptions/"+subID, nil, nil)
	require.Equal(t, 200, status)
	require.Equal(t, "expired", body["subscription"].(map[string]any)["status"])
}

// TestReminderConsumesBilledCoverage: a manual subscription with a future
// cycle bill advances to that billed period at the current period end,
// while remaining a manual subscription.
func TestReminderConsumesBilledCoverage(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)
	ctx := t.Context()

	status, body := c.Do("POST", s.URL+"/api/v1/subscriptions", map[string]any{
		"name": "Prepaid Manual", "amount": "9.99", "currency": "USD",
		"billing_interval": 1, "billing_unit": "month",
		"start_date": monthDate(1, 0), "auto_renew": false,
	}, nil)
	require.Equal(t, 201, status, "create: %v", body)
	sub := body["subscription"].(map[string]any)
	subID := sub["id"].(string)
	currentEnd := sub["current_period_end"].(string)[:10]
	endDate, err := time.Parse(time.DateOnly, currentEnd)
	require.NoError(t, err)
	billedEnd := endDate.AddDate(0, 1, 0).Format(time.DateOnly)

	status, body = c.Do("POST", s.URL+"/api/v1/payments", map[string]any{
		"subscription_id": subID, "amount": "9.99", "currency": "USD",
		"paid_at": date(0), "billing_kind": "cycle",
		"billing_period_start": currentEnd, "billing_period_end": billedEnd,
	}, nil)
	require.Equal(t, 201, status, "future bill: %v", body)

	advanced, _, _, err := reminder.Tick(ctx, s.DB)
	require.NoError(t, err)
	require.GreaterOrEqual(t, advanced, 1)

	status, body = c.Do("GET", s.URL+"/api/v1/subscriptions/"+subID, nil, nil)
	require.Equal(t, 200, status, "get: %v", body)
	after := body["subscription"].(map[string]any)
	require.Equal(t, "active", after["status"])
	require.Contains(t, after["current_period_start"], currentEnd)
	require.Contains(t, after["current_period_end"], billedEnd)
	require.Contains(t, after["paid_through_date"], billedEnd)
}

// TestReminderNotificationsAndReadFlow covers the full notification
// pipeline: set-based creation on tick, idempotency, list with unread
// count, single read, read-all, and rule toggling.
func TestReminderNotificationsAndReadFlow(t *testing.T) {
	s := testsupport.NewServer(t)
	alice, _ := testsupport.RegisterUser(t, s)
	bob, _ := testsupport.RegisterUser(t, s)
	ctx := t.Context()

	// Period ends in 3 days: matches the 30-day and 7-day rules.
	createSub(t, alice, s, monthDate(1, 3))

	_, _, notified, err := reminder.Tick(ctx, s.DB)
	require.NoError(t, err)
	require.GreaterOrEqual(t, notified, 2)

	// Idempotent: a second tick adds nothing FOR THIS WORKSPACE
	// (global counts may include other workspaces' data).
	_, _, _, err = reminder.Tick(ctx, s.DB)
	require.NoError(t, err)

	status, body := alice.Do("GET", s.URL+"/api/v1/notifications", nil, nil)
	require.Equal(t, 200, status, "body: %v", body)
	ns := body["notifications"].([]any)
	require.Len(t, ns, 2, "expected 30d + 7d reminders, got: %v", ns)
	require.EqualValues(t, 2, body["unread"])

	// Bob sees none of Alice's notifications.
	status, body = bob.Do("GET", s.URL+"/api/v1/notifications", nil, nil)
	require.Equal(t, 200, status)
	require.Empty(t, body["notifications"])
	require.EqualValues(t, 0, body["unread"])

	// Single read.
	first := ns[0].(map[string]any)
	status, body = alice.Do("POST", s.URL+"/api/v1/notifications/"+first["id"].(string)+"/read", nil, nil)
	require.Equal(t, 200, status, "body: %v", body)
	status, body = alice.Do("GET", s.URL+"/api/v1/notifications", nil, nil)
	require.EqualValues(t, 1, body["unread"])

	// Read all.
	status, body = alice.Do("POST", s.URL+"/api/v1/notifications/read-all", nil, nil)
	require.Equal(t, 200, status, "body: %v", body)
	status, body = alice.Do("GET", s.URL+"/api/v1/notifications", nil, nil)
	require.EqualValues(t, 0, body["unread"])

	// Rules: defaults present, toggle works.
	status, body = alice.Do("GET", s.URL+"/api/v1/reminder-rules", nil, nil)
	require.Equal(t, 200, status, "body: %v", body)
	rules := body["reminder_rules"].([]any)
	require.Len(t, rules, 4)
	sevenDay := findRule(t, rules, 7)
	status, body = alice.Do("PATCH", s.URL+"/api/v1/reminder-rules/"+sevenDay, map[string]any{"enabled": false}, nil)
	require.Equal(t, 200, status, "body: %v", body)

	// Disabling the 7-day rule: a fresh 3-day-out period of a second
	// subscription produces exactly one new notification (30-day only).
	createSub(t, alice, s, monthDate(1, 3))
	_, _, _, err = reminder.Tick(ctx, s.DB)
	require.NoError(t, err)
	status, body = alice.Do("GET", s.URL+"/api/v1/notifications", nil, nil)
	require.Equal(t, 200, status)
	require.Len(t, body["notifications"].([]any), 3, "2 from the first sub + 1 new (30d only; 7d disabled)")

	// Bob cannot toggle Alice's rules.
	status, body = bob.Do("PATCH", s.URL+"/api/v1/reminder-rules/"+sevenDay, map[string]any{"enabled": true}, nil)
	require.Equal(t, 404, status, "cross-workspace rule toggle: %v", body)
}

func findRule(t *testing.T, rules []any, offset int) string {
	t.Helper()
	for _, raw := range rules {
		r := raw.(map[string]any)
		if r["offset_days"].(float64) == float64(offset) {
			return r["id"].(string)
		}
	}
	t.Fatalf("rule with offset %d not found in %v", offset, rules)
	return ""
}

// TestReminderRegistrationSeedsRules: new workspaces get the four
// default rules.
func TestReminderRegistrationSeedsRules(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)

	status, body := c.Do("GET", s.URL+"/api/v1/reminder-rules", nil, nil)
	require.Equal(t, 200, status, fmt.Sprintf("body: %v", body))
	rules := body["reminder_rules"].([]any)
	offsets := map[float64]bool{}
	for _, raw := range rules {
		offsets[raw.(map[string]any)["offset_days"].(float64)] = true
	}
	for _, want := range []float64{30, 7, 1, 0} {
		require.True(t, offsets[want], "missing default rule offset %v", want)
	}
}
