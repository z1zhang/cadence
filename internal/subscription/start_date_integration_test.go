//go:build integration

package subscription_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cadence/internal/testsupport"
)

// Editing the recorded start date must not move the running cycle, its anchor
// or the computed next renewal date. The edit form submits several fields at
// once, so this also covers the full-form path that triggers recomputation.
func TestEditingStartDateDoesNotShiftCurrentCycle(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)
	now := time.Now().UTC()
	start := now.Format(time.DateOnly)
	earlier := now.AddDate(0, 0, -30).Format(time.DateOnly)

	status, body := c.Do("POST", s.URL+"/api/v1/subscriptions", map[string]any{
		"name": "Start Date Edit", "amount": "36.10", "currency": "CNY",
		"billing_interval": 1, "billing_unit": "year", "start_date": start,
	}, nil)
	require.Equal(t, 201, status, "create: %v", body)
	sub := body["subscription"].(map[string]any)
	id := sub["id"].(string)

	beforeAnchor := sub["anchor_date"]
	beforeStart := sub["current_period_start"]
	beforeEnd := sub["current_period_end"]
	beforePaidThrough := sub["paid_through_date"]

	status, body = c.Do("PATCH", s.URL+"/api/v1/subscriptions/"+id, map[string]any{
		"name": "Start Date Edit", "amount": "36.10", "currency": "CNY",
		"billing_interval": 1, "billing_unit": "year", "start_date": earlier,
		"auto_renew": true, "permanent": false,
	}, nil)
	require.Equal(t, 200, status, "patch start date: %v", body)
	updated := body["subscription"].(map[string]any)
	require.Contains(t, updated["start_date"], earlier)
	require.Equal(t, beforeAnchor, updated["anchor_date"])
	require.Equal(t, beforeStart, updated["current_period_start"])
	require.Equal(t, beforeEnd, updated["current_period_end"])
	require.Equal(t, beforePaidThrough, updated["paid_through_date"])
}
