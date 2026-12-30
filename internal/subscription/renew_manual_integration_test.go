//go:build integration

package subscription_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cadence/internal/testsupport"
)

// Renew prepares the next period without touching the running period. The
// resulting bill makes that period effective and moves paid_through_date.
func TestRenewEarlyExtendsCoverageThroughBill(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)
	today := time.Now().UTC().Format(time.DateOnly)

	status, body := c.Do("POST", s.URL+"/api/v1/subscriptions", map[string]any{
		"name": "Renew Early", "amount": "9.99", "currency": "USD",
		"billing_interval": 1, "billing_unit": "month", "start_date": today,
		"auto_renew": false,
	}, nil)
	require.Equal(t, 201, status, "create: %v", body)
	sub := body["subscription"].(map[string]any)
	id := sub["id"].(string)
	originalStart := sub["current_period_start"]
	originalEnd := sub["current_period_end"]
	require.NotContains(t, sub, "pending_renewals")

	status, body = c.Do("POST", s.URL+"/api/v1/subscriptions/"+id+"/renew", nil, nil)
	require.Equal(t, 200, status, "early renew: %v", body)
	first := body["subscription"].(map[string]any)
	require.Equal(t, originalStart, first["current_period_start"])
	require.Equal(t, originalEnd, first["current_period_end"])
	require.Equal(t, originalEnd, first["renewal_period_start"])
	firstEnd := first["renewal_period_end"]
	require.NotNil(t, firstEnd)
	require.Equal(t, originalEnd, first["paid_through_date"],
		"renewal alone has no coverage change until its bill exists")

	status, body = c.Do("POST", s.URL+"/api/v1/payments", map[string]any{
		"subscription_id": id, "amount": "9.99", "currency": "USD",
		"paid_at": today, "billing_kind": "cycle",
		"billing_period_start": originalEnd.(string)[:10],
		"billing_period_end":   firstEnd.(string)[:10],
	}, nil)
	require.Equal(t, 201, status, "renewal bill: %v", body)

	status, body = c.Do("GET", s.URL+"/api/v1/subscriptions/"+id, nil, nil)
	require.Equal(t, 200, status, "get after bill: %v", body)
	afterBill := body["subscription"].(map[string]any)
	require.Equal(t, firstEnd, afterBill["paid_through_date"])
	require.Equal(t, originalEnd, afterBill["current_period_end"])

	status, body = c.Do("POST", s.URL+"/api/v1/subscriptions/"+id+"/renew", nil, nil)
	require.Equal(t, 200, status, "second renew: %v", body)
	second := body["subscription"].(map[string]any)
	require.Equal(t, firstEnd, second["renewal_period_start"],
		"the next renewal must follow the latest billed coverage")
	require.NotEqual(t, firstEnd, second["renewal_period_end"])
}

// The renewal caller may choose a different next-period range (for example
// when one payment covers more than one standard cycle).
func TestRenewAcceptsCustomNextPeriod(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)
	today := time.Now().UTC().Format(time.DateOnly)

	status, body := c.Do("POST", s.URL+"/api/v1/subscriptions", map[string]any{
		"name": "Custom Renewal", "amount": "12.00", "currency": "USD",
		"billing_interval": 1, "billing_unit": "month", "start_date": today,
		"auto_renew": false,
	}, nil)
	require.Equal(t, 201, status, "create: %v", body)
	sub := body["subscription"].(map[string]any)
	id := sub["id"].(string)
	originalStart := sub["current_period_start"]
	originalEnd := sub["current_period_end"].(string)[:10]
	endDate, err := time.Parse(time.DateOnly, originalEnd)
	require.NoError(t, err)
	customEnd := endDate.AddDate(0, 3, 0).Format(time.DateOnly)

	status, body = c.Do("POST", s.URL+"/api/v1/subscriptions/"+id+"/renew", map[string]any{
		"next_period_start": originalEnd,
		"next_period_end":   customEnd,
	}, nil)
	require.Equal(t, 200, status, "custom renew: %v", body)
	renewed := body["subscription"].(map[string]any)
	require.Contains(t, renewed["renewal_period_start"], originalEnd)
	require.Contains(t, renewed["renewal_period_end"], customEnd)
	require.Equal(t, originalStart, renewed["current_period_start"])
	require.Equal(t, sub["current_period_end"], renewed["current_period_end"])

	status, body = c.Do("POST", s.URL+"/api/v1/payments", map[string]any{
		"subscription_id": id, "amount": "40.00", "currency": "USD",
		"paid_at": today, "billing_kind": "cycle",
		"billing_period_start": originalEnd, "billing_period_end": customEnd,
	}, nil)
	require.Equal(t, 201, status, "custom renewal bill: %v", body)

	status, body = c.Do("GET", s.URL+"/api/v1/subscriptions/"+id, nil, nil)
	require.Equal(t, 200, status, "get: %v", body)
	require.Contains(t, body["subscription"].(map[string]any)["paid_through_date"], customEnd)

	// A custom next period cannot start before coverage already paid up to.
	status, body = c.Do("POST", s.URL+"/api/v1/subscriptions/"+id+"/renew", map[string]any{
		"next_period_start": originalEnd,
		"next_period_end":   originalEnd,
	}, nil)
	require.Equal(t, 400, status, "invalid custom period: %v", body)
}

// A custom multi-cycle bill is authoritative coverage: the next renewal and
// paid-through date move to its end even though it is longer than one
// standard billing cycle.
func TestBillCoverageDrivesNextRenewal(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)
	today := time.Now().UTC()
	todayText := today.Format(time.DateOnly)

	status, body := c.Do("POST", s.URL+"/api/v1/subscriptions", map[string]any{
		"name": "Custom Coverage", "amount": "50.00", "currency": "USD",
		"billing_interval": 1, "billing_unit": "month", "start_date": todayText,
		"auto_renew": false,
	}, nil)
	require.Equal(t, 201, status, "create: %v", body)
	sub := body["subscription"].(map[string]any)
	id := sub["id"].(string)
	originalEnd := sub["current_period_end"].(string)
	customEnd := today.AddDate(0, 4, 0).Format(time.DateOnly)
	require.Greater(t, customEnd, originalEnd[:10])

	status, body = c.Do("POST", s.URL+"/api/v1/payments", map[string]any{
		"subscription_id": id, "amount": "50.00", "currency": "USD",
		"paid_at": todayText, "billing_kind": "cycle",
		"billing_period_start": originalEnd[:10], "billing_period_end": customEnd,
	}, nil)
	require.Equal(t, 201, status, "custom bill: %v", body)

	status, body = c.Do("GET", s.URL+"/api/v1/subscriptions/"+id, nil, nil)
	require.Equal(t, 200, status, "get: %v", body)
	sub = body["subscription"].(map[string]any)
	require.Contains(t, sub["paid_through_date"], customEnd)

	status, body = c.Do("POST", s.URL+"/api/v1/subscriptions/"+id+"/renew", nil, nil)
	require.Equal(t, 200, status, "renew: %v", body)
	renewed := body["subscription"].(map[string]any)
	require.Contains(t, renewed["renewal_period_start"], customEnd)
}

// TestRenewKeepsManualSubscriptionsManual: renewing an overdue manual
// subscription advances its running period but keeps auto_renew false.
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
	require.Equal(t, "2026-09-01T00:00:00Z", sub["current_period_end"])

	status, body = c.Do("POST", s.URL+"/api/v1/subscriptions/"+sub["id"].(string)+"/renew", nil, nil)
	require.Equal(t, 200, status, "renew: %v", body)
	renewed := body["subscription"].(map[string]any)
	require.Equal(t, "2026-09-01T00:00:00Z", renewed["current_period_start"])
	require.Equal(t, "2026-10-01T00:00:00Z", renewed["current_period_end"])
	require.Equal(t, false, renewed["auto_renew"], "renewal must not make it auto-renewing")
	require.Equal(t, "active", renewed["status"])

	status, body = c.Do("POST", s.URL+"/api/v1/subscriptions", map[string]any{
		"name": "Auto", "amount": "9.99", "currency": "USD",
		"billing_interval": 1, "billing_unit": "month", "start_date": "2026-08-01",
	}, nil)
	require.Equal(t, 201, status)
	auto := body["subscription"].(map[string]any)
	require.Equal(t, true, auto["auto_renew"])
	require.NotNil(t, auto["paid_through_date"])
}
