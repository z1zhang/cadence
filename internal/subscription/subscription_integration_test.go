//go:build integration

package subscription_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cadence/internal/testsupport"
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

// TestPermanentSubscriptionLifecycle verifies the lifetime/one-off mode:
// no cycle, no period, no renewal reminders, and no recurring-forecast
// monthly/yearly amounts. It can be toggled back to a recurring type.
func TestPermanentSubscriptionLifecycle(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)
	start := time.Now().UTC().Format(time.DateOnly)

	status, resp := c.Do("POST", s.URL+"/api/v1/subscriptions", map[string]any{
		"name": "Lifetime App", "amount": "199.00", "currency": "USD",
		"start_date": start, "permanent": true, "auto_renew": true,
	}, nil)
	require.Equal(t, 201, status, "create permanent: %v", resp)
	sub := resp["subscription"].(map[string]any)
	require.Equal(t, true, sub["permanent"])
	require.Equal(t, false, sub["auto_renew"])
	require.Nil(t, sub["current_period_end"])
	require.Nil(t, sub["next_billing_date"])
	require.Nil(t, sub["paid_through_date"])
	require.Equal(t, "0.00", sub["monthly_amount"])
	require.Equal(t, "0.00", sub["yearly_amount"])
	id := sub["id"].(string)

	for _, action := range []string{"renew", "pause", "cancel"} {
		status, resp = c.Do("POST", s.URL+"/api/v1/subscriptions/"+id+"/"+action, nil, nil)
		require.Equal(t, 409, status, "%s on permanent: %v", action, resp)
	}

	// Switching back to a recurring subscription recomputes a period.
	status, resp = c.Do("PATCH", s.URL+"/api/v1/subscriptions/"+id, map[string]any{
		"permanent": false, "billing_interval": 1, "billing_unit": "month", "auto_renew": true,
	}, nil)
	require.Equal(t, 200, status, "switch to recurring: %v", resp)
	sub = resp["subscription"].(map[string]any)
	require.Equal(t, false, sub["permanent"])
	require.NotNil(t, sub["current_period_end"])
	require.NotNil(t, sub["next_billing_date"])
	require.NotEqual(t, "0.00", sub["monthly_amount"])

	// And back to permanent clears the period again.
	status, resp = c.Do("PATCH", s.URL+"/api/v1/subscriptions/"+id, map[string]any{
		"permanent": true,
	}, nil)
	require.Equal(t, 200, status, "switch to permanent: %v", resp)
	sub = resp["subscription"].(map[string]any)
	require.Equal(t, true, sub["permanent"])
	require.Nil(t, sub["current_period_end"])
	require.Nil(t, sub["next_billing_date"])
}

// TestSubscriptionStatusTransitions covers pause/resume/cancel/archive.
func TestSubscriptionStatusTransitions(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)

	// Anchor to today: the reminder worker's global tick (another
	// integration package) expires any live subscription whose period
	// ended, so a 2025-dated fixture would be expired mid-test.
	start := time.Now().UTC().Format(time.DateOnly)
	sub := mustCreate(t, c, s, validCreate("Figma", start, 1, "month", "15.00", "USD"))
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

	// Undo the scheduled cancellation while the paid period is running.
	status, resp = c.Do("POST", s.URL+"/api/v1/subscriptions/"+id+"/uncancel", nil, nil)
	require.Equal(t, 200, status, "uncancel: %v", resp)
	undone := resp["subscription"].(map[string]any)
	require.Equal(t, false, undone["cancel_at_period_end"])
	require.Equal(t, "active", undone["status"])

	// Undoing when nothing is scheduled -> conflict.
	status, resp = c.Do("POST", s.URL+"/api/v1/subscriptions/"+id+"/uncancel", nil, nil)
	require.Equal(t, 409, status, "double uncancel: %v", resp)

	// Archive is a business state (cancelled), not a delete.
	status, resp = c.Do("POST", s.URL+"/api/v1/subscriptions/"+id+"/archive", nil, nil)
	require.Equal(t, 200, status, "archive: %v", resp)
	require.Equal(t, "cancelled", resp["subscription"].(map[string]any)["status"])

	// A live row so include_archived proves it unions the live and archive sets.
	mustCreate(t, c, s, validCreate("Live One", start, 1, "month", "8.00", "USD"))

	// Hidden from the default list, visible in the archive view.
	status, resp = c.Do("GET", s.URL+"/api/v1/subscriptions", nil, nil)
	require.Equal(t, 200, status, "list: %v", resp)
	for _, raw := range resp["subscriptions"].([]any) {
		require.NotEqual(t, id, raw.(map[string]any)["id"], "archived subscription still in the default list")
	}
	status, resp = c.Do("GET", s.URL+"/api/v1/subscriptions?archived=true", nil, nil)
	require.Equal(t, 200, status, "archived list: %v", resp)
	found := false
	for _, raw := range resp["subscriptions"].([]any) {
		if raw.(map[string]any)["id"] == id {
			found = true
		}
	}
	require.True(t, found, "archived subscription missing from the archive view")

	status, resp = c.Do("GET", s.URL+"/api/v1/subscriptions?include_archived=true", nil, nil)
	require.Equal(t, 200, status, "include archived list: %v", resp)
	require.Len(t, resp["subscriptions"].([]any), 2, "include_archived unions live and archived")
	require.Equal(t, 2, int(resp["total"].(float64)))

	status, resp = c.Do("GET", s.URL+"/api/v1/subscriptions/"+id+"?archived=true", nil, nil)
	require.Equal(t, 200, status, "archived detail: %v", resp)
	require.Equal(t, "cancelled", resp["subscription"].(map[string]any)["status"])

	// Archiving twice -> conflict.
	status, resp = c.Do("POST", s.URL+"/api/v1/subscriptions/"+id+"/archive", nil, nil)
	require.Equal(t, 409, status, "double archive: %v", resp)

	// Restore puts it back into the live list.
	status, resp = c.Do("POST", s.URL+"/api/v1/subscriptions/"+id+"/restore", nil, nil)
	require.Equal(t, 200, status, "restore: %v", resp)
	require.Equal(t, "active", resp["subscription"].(map[string]any)["status"])
	status, resp = c.Do("GET", s.URL+"/api/v1/subscriptions/"+id, nil, nil)
	require.Equal(t, 200, status, "restored detail: %v", resp)

	// Delete is a hard delete: the row is gone and cannot be restored.
	status, resp = c.Do("DELETE", s.URL+"/api/v1/subscriptions/"+id, nil, nil)
	require.Equal(t, 200, status, "delete: %v", resp)
	status, resp = c.Do("POST", s.URL+"/api/v1/subscriptions/"+id+"/restore", nil, nil)
	require.Equal(t, 404, status, "restore after delete: %v", resp)
	status, resp = c.Do("GET", s.URL+"/api/v1/subscriptions/"+id, nil, nil)
	require.Equal(t, 404, status, "deleted detail: %v", resp)
	status, resp = c.Do("GET", s.URL+"/api/v1/subscriptions/"+id+"?archived=true", nil, nil)
	require.Equal(t, 404, status, "deleted archived detail: %v", resp)
	status, resp = c.Do("GET", s.URL+"/api/v1/subscriptions?archived=true", nil, nil)
	require.Equal(t, 200, status, "archived list after delete: %v", resp)
	for _, raw := range resp["subscriptions"].([]any) {
		require.NotEqual(t, id, raw.(map[string]any)["id"], "deleted subscription still in the archive view")
	}
	status, resp = c.Do("GET", s.URL+"/api/v1/subscriptions?include_archived=true", nil, nil)
	require.Equal(t, 200, status, "include archived list after delete: %v", resp)
	for _, raw := range resp["subscriptions"].([]any) {
		require.NotEqual(t, id, raw.(map[string]any)["id"], "deleted subscription still in the all view")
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

	// Manual next-billing-date reset: the chosen day closes the running
	// period and becomes the anchor; the period start stays put.
	status, resp = c.Do("PATCH", s.URL+"/api/v1/subscriptions/"+id,
		map[string]any{"next_billing_date": "2025-03-01"}, nil)
	require.Equal(t, 200, status, "manual date: %v", resp)
	patched = resp["subscription"].(map[string]any)
	require.Contains(t, patched["current_period_start"], "2025-01-31")
	require.Contains(t, patched["current_period_end"], "2025-03-01")
	require.Contains(t, patched["next_billing_date"], "2025-03-01")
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

// TestSubscriptionListCategoryTotalsAndSearch covers two regressions:
// Count used to ignore category_id (so `total` and the page disagreed and
// pagination invented pages), and search used to filter only the page
// already loaded instead of the whole list.
func TestSubscriptionListCategoryTotalsAndSearch(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)

	status, resp := c.Do("POST", s.URL+"/api/v1/categories", map[string]any{
		"name": "Streaming Only",
	}, nil)
	require.Equal(t, 201, status, "create category: %v", resp)
	catID := resp["category"].(map[string]any)["id"].(string)

	withCategory := func(name string) map[string]any {
		return map[string]any{
			"name":             name,
			"amount":           "9.99",
			"currency":         "USD",
			"billing_interval": 1,
			"billing_unit":     "month",
			"start_date":       "2025-01-01",
			"category_id":      catID,
		}
	}
	mustCreate(t, c, s, withCategory("Netflix"))
	mustCreate(t, c, s, withCategory("Hulu"))
	mustCreate(t, c, s, validCreate("Spotify", "2025-01-01", 1, "month", "9.99", "USD"))

	// Filtered total must describe the filter, not the whole workspace.
	status, resp = c.Do("GET",
		s.URL+"/api/v1/subscriptions?category_id="+catID+"&page_size=1", nil, nil)
	require.Equal(t, 200, status)
	require.Equal(t, 2, int(resp["total"].(float64)), "total must honour category_id")
	require.Len(t, resp["subscriptions"].([]any), 1)
	require.Equal(t, 1, int(resp["page_size"].(float64)), "page_size is echoed as used")

	// Multi-select: repeating category_id unions the selected categories.
	status, resp = c.Do("POST", s.URL+"/api/v1/categories", map[string]any{
		"name": "Gaming Only",
	}, nil)
	require.Equal(t, 201, status, "create second category: %v", resp)
	gamingID := resp["category"].(map[string]any)["id"].(string)
	mustCreate(t, c, s, map[string]any{
		"name":             "Game Pass",
		"amount":           "9.99",
		"currency":         "USD",
		"billing_interval": 1,
		"billing_unit":     "month",
		"start_date":       "2025-01-01",
		"category_id":      gamingID,
	})
	status, resp = c.Do("GET",
		s.URL+"/api/v1/subscriptions?category_id="+catID+"&category_id="+gamingID, nil, nil)
	require.Equal(t, 200, status)
	require.Equal(t, 3, int(resp["total"].(float64)), "multi-select unions categories")
	require.Len(t, resp["subscriptions"].([]any), 3)

	// exact=true drops the "include children" expansion for every selected id.
	status, resp = c.Do("GET",
		s.URL+"/api/v1/subscriptions?category_id="+catID+"&category_id="+gamingID+"&exact=true", nil, nil)
	require.Equal(t, 200, status)
	require.Equal(t, 3, int(resp["total"].(float64)), "exact works with multiple ids")

	// A category with no subscriptions reports zero, not the workspace count.
	status, resp = c.Do("POST", s.URL+"/api/v1/categories", map[string]any{
		"name": "Empty Category",
	}, nil)
	require.Equal(t, 201, status)
	emptyID := resp["category"].(map[string]any)["id"].(string)
	status, resp = c.Do("GET", s.URL+"/api/v1/subscriptions?category_id="+emptyID, nil, nil)
	require.Equal(t, 200, status)
	require.Equal(t, 0, int(resp["total"].(float64)))
	require.Len(t, resp["subscriptions"].([]any), 0)

	// Search runs server side, so it finds a row that is not on page 1.
	status, resp = c.Do("GET", s.URL+"/api/v1/subscriptions?q=flix&page_size=1", nil, nil)
	require.Equal(t, 200, status, "search: %v", resp)
	require.Equal(t, 1, int(resp["total"].(float64)))
	require.Equal(t, "Netflix", resp["subscriptions"].([]any)[0].(map[string]any)["name"])

	// LIKE metacharacters are literal, not wildcards.
	status, resp = c.Do("GET", s.URL+"/api/v1/subscriptions?q=%25", nil, nil)
	require.Equal(t, 200, status)
	require.Equal(t, 0, int(resp["total"].(float64)), "%% must not match everything")

	// Oversized page_size is clamped and reported clamped.
	status, resp = c.Do("GET", s.URL+"/api/v1/subscriptions?page_size=100000", nil, nil)
	require.Equal(t, 200, status)
	require.Equal(t, 100, int(resp["page_size"].(float64)))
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

// TestSubscriptionHardDeleteRemovesPaymentsAndTags verifies that a hard
// delete physically removes the subscription, its charges and refunds, and its
// polymorphic tag links.
func TestSubscriptionHardDeleteRemovesPaymentsAndTags(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)

	body := validCreate("Delete Me", "2025-01-01", 1, "month", "50.00", "USD")
	body["tags"] = []string{"sub-delete-tag"}
	sub := mustCreate(t, c, s, body)
	id := sub["id"].(string)

	status, tagResp := c.Do("GET", s.URL+"/api/v1/dictionary?kind=tag", nil, nil)
	require.Equal(t, 200, status, "tags before delete: %v", tagResp)
	require.Equal(t, float64(1), tagCount(tagResp, "sub-delete-tag"))

	status, payResp := c.Do("POST", s.URL+"/api/v1/payments", map[string]any{
		"subscription_id": id, "amount": "50.00", "currency": "USD", "paid_at": "2025-01-01",
	}, nil)
	require.Equal(t, 201, status, "payment: %v", payResp)
	paymentID := payResp["payment"].(map[string]any)["id"].(string)
	status, refundResp := c.Do("POST", s.URL+"/api/v1/payments/refunds", map[string]any{
		"parent_payment_id": paymentID, "amount": "10.00", "paid_at": "2025-01-02",
	}, nil)
	require.Equal(t, 201, status, "refund: %v", refundResp)
	refundID := refundResp["payment"].(map[string]any)["id"].(string)
	// Simulate a legacy/unlinked refund whose parent charge still belongs to
	// this subscription; deleting the subscription must still remove it.
	require.NoError(t, s.DB.Exec(
		`UPDATE cadence_subscription_bill SET subscription_id = NULL WHERE id = ?`, refundID,
	).Error)

	status, _ = c.Do("DELETE", s.URL+"/api/v1/subscriptions/"+id, nil, nil)
	require.Equal(t, 200, status)

	for _, billID := range []string{paymentID, refundID} {
		status, payResp = c.Do("GET", s.URL+"/api/v1/payments/"+billID, nil, nil)
		require.Equal(t, 404, status, "linked bill after delete: %v", payResp)
	}

	status, tagResp = c.Do("GET", s.URL+"/api/v1/dictionary?kind=tag", nil, nil)
	require.Equal(t, 200, status, "tags after delete: %v", tagResp)
	require.Equal(t, float64(0), tagCount(tagResp, "sub-delete-tag"))
}

func tagCount(body map[string]any, name string) float64 {
	for _, raw := range body["items"].([]any) {
		item := raw.(map[string]any)
		if item["name"] == name {
			return item["item_count"].(float64)
		}
	}
	return -1
}
