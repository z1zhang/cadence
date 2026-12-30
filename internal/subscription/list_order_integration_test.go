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

// Billed coverage moves the effective next renewal past the running period;
// sorting must use that same bill-driven date.
func TestNextRenewalSortUsesBilledCoverage(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)

	create := func(name, start string) string {
		t.Helper()
		status, body := c.Do("POST", s.URL+"/api/v1/subscriptions", map[string]any{
			"name":             name,
			"amount":           "10.00",
			"currency":         "USD",
			"billing_interval": 1,
			"billing_unit":     "month",
			"start_date":       start,
			"auto_renew":       false,
		}, nil)
		require.Equal(t, 201, status, "create %s: %v", name, body)
		return body["subscription"].(map[string]any)["id"].(string)
	}
	bill := func(subID, start, end string) {
		t.Helper()
		status, body := c.Do("POST", s.URL+"/api/v1/payments", map[string]any{
			"subscription_id": subID, "amount": "10.00", "currency": "USD",
			"paid_at": "2099-01-01", "billing_kind": "cycle",
			"billing_period_start": start, "billing_period_end": end,
		}, nil)
		require.Equal(t, 201, status, "bill %s: %v", subID, body)
	}

	farID := create("Billed far", "2099-01-01")
	middleID := create("Billed middle", "2099-01-10")
	create("Unbilled", "2099-01-20")
	bill(farID, "2099-02-01", "2099-06-01")
	bill(middleID, "2099-02-10", "2099-04-01")

	status, body := c.Do("GET", s.URL+"/api/v1/subscriptions?sort_by=next_renewal_date&page_size=50", nil, nil)
	require.Equal(t, 200, status, "list: %v", body)
	rows := body["subscriptions"].([]any)
	require.Len(t, rows, 3)
	require.Equal(t, []string{"Unbilled", "Billed middle", "Billed far"}, []string{
		rows[0].(map[string]any)["name"].(string),
		rows[1].(map[string]any)["name"].(string),
		rows[2].(map[string]any)["name"].(string),
	})
	require.Contains(t, rows[0].(map[string]any)["paid_through_date"], "2099-02-20")
	require.Contains(t, rows[1].(map[string]any)["paid_through_date"], "2099-04-01")
	require.Contains(t, rows[2].(map[string]any)["paid_through_date"], "2099-06-01")
}

// Renewal booking keeps anchor-based recurrence: a Jan 31 monthly anchor
// clamped to Feb 28 still lands on Mar 31, and that bill moves paid-through.
func TestRenewalPeriodKeepsMonthEndAnchor(t *testing.T) {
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
	require.Equal(t, sub["current_period_end"], renewed["paid_through_date"],
		"booking alone leaves coverage unchanged until its bill exists")
	require.Contains(t, renewed["renewal_period_start"], "2099-02-28")
	require.Contains(t, renewed["renewal_period_end"], "2099-03-31")

	status, body = c.Do("POST", s.URL+"/api/v1/payments", map[string]any{
		"subscription_id": sub["id"], "amount": "10.00", "currency": "USD",
		"paid_at": "2099-02-28", "billing_kind": "cycle",
		"billing_period_start": "2099-02-28", "billing_period_end": "2099-03-31",
	}, nil)
	require.Equal(t, 201, status, "renewal bill: %v", body)
	status, body = c.Do("GET", s.URL+"/api/v1/subscriptions/"+sub["id"].(string), nil, nil)
	require.Equal(t, 200, status, "get after bill: %v", body)
	afterBill := body["subscription"].(map[string]any)
	require.Contains(t, afterBill["paid_through_date"], "2099-03-31")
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
