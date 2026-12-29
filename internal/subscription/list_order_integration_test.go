//go:build integration

package subscription_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cadence/internal/testsupport"
)

// TestNextRenewalSortUsesManualPeriodEnd: manual subscriptions and auto
// subscriptions are interleaved by the same computed renewal date.
func TestNextRenewalSortUsesManualPeriodEnd(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)

	create := func(name, start string, autoRenew bool) {
		t.Helper()
		status, body := c.Do("POST", s.URL+"/api/v1/subscriptions", map[string]any{
			"name":             name,
			"amount":           "10.00",
			"currency":         "USD",
			"billing_interval": 1,
			"billing_unit":     "month",
			"start_date":       start,
			"auto_renew":       autoRenew,
		}, nil)
		require.Equal(t, 201, status, "create %s: %v", name, body)
	}

	create("Auto early", "2026-09-01", true)
	create("Manual middle", "2026-09-05", false)
	create("Auto late", "2026-09-15", true)

	status, body := c.Do("GET", s.URL+"/api/v1/subscriptions?sort_by=next_renewal_date&page_size=50", nil, nil)
	require.Equal(t, 200, status, "list: %v", body)
	rows := body["subscriptions"].([]any)
	require.Len(t, rows, 3)
	require.Equal(t, []string{"Auto early", "Manual middle", "Auto late"}, []string{
		rows[0].(map[string]any)["name"].(string),
		rows[1].(map[string]any)["name"].(string),
		rows[2].(map[string]any)["name"].(string),
	})
}

// A queued prepaid period moves the effective next renewal past the running
// period. Both auto and manual subscriptions must sort by that same date.
func TestNextRenewalSortUsesPaidThroughDate(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)
	today := time.Now().UTC()

	create := func(name string, start string, autoRenew bool) map[string]any {
		t.Helper()
		status, body := c.Do("POST", s.URL+"/api/v1/subscriptions", map[string]any{
			"name":             name,
			"amount":           "10.00",
			"currency":         "USD",
			"billing_interval": 1,
			"billing_unit":     "month",
			"start_date":       start,
			"auto_renew":       autoRenew,
		}, nil)
		require.Equal(t, 201, status, "create %s: %v", name, body)
		return body["subscription"].(map[string]any)
	}
	date := func(days int) string {
		return today.AddDate(0, 0, days).Format(time.DateOnly)
	}

	create("Prepaid early", date(5), true)
	create("Regular middle", date(20), false)
	create("Regular late", date(40), true)

	status, body := c.Do("GET", s.URL+"/api/v1/subscriptions?q=Prepaid", nil, nil)
	require.Equal(t, 200, status, "find prepaid: %v", body)
	rows := body["subscriptions"].([]any)
	require.Len(t, rows, 1)
	prepaidID := rows[0].(map[string]any)["id"].(string)
	status, body = c.Do("POST", s.URL+"/api/v1/subscriptions/"+prepaidID+"/renew", nil, nil)
	require.Equal(t, 200, status, "renew: %v", body)

	status, body = c.Do("GET", s.URL+"/api/v1/subscriptions?sort_by=next_renewal_date&page_size=50", nil, nil)
	require.Equal(t, 200, status, "list: %v", body)
	rows = body["subscriptions"].([]any)
	require.Len(t, rows, 3)
	require.Equal(t, []string{"Regular middle", "Prepaid early", "Regular late"}, []string{
		rows[0].(map[string]any)["name"].(string),
		rows[1].(map[string]any)["name"].(string),
		rows[2].(map[string]any)["name"].(string),
	})
}

// Paid-through follows anchor-based recurrence: a Jan 31 monthly anchor
// clamped to Feb 28 must still land on Mar 31 after one queued cycle.
func TestPaidThroughDateKeepsMonthEndAnchor(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)

	status, body := c.Do("POST", s.URL+"/api/v1/subscriptions", map[string]any{
		"name": "Month end", "amount": "10.00", "currency": "USD",
		"billing_interval": 1, "billing_unit": "month",
		"start_date": "2099-01-31", "auto_renew": false,
	}, nil)
	require.Equal(t, 201, status, "create: %v", body)
	sub := body["subscription"].(map[string]any)
	require.Contains(t, sub["current_period_end"], "2099-02-28")
	require.Equal(t, sub["current_period_end"], sub["paid_through_date"])

	status, body = c.Do("POST", s.URL+"/api/v1/subscriptions/"+sub["id"].(string)+"/renew", nil, nil)
	require.Equal(t, 200, status, "renew: %v", body)
	renewed := body["subscription"].(map[string]any)
	require.Contains(t, renewed["paid_through_date"], "2099-03-31")
	require.Equal(t, renewed["renewal_period_end"], renewed["paid_through_date"])
}

// Subscriptions that will not renew next sort last, even though they still
// have a coverage end date for history and the detail page.
func TestNextRenewalSortPutsNonRenewingLast(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)
	start := time.Now().UTC().AddDate(0, 0, 5).Format(time.DateOnly)

	create := func(name string) string {
		t.Helper()
		status, body := c.Do("POST", s.URL+"/api/v1/subscriptions", map[string]any{
			"name": name, "amount": "10.00", "currency": "USD",
			"billing_interval": 1, "billing_unit": "month", "start_date": start,
		}, nil)
		require.Equal(t, 201, status, "create %s: %v", name, body)
		return body["subscription"].(map[string]any)["id"].(string)
	}

	create("Active")
	cancelledID := create("Cancelled")
	pausedID := create("Paused")
	status, body := c.Do("POST", s.URL+"/api/v1/subscriptions/"+cancelledID+"/cancel", nil, nil)
	require.Equal(t, 200, status, "cancel: %v", body)
	status, body = c.Do("POST", s.URL+"/api/v1/subscriptions/"+pausedID+"/pause", nil, nil)
	require.Equal(t, 200, status, "pause: %v", body)

	status, body = c.Do("GET", s.URL+"/api/v1/subscriptions?sort_by=next_renewal_date&page_size=50", nil, nil)
	require.Equal(t, 200, status, "list: %v", body)
	rows := body["subscriptions"].([]any)
	require.Len(t, rows, 3)
	require.Equal(t, []string{"Active", "Cancelled", "Paused"}, []string{
		rows[0].(map[string]any)["name"].(string),
		rows[1].(map[string]any)["name"].(string),
		rows[2].(map[string]any)["name"].(string),
	})
}
