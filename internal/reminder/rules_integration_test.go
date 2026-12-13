//go:build integration

package reminder_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"cadence/internal/testsupport"
)

// TestReminderRuleCRUD: the automation page can add and remove lead-day
// rules, not just toggle the seeded ones.
func TestReminderRuleCRUD(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)

	status, body := c.Do("POST", s.URL+"/api/v1/reminder-rules", map[string]any{
		"offset_days": 14,
	}, nil)
	require.Equal(t, 201, status, "create: %v", body)
	created := body["reminder_rule"].(map[string]any)
	require.Equal(t, float64(14), created["offset_days"])
	require.Equal(t, true, created["enabled"])

	// Duplicates are a conflict, not a second row.
	status, body = c.Do("POST", s.URL+"/api/v1/reminder-rules", map[string]any{
		"offset_days": 14,
	}, nil)
	require.Equal(t, 409, status, "duplicate: %v", body)

	// Out-of-range offsets are rejected.
	status, body = c.Do("POST", s.URL+"/api/v1/reminder-rules", map[string]any{
		"offset_days": 61,
	}, nil)
	require.Equal(t, 400, status, "out of range: %v", body)

	// It shows up in the list.
	status, body = c.Do("GET", s.URL+"/api/v1/reminder-rules", nil, nil)
	require.Equal(t, 200, status)
	found := false
	for _, raw := range body["reminder_rules"].([]any) {
		rule := raw.(map[string]any)
		if rule["offset_days"] == float64(14) {
			found = true
		}
	}
	require.True(t, found, "created rule must be listed")

	// Delete removes it; deleting again is a 404.
	status, body = c.Do("DELETE", s.URL+"/api/v1/reminder-rules/"+created["id"].(string), nil, nil)
	require.Equal(t, 200, status, "delete: %v", body)
	status, body = c.Do("DELETE", s.URL+"/api/v1/reminder-rules/"+created["id"].(string), nil, nil)
	require.Equal(t, 404, status, "second delete: %v", body)
}
