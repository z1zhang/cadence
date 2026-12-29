//go:build integration

package subscription_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"cadence/internal/testsupport"
)

// TestNextBillingSortUsesManualPeriodEnd: manual subscriptions do not have
// a next_billing_date, but their period end is the effective renewal date.
// The list must interleave them with auto-renewing subscriptions.
func TestNextBillingSortUsesManualPeriodEnd(t *testing.T) {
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

	status, body := c.Do("GET", s.URL+"/api/v1/subscriptions?sort_by=next_billing_date&page_size=50", nil, nil)
	require.Equal(t, 200, status, "list: %v", body)
	rows := body["subscriptions"].([]any)
	require.Len(t, rows, 3)
	require.Equal(t, []string{"Auto early", "Manual middle", "Auto late"}, []string{
		rows[0].(map[string]any)["name"].(string),
		rows[1].(map[string]any)["name"].(string),
		rows[2].(map[string]any)["name"].(string),
	})
}
