//go:build integration

package subscription_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cadence/internal/testsupport"
)

// TestRenewEarlyQueuesPendingPeriods ensures an early renewal leaves the
// current period and its progress untouched while queueing the paid-ahead
// periods for later.
func TestRenewEarlyQueuesPendingPeriods(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)
	today := time.Now().UTC().Format("2006-01-02")

	status, body := c.Do("POST", s.URL+"/api/v1/subscriptions", map[string]any{
		"name": "Renew Early", "amount": "9.99", "currency": "USD",
		"billing_interval": 1, "billing_unit": "month", "start_date": today,
		"auto_renew": false,
	}, nil)
	require.Equal(t, 201, status, "create: %v", body)
	sub := body["subscription"].(map[string]any)
	originalStart := sub["current_period_start"]
	originalEnd := sub["current_period_end"]

	status, body = c.Do("POST", s.URL+"/api/v1/subscriptions/"+sub["id"].(string)+"/renew", nil, nil)
	require.Equal(t, 200, status, "early renew: %v", body)
	first := body["subscription"].(map[string]any)
	require.Equal(t, "1", fmt.Sprint(first["pending_renewals"]))
	require.Equal(t, originalStart, first["current_period_start"])
	require.Equal(t, originalEnd, first["current_period_end"])
	require.Nil(t, first["next_billing_date"])
	require.Equal(t, originalEnd, first["renewal_period_start"])
	firstPendingEnd := first["renewal_period_end"]
	require.NotNil(t, firstPendingEnd)

	status, body = c.Do("POST", s.URL+"/api/v1/subscriptions/"+sub["id"].(string)+"/renew", nil, nil)
	require.Equal(t, 200, status, "second early renew: %v", body)
	second := body["subscription"].(map[string]any)
	require.Equal(t, "2", fmt.Sprint(second["pending_renewals"]))
	require.Equal(t, originalStart, second["current_period_start"])
	require.Equal(t, originalEnd, second["current_period_end"])
	require.Equal(t, firstPendingEnd, second["renewal_period_start"])
}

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
