//go:build integration

package analytics_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"cadence/internal/testsupport"
)

func setup(t *testing.T) (*testsupport.Server, *testsupport.Client) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)
	return s, c
}

func sub(t *testing.T, c *testsupport.Client, s *testsupport.Server, name, amount, currency, unit, start string, autoRenew bool) string {
	t.Helper()
	body := map[string]any{
		"name": name, "amount": amount, "currency": currency,
		"billing_interval": 1, "billing_unit": unit, "start_date": start,
	}
	if !autoRenew {
		body["auto_renew"] = false
	}
	status, resp := c.Do("POST", s.URL+"/api/v1/subscriptions", body, nil)
	require.Equal(t, 201, status, "create sub: %v", resp)
	return resp["subscription"].(map[string]any)["id"].(string)
}

func pay(t *testing.T, c *testsupport.Client, s *testsupport.Server, subID, amount, paidAt string) string {
	t.Helper()
	status, resp := c.Do("POST", s.URL+"/api/v1/payments", map[string]any{
		"subscription_id": subID, "amount": amount, "currency": "USD", "paid_at": paidAt,
	}, nil)
	require.Equal(t, 201, status, "pay: %v", resp)
	return resp["payment"].(map[string]any)["id"].(string)
}

// TestAnalyticsOverviewSeparation verifies the plan's key discipline:
// ACTUAL comes only from payments; FORECAST only from subscriptions.
func TestAnalyticsOverviewSeparation(t *testing.T) {
	s, c := setup(t)

	// Two live subscriptions: $10/mo auto-renew, $120/yr manual.
	s1 := sub(t, c, s, "Monthly", "10.00", "USD", "month", "2026-10-01", true)
	sub(t, c, s, "Yearly", "120.00", "USD", "year", "2026-10-01", false)
	// A permanent subscription is live but must not enter recurring forecasts.
	status, permanent := c.Do("POST", s.URL+"/api/v1/subscriptions", map[string]any{
		"name": "Lifetime", "amount": "500.00", "currency": "USD",
		"start_date": "2026-10-01", "permanent": true,
	}, nil)
	require.Equal(t, 201, status, "create permanent: %v", permanent)

	// One payment of 289 + a 100 refund.
	pay(t, c, s, s1, "289.00", "2026-10-15")
	p1 := pay(t, c, s, s1, "100.00", "2026-10-01")
	status, resp := c.Do("POST", s.URL+"/api/v1/payments/refunds", map[string]any{
		"parent_payment_id": p1, "amount": "100.00", "paid_at": "2026-10-20",
	}, nil)
	require.Equal(t, 201, status, "refund: %v", resp)

	status, body := c.Do("GET", s.URL+"/api/v1/analytics/overview", nil, nil)
	require.Equal(t, 200, status, "body: %v", body)

	actual := body["actual"].(map[string]any)
	forecast := body["forecast"].(map[string]any)

	// ACTUAL: 289 + 100 - 100 = 289 exactly (refund deducted).
	require.Equal(t, "289.00", actual["total_spent"])

	// The voided/modified subscription PRICE (10, 120) must NOT leak
	// into actual, and payments must NOT leak into forecast.
	byMonth := actual["by_month"].([]any)
	require.NotEmpty(t, byMonth)
	feb := byMonth[0].(map[string]any)
	require.Equal(t, "2026-10", feb["month"])
	require.Equal(t, "289.00", feb["total"])

	// FORECAST monthly cost: 10 (monthly sub) + 10 (120/yr) = 20.
	monthly := forecast["monthly_cost_by_currency"].(map[string]any)
	require.Equal(t, "20.00", monthly["USD"])
	yearly := forecast["yearly_cost_by_currency"].(map[string]any)
	require.Equal(t, "240.00", yearly["USD"])

	// Counts.
	require.Equal(t, 3, int(body["live_subscriptions"].(float64)))

	// Both auto and manual subscriptions contribute; the yearly manual
	// one adds 120 in its renewal month.
	fMonths := forecast["by_month"].([]any)
	require.NotEmpty(t, fMonths)
	manualContributed := false
	for _, raw := range fMonths {
		bucket := raw.(map[string]any)["by_currency"].(map[string]any)
		if bucket["USD"] == "130.00" {
			manualContributed = true
		} else {
			require.Equal(t, "10.00", bucket["USD"])
		}
	}
	require.True(t, manualContributed, "manual yearly subscription must contribute to forecast")
}

// TestAnalyticsEmptyWorkspace: fresh workspace reports clean zeros.
func TestAnalyticsEmptyWorkspace(t *testing.T) {
	s, c := setup(t)

	status, body := c.Do("GET", s.URL+"/api/v1/analytics/overview", nil, nil)
	require.Equal(t, 200, status, "body: %v", body)

	require.Equal(t, "0.00", body["actual"].(map[string]any)["total_spent"])
	require.Equal(t, 0, int(body["live_subscriptions"].(float64)))
	require.Empty(t, body["forecast"].(map[string]any)["monthly_cost_by_currency"].(map[string]any))
}

// TestAnalyticsWorkspaceIsolation: no cross-workspace leakage.
func TestAnalyticsWorkspaceIsolation(t *testing.T) {
	s, alice := setup(t)
	s1 := sub(t, alice, s, "Alice Sub", "50.00", "USD", "month", "2026-10-01", true)
	pay(t, alice, s, s1, "50.00", "2026-10-01")

	bob, _ := testsupport.RegisterUser(t, s)
	status, body := bob.Do("GET", s.URL+"/api/v1/analytics/overview", nil, nil)
	require.Equal(t, 200, status, "body: %v", body)
	require.Equal(t, "0.00", body["actual"].(map[string]any)["total_spent"])
	require.Equal(t, 0, int(body["live_subscriptions"].(float64)))
}
