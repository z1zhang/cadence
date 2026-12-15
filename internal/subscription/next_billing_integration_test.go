//go:build integration

package subscription_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"cadence/internal/testsupport"
)

// TestAdjustNextRenewalDate: the next renewal can be shifted off the anchor
// day (a provider may charge on the 23rd rather than the 20th). The chosen
// date closes the current period and becomes the new anchor, so later
// cycles land on the same day.
func TestAdjustNextRenewalDate(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)

	status, body := c.Do("POST", s.URL+"/api/v1/subscriptions", map[string]any{
		"name": "Netflix", "amount": "15.00", "currency": "USD",
		"billing_interval": 1, "billing_unit": "month", "start_date": "2025-11-20",
	}, nil)
	require.Equal(t, 201, status, "create: %v", body)
	sub := body["subscription"].(map[string]any)
	require.Equal(t, "2025-12-20T00:00:00Z", sub["current_period_end"])
	start := sub["current_period_start"]

	// Shift the renewal to the 23rd.
	status, body = c.Do("PATCH", s.URL+"/api/v1/subscriptions/"+sub["id"].(string), map[string]any{
		"next_billing_date": "2025-12-23",
	}, nil)
	require.Equal(t, 200, status, "adjust: %v", body)
	adjusted := body["subscription"].(map[string]any)
	require.Equal(t, start, adjusted["current_period_start"], "the running period keeps its start")
	require.Equal(t, "2025-12-23T00:00:00Z", adjusted["current_period_end"])
	require.Equal(t, "2025-12-23T00:00:00Z", adjusted["next_billing_date"])

	// The following cycle follows the new anchor: 12-23 + 1 month = 01-23.
	status, body = c.Do("POST", s.URL+"/api/v1/subscriptions/"+sub["id"].(string)+"/renew", nil, nil)
	require.Equal(t, 200, status, "renew: %v", body)
	renewed := body["subscription"].(map[string]any)
	require.Equal(t, "2025-12-23T00:00:00Z", renewed["current_period_start"])
	require.Equal(t, "2026-01-23T00:00:00Z", renewed["current_period_end"])

	// A date on or before the period start is rejected.
	status, body = c.Do("PATCH", s.URL+"/api/v1/subscriptions/"+sub["id"].(string), map[string]any{
		"next_billing_date": "2025-12-01",
	}, nil)
	require.Equal(t, 400, status, "past date: %v", body)
}
