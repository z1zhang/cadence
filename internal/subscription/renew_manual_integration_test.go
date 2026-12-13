//go:build integration

package subscription_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"cadence/internal/testsupport"
)

// TestRenewKeepsManualSubscriptionsManual: renewing a manual-renew
// subscription moves the period forward but must not hand it a
// next_billing_date (the worker would then auto-advance it forever and it
// would never expire for the user to decide).
func TestRenewKeepsManualSubscriptionsManual(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)

	status, body := c.Do("POST", s.URL+"/api/v1/subscriptions", map[string]any{
		"name": "Manual VPN", "amount": "9.99", "currency": "USD",
		"billing_interval": 1, "billing_unit": "month", "start_date": "2026-08-01",
		"auto_renew": false,
	}, nil)
	require.Equal(t, 201, status, "create: %v", body)
	sub := body["subscription"].(map[string]any)
	require.Nil(t, sub["next_billing_date"], "manual subs have no next billing date")
	require.Equal(t, "2026-09-01T00:00:00Z", sub["current_period_end"])

	status, body = c.Do("POST", s.URL+"/api/v1/subscriptions/"+sub["id"].(string)+"/renew", nil, nil)
	require.Equal(t, 200, status, "renew: %v", body)
	renewed := body["subscription"].(map[string]any)
	require.Equal(t, "2026-09-01T00:00:00Z", renewed["current_period_start"])
	require.Equal(t, "2026-10-01T00:00:00Z", renewed["current_period_end"])
	require.Nil(t, renewed["next_billing_date"], "renewal must not make it auto-renewing")
	require.Equal(t, "active", renewed["status"])

	// An auto-renewing subscription still gets one.
	status, body = c.Do("POST", s.URL+"/api/v1/subscriptions", map[string]any{
		"name": "Auto", "amount": "9.99", "currency": "USD",
		"billing_interval": 1, "billing_unit": "month", "start_date": "2026-08-01",
	}, nil)
	require.Equal(t, 201, status)
	auto := body["subscription"].(map[string]any)
	require.NotNil(t, auto["next_billing_date"])
}
