//go:build integration

package workspace_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"cadence/internal/testsupport"
)

func TestWorkspacesCurrent(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUserWithDefaultCurrency(t, s)

	status, body := c.Do("GET", s.URL+"/api/v1/workspaces/current", nil, nil)
	require.Equal(t, 200, status, "body: %v", body)
	ws := body["workspace"].(map[string]any)
	require.Equal(t, "personal", ws["type"])
	require.Equal(t, "Personal", ws["name"])
	require.Equal(t, "CNY", ws["base_currency"])
	require.Equal(t, "UTC", ws["timezone"])
	require.Equal(t, "owner", body["role"])
	wsID := ws["id"].(string)

	// PATCH settings.
	status, body = c.Do("PATCH", s.URL+"/api/v1/workspaces/current", map[string]string{
		"name": "My Money", "base_currency": "USD", "timezone": "Asia/Shanghai",
	}, nil)
	require.Equal(t, 200, status, "body: %v", body)
	ws = body["workspace"].(map[string]any)
	require.Equal(t, "USD", ws["base_currency"])
	require.Equal(t, "Asia/Shanghai", ws["timezone"])

	// Invalid settings are rejected with field errors.
	status, body = c.Do("PATCH", s.URL+"/api/v1/workspaces/current", map[string]string{
		"name": "X", "base_currency": "dollars", "timezone": "UTC",
	}, nil)
	require.Equal(t, 400, status, "body: %v", body)

	status, body = c.Do("PATCH", s.URL+"/api/v1/workspaces/current", map[string]string{
		"name": "X", "base_currency": "USD", "timezone": "Mars/Olympus",
	}, nil)
	require.Equal(t, 400, status, "body: %v", body)

	// Pinning own workspace via header works and is remembered.
	status, body = c.Do("GET", s.URL+"/api/v1/workspaces/current", nil,
		map[string]string{"X-Workspace-ID": wsID})
	require.Equal(t, 200, status, "body: %v", body)

	// Bogus header value.
	status, body = c.Do("GET", s.URL+"/api/v1/workspaces/current", nil,
		map[string]string{"X-Workspace-ID": "not-a-uuid"})
	require.Equal(t, 400, status, "body: %v", body)
}
