//go:build integration

package subscription_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"subtrack/internal/testsupport"
)

func validCreate(name, start string, interval int, unit, amount, currency string) map[string]any {
	return map[string]any{
		"name":             name,
		"amount":           amount,
		"currency":         currency,
		"billing_interval": interval,
		"billing_unit":     unit,
		"start_date":       start,
	}
}

func mustCreate(t *testing.T, c *testsupport.Client, s *testsupport.Server, body map[string]any) map[string]any {
	t.Helper()
	status, resp := c.Do("POST", s.URL+"/api/v1/subscriptions", body, nil)
	require.Equal(t, 201, status, "create failed: %v", resp)
	return resp["subscription"].(map[string]any)
}

// TestSubscriptionCreatePeriods verifies the billing periods derived on
// creation via the recurrence rules (plan §4.3).
func TestSubscriptionCreatePeriods(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)

	// Monthly from Jan 31: period end clamps to Feb 28 (2025, non-leap)
	// and the NEXT renew lands on Mar 31 — anchor never drifts.
	sub := mustCreate(t, c, s, validCreate("JetBrains", "2025-01-31", 1, "month", "289.00", "USD"))
	require.Equal(t, "active", sub["status"])
	require.Equal(t, "289", sub["amount"])
	require.Contains(t, sub["current_period_start"], "2025-01-31")
	require.Contains(t, sub["current_period_end"], "2025-02-28")
	require.Contains(t, sub["next_billing_date"], "2025-02-28")

	// Renew: next period Feb 28 -> Mar 31 (anchor restored, not Mar 28).
	id := sub["id"].(string)
	status, resp := c.Do("POST", s.URL+"/api/v1/subscriptions/"+id+"/renew", nil, nil)
	require.Equal(t, 200, status, "renew: %v", resp)
	sub = resp["subscription"].(map[string]any)
	require.Contains(t, sub["current_period_start"], "2025-02-28")
	require.Contains(t, sub["current_period_end"], "2025-03-31")
	require.Contains(t, sub["next_billing_date"], "2025-03-31")

	// Yearly from Feb 29 (leap): next Feb 28.
	sub = mustCreate(t, c, s, validCreate("Leap Year Host", "2024-02-29", 1, "year", "120.00", "EUR"))
	require.Contains(t, sub["current_period_end"], "2025-02-28")

	// Trial start when trial_end is set.
	sub = mustCreate(t, c, s, func() map[string]any {
		body := validCreate("Trial SaaS", "2025-06-01", 1, "month", "9.99", "USD")
		body["trial_end"] = "2025-06-15"
		return body
	}())
	require.Equal(t, "trial", sub["status"])
	require.Contains(t, sub["trial_end"], "2025-06-15")

	// No auto-renew: no next billing date.
	sub = mustCreate(t, c, s, func() map[string]any {
		body := validCreate("Manual Renewal", "2025-06-01", 1, "month", "5.00", "USD")
		body["auto_renew"] = false
		return body
	}())
	require.Nil(t, sub["next_billing_date"])
}

// TestSubscriptionStatusTransitions covers pause/resume/cancel/archive.
func TestSubscriptionStatusTransitions(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)

	sub := mustCreate(t, c, s, validCreate("Figma", "2025-01-15", 1, "month", "15.00", "USD"))
	id := sub["id"].(string)

	// Pause.
	status, resp := c.Do("POST", s.URL+"/api/v1/subscriptions/"+id+"/pause", nil, nil)
	require.Equal(t, 200, status, "pause: %v", resp)
	require.Equal(t, "paused", resp["subscription"].(map[string]any)["status"])

	// Pausing again -> conflict.
	status, resp = c.Do("POST", s.URL+"/api/v1/subscriptions/"+id+"/pause", nil, nil)
	require.Equal(t, 409, status, "double pause: %v", resp)

	// Resume.
	status, resp = c.Do("POST", s.URL+"/api/v1/subscriptions/"+id+"/resume", nil, nil)
	require.Equal(t, 200, status, "resume: %v", resp)
	require.Equal(t, "active", resp["subscription"].(map[string]any)["status"])

	// Cancel keeps the paid period (plan §4.2).
	status, resp = c.Do("POST", s.URL+"/api/v1/subscriptions/"+id+"/cancel", nil, nil)
	require.Equal(t, 200, status, "cancel: %v", resp)
	cancelled := resp["subscription"].(map[string]any)
	require.Equal(t, "active", cancelled["status"])
	require.Equal(t, true, cancelled["cancel_at_period_end"])
	require.NotNil(t, cancelled["current_period_end"])

	// Archive (soft delete).
	status, resp = c.Do("DELETE", s.URL+"/api/v1/subscriptions/"+id, nil, nil)
	require.Equal(t, 200, status, "archive: %v", resp)

	// Gone from list and detail.
	status, resp = c.Do("GET", s.URL+"/api/v1/subscriptions/"+id, nil, nil)
	require.Equal(t, 404, status, "archived detail: %v", resp)
	status, resp = c.Do("GET", s.URL+"/api/v1/subscriptions", nil, nil)
	require.Equal(t, 200, status)
	for _, raw := range resp["subscriptions"].([]any) {
		require.NotEqual(t, id, raw.(map[string]any)["id"], "archived subscription still listed")
	}
}

// TestSubscriptionUpdateAndManualDateReset covers PATCH semantics and
// the v1.1 manual next-billing-date rule (anchor reset).
func TestSubscriptionUpdateAndManualDateReset(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)

	sub := mustCreate(t, c, s, validCreate("AWS", "2025-01-31", 1, "month", "10.50", "USD"))
	id := sub["id"].(string)

	// PATCH name only: everything else preserved.
	status, resp := c.Do("PATCH", s.URL+"/api/v1/subscriptions/"+id,
		map[string]any{"name": "AWS Production"}, nil)
	require.Equal(t, 200, status, "patch: %v", resp)
	patched := resp["subscription"].(map[string]any)
	require.Equal(t, "AWS Production", patched["name"])
	require.Equal(t, "10.5", patched["amount"])
	require.Contains(t, patched["current_period_end"], "2025-02-28")

	// Cycle change recomputes periods.
	status, resp = c.Do("PATCH", s.URL+"/api/v1/subscriptions/"+id,
		map[string]any{"billing_interval": 3}, nil)
	require.Equal(t, 200, status, "cycle change: %v", resp)
	patched = resp["subscription"].(map[string]any)
	require.Contains(t, patched["current_period_end"], "2025-04-30", "Jan 31 + 3 months clamps to Apr 30")

	// Manual next-billing-date reset: chosen day becomes the new period
	// start AND anchor (2025-03-01, then + 3 months = Jun 1).
	status, resp = c.Do("PATCH", s.URL+"/api/v1/subscriptions/"+id,
		map[string]any{"next_billing_date": "2025-03-01"}, nil)
	require.Equal(t, 200, status, "manual date: %v", resp)
	patched = resp["subscription"].(map[string]any)
	require.Contains(t, patched["current_period_start"], "2025-03-01")
	require.Contains(t, patched["current_period_end"], "2025-06-01")
	require.Contains(t, patched["anchor_date"], "2025-03-01")

	// Invalid inputs.
	status, resp = c.Do("POST", s.URL+"/api/v1/subscriptions",
		validCreate("Bad", "2025-01-01", 0, "month", "1.00", "USD"), nil)
	require.Equal(t, 400, status, "interval 0: %v", resp)

	status, resp = c.Do("POST", s.URL+"/api/v1/subscriptions",
		validCreate("Bad", "2025-01-01", 1, "fortnight", "1.00", "USD"), nil)
	require.Equal(t, 400, status, "bad unit: %v", resp)

	status, resp = c.Do("POST", s.URL+"/api/v1/subscriptions",
		validCreate("Bad", "2025-01-01", 1, "month", "1.00", "dollars"), nil)
	require.Equal(t, 400, status, "bad currency: %v", resp)

	status, resp = c.Do("PATCH", s.URL+"/api/v1/subscriptions/"+id,
		map[string]any{"amount": "12.34.56"}, nil)
	require.Equal(t, 400, status, "bad amount: %v", resp)

	status, resp = c.Do("PATCH", s.URL+"/api/v1/subscriptions/"+id,
		map[string]any{"website_url": "ftp://nope.example"}, nil)
	require.Equal(t, 400, status, "non-http url: %v", resp)
}

// TestSubscriptionListFilterSortPaginate covers §8.8 list conventions.
func TestSubscriptionListFilterSortPaginate(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)

	mustCreate(t, c, s, validCreate("A First", "2025-01-01", 1, "month", "30.00", "USD"))
	mustCreate(t, c, s, validCreate("B Second", "2025-02-01", 1, "year", "120.00", "USD"))
	mustCreate(t, c, s, validCreate("C Third", "2025-03-01", 1, "month", "10.00", "USD"))

	// Page size 2, page 1.
	status, resp := c.Do("GET", s.URL+"/api/v1/subscriptions?page=1&page_size=2&sort_by=amount", nil, nil)
	require.Equal(t, 200, status)
	require.Equal(t, 3, int(resp["total"].(float64)))
	require.Len(t, resp["subscriptions"].([]any), 2)
	first := resp["subscriptions"].([]any)[0].(map[string]any)
	require.Equal(t, "C Third", first["name"], "cheapest first")

	// Status filter.
	status, resp = c.Do("GET", s.URL+"/api/v1/subscriptions?status=paused", nil, nil)
	require.Equal(t, 200, status)
	require.Equal(t, 0, int(resp["total"].(float64)))

	// Bad filter.
	status, resp = c.Do("GET", s.URL+"/api/v1/subscriptions?status=zzz", nil, nil)
	require.Equal(t, 400, status, "bad status: %v", resp)
}

// TestSubscriptionWorkspaceIsolation: B never touches A's subscription.
func TestSubscriptionWorkspaceIsolation(t *testing.T) {
	s := testsupport.NewServer(t)
	alice, _ := testsupport.RegisterUser(t, s)
	bob, _ := testsupport.RegisterUser(t, s)

	sub := mustCreate(t, alice, s, validCreate("Alice's AWS", "2025-01-01", 1, "month", "10.00", "USD"))
	id := sub["id"].(string)

	status, resp := bob.Do("GET", s.URL+"/api/v1/subscriptions/"+id, nil, nil)
	require.Equal(t, 404, status, "foreign GET: %v", resp)

	status, resp = bob.Do("PATCH", s.URL+"/api/v1/subscriptions/"+id, map[string]any{"name": "Hacked"}, nil)
	require.Equal(t, 404, status, "foreign PATCH: %v", resp)

	status, resp = bob.Do("DELETE", s.URL+"/api/v1/subscriptions/"+id, nil, nil)
	require.Equal(t, 404, status, "foreign DELETE: %v", resp)

	status, resp = bob.Do("POST", s.URL+"/api/v1/subscriptions/"+id+"/renew", nil, nil)
	require.Equal(t, 404, status, "foreign renew: %v", resp)

	// Bob's list is empty.
	status, resp = bob.Do("GET", s.URL+"/api/v1/subscriptions", nil, nil)
	require.Equal(t, 200, status)
	require.Equal(t, 0, int(resp["total"].(float64)))

	// Alice's subscription is intact.
	status, resp = alice.Do("GET", s.URL+"/api/v1/subscriptions/"+id, nil, nil)
	require.Equal(t, 200, status)
	require.Equal(t, "Alice's AWS", resp["subscription"].(map[string]any)["name"])
}

// TestSubscriptionUnknownCurrencyRejected: a syntactically valid but
// unknown ISO 4217 code (typo like CYN) must not enter the workspace —
// it would poison every per-currency aggregate downstream.
func TestSubscriptionUnknownCurrencyRejected(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)

	status, body := c.Do("POST", s.URL+"/api/v1/subscriptions",
		validCreate("Typo", "2025-01-31", 1, "month", "10.00", "CYN"), nil)
	require.Equal(t, 400, status, "unknown currency accepted: %v", body)

	// Same via PATCH on an existing subscription.
	sub := mustCreate(t, c, s, validCreate("OK", "2025-01-31", 1, "month", "10.00", "CNY"))
	status, body = c.Do("PATCH", s.URL+"/api/v1/subscriptions/"+sub["id"].(string),
		map[string]any{"currency": "CYN"}, nil)
	require.Equal(t, 400, status, "unknown currency accepted on patch: %v", body)

	// Known codes still pass.
	sub2 := mustCreate(t, c, s, validCreate("OK2", "2025-01-31", 1, "month", "10.00", "CNY"))
	require.Equal(t, "CNY", sub2["currency"])
}
