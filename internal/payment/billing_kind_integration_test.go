//go:build integration

package payment_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"cadence/internal/testsupport"
)

// TestBillingKindsAndCycleRules covers the billing-classification rules:
// normal cycles may touch or leave gaps but never partially overlap;
// plan-change adjustments attach to an existing cycle and carry their own
// service period; one-time charges have no billing period.
func TestBillingKindsAndCycleRules(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)

	status, body := c.Do("POST", s.URL+"/api/v1/subscriptions", map[string]any{
		"name":             "Billing Kind Sub",
		"amount":           "10.00",
		"currency":         "USD",
		"billing_interval": 1,
		"billing_unit":     "month",
		"start_date":       "2026-01-01",
	}, nil)
	require.Equal(t, 201, status, "create subscription: %v", body)
	subID := body["subscription"].(map[string]any)["id"].(string)

	charge := func(extra map[string]any) (int, map[string]any) {
		t.Helper()
		payload := map[string]any{
			"subscription_id": subID,
			"amount":          "10.00",
			"currency":        "USD",
			"paid_at":         "2026-01-01",
		}
		for k, v := range extra {
			payload[k] = v
		}
		return c.Do("POST", s.URL+"/api/v1/payments", payload, nil)
	}

	// A normal cycle and a second bill for the same cycle are allowed.
	status, body = charge(map[string]any{
		"billing_kind":         "cycle",
		"billing_period_start": "2026-01-01",
		"billing_period_end":   "2026-02-01",
	})
	require.Equal(t, 201, status, "first cycle: %v", body)
	require.Equal(t, "cycle", body["payment"].(map[string]any)["billing_kind"])
	status, body = charge(map[string]any{
		"billing_kind":         "cycle",
		"billing_period_start": "2026-01-01",
		"billing_period_end":   "2026-02-01",
		"amount":               "5.00",
	})
	require.Equal(t, 201, status, "duplicate cycle charge: %v", body)

	// A partially overlapping normal cycle is rejected.
	status, body = charge(map[string]any{
		"billing_kind":         "cycle",
		"billing_period_start": "2026-01-15",
		"billing_period_end":   "2026-02-15",
	})
	require.Equal(t, 409, status, "overlapping cycle: %v", body)

	// A gap after the cycle is allowed.
	status, body = charge(map[string]any{
		"billing_kind":         "cycle",
		"billing_period_start": "2026-03-01",
		"billing_period_end":   "2026-04-01",
	})
	require.Equal(t, 201, status, "cycle after gap: %v", body)

	// A plan-change adjustment reuses the base cycle and carries the
	// actual changed segment.
	status, body = charge(map[string]any{
		"billing_kind":         "adjustment",
		"billing_period_start": "2026-01-01",
		"billing_period_end":   "2026-02-01",
		"service_period_start": "2026-01-15",
		"service_period_end":   "2026-02-01",
		"amount":               "4.00",
	})
	require.Equal(t, 201, status, "plan-change adjustment: %v", body)
	adjustment := body["payment"].(map[string]any)
	require.Equal(t, "adjustment", adjustment["billing_kind"])
	require.Equal(t, "2026-01-15T00:00:00Z", adjustment["service_period_start"])
	require.Equal(t, "2026-02-01T00:00:00Z", adjustment["service_period_end"])

	// The service period must stay inside the selected cycle.
	status, body = charge(map[string]any{
		"billing_kind":         "adjustment",
		"billing_period_start": "2026-01-01",
		"billing_period_end":   "2026-02-01",
		"service_period_start": "2025-12-31",
		"service_period_end":   "2026-01-15",
	})
	require.Equal(t, 400, status, "service outside cycle: %v", body)

	// The base cycle must already exist or be the current subscription period.
	status, body = charge(map[string]any{
		"billing_kind":         "adjustment",
		"billing_period_start": "2026-05-01",
		"billing_period_end":   "2026-06-01",
		"service_period_start": "2026-05-10",
		"service_period_end":   "2026-05-20",
	})
	require.Equal(t, 400, status, "adjustment without base cycle: %v", body)

	// A refund of an adjustment inherits both its kind and service period.
	status, body = c.Do("POST", s.URL+"/api/v1/payments/refunds", map[string]any{
		"parent_payment_id": adjustment["id"],
		"amount":            "1.00",
		"paid_at":           "2026-01-20",
	}, nil)
	require.Equal(t, 201, status, "adjustment refund: %v", body)
	refund := body["payment"].(map[string]any)
	require.Equal(t, "adjustment", refund["billing_kind"])
	require.Equal(t, adjustment["service_period_start"], refund["service_period_start"])
	require.Equal(t, adjustment["service_period_end"], refund["service_period_end"])

	// One-time charges have no billing period.
	status, body = charge(map[string]any{
		"billing_kind": "one_time",
	})
	require.Equal(t, 201, status, "one-time charge: %v", body)
	oneTime := body["payment"].(map[string]any)
	require.Equal(t, "one_time", oneTime["billing_kind"])
	require.Nil(t, oneTime["billing_period_start"])
	require.Nil(t, oneTime["billing_period_end"])

	// One-time charges cannot carry a billing period.
	status, body = charge(map[string]any{
		"billing_kind":         "one_time",
		"billing_period_start": "2026-03-01",
		"billing_period_end":   "2026-04-01",
	})
	require.Equal(t, 400, status, "one-time with period: %v", body)

	// Reclassifying a charge to an adjustment keeps it attached to a base cycle.
	status, body = c.Do("PATCH", s.URL+"/api/v1/payments/"+oneTime["id"].(string), map[string]any{
		"billing_kind":         "adjustment",
		"billing_period_start": "2026-01-01",
		"billing_period_end":   "2026-02-01",
		"service_period_start": "2026-01-10",
		"service_period_end":   "2026-02-01",
	}, nil)
	require.Equal(t, 200, status, "reclassify to adjustment: %v", body)
	updated := body["payment"].(map[string]any)
	require.Equal(t, "adjustment", updated["billing_kind"])
	require.Equal(t, "2026-02-01T00:00:00Z", updated["billing_period_end"])
	require.Equal(t, "2026-01-10T00:00:00Z", updated["service_period_start"])
}
