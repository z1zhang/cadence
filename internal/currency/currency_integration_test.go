//go:build integration

package currency_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"subtrack/internal/testsupport"
)

// TestCurrencyCRUD covers the workspace-scoped happy path.
func TestCurrencyCRUD(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)

	// Empty list, but the built-in ISO 4217 table is returned.
	status, body := c.Do("GET", s.URL+"/api/v1/currencies", nil, nil)
	require.Equal(t, 200, status, "body: %v", body)
	require.Empty(t, body["currencies"])
	require.NotEmpty(t, body["available"].([]any))

	// Add EUR with a rate.
	status, body = c.Do("POST", s.URL+"/api/v1/currencies", map[string]any{
		"code": "EUR", "rate_to_base": "0.9",
	}, nil)
	require.Equal(t, 201, status, "body: %v", body)
	cur := body["currency"].(map[string]any)
	require.Equal(t, "EUR", cur["code"])
	require.Equal(t, "0.9", cur["rate_to_base"])

	// Upsert updates the rate.
	status, body = c.Do("POST", s.URL+"/api/v1/currencies", map[string]any{
		"code": "EUR", "rate_to_base": "0.92",
	}, nil)
	require.Equal(t, 201, status, "body: %v", body)
	require.Equal(t, "0.92", body["currency"].(map[string]any)["rate_to_base"])

	// PATCH on the same currency.
	status, body = c.Do("PATCH", s.URL+"/api/v1/currencies/EUR", map[string]any{
		"rate_to_base": "0.95",
	}, nil)
	require.Equal(t, 200, status, "body: %v", body)
	require.Equal(t, "0.95", body["currency"].(map[string]any)["rate_to_base"])

	// Validation: unknown code, base currency, non-positive rate.
	status, body = c.Do("POST", s.URL+"/api/v1/currencies", map[string]any{
		"code": "XYZ", "rate_to_base": "1",
	}, nil)
	require.Equal(t, 400, status, "unknown code: %v", body)
	status, body = c.Do("POST", s.URL+"/api/v1/currencies", map[string]any{
		"code": "USD", "rate_to_base": "1",
	}, nil)
	require.Equal(t, 400, status, "base currency: %v", body)
	status, body = c.Do("POST", s.URL+"/api/v1/currencies", map[string]any{
		"code": "EUR", "rate_to_base": "0",
	}, nil)
	require.Equal(t, 400, status, "non-positive rate: %v", body)

	// PATCH a currency that is not configured -> 404.
	status, body = c.Do("PATCH", s.URL+"/api/v1/currencies/JPY", map[string]any{
		"rate_to_base": "150",
	}, nil)
	require.Equal(t, 404, status, "body: %v", body)

	// Delete, then 404 on repeat.
	status, body = c.Do("DELETE", s.URL+"/api/v1/currencies/EUR", nil, nil)
	require.Equal(t, 200, status, "body: %v", body)
	status, body = c.Do("DELETE", s.URL+"/api/v1/currencies/EUR", nil, nil)
	require.Equal(t, 404, status, "body: %v", body)

	// List is empty again.
	status, body = c.Do("GET", s.URL+"/api/v1/currencies", nil, nil)
	require.Equal(t, 200, status)
	require.Empty(t, body["currencies"])
}

// TestWorkspaceDisplayConverted covers the global conversion toggle on
// PATCH /workspaces/current (nil leaves the value unchanged).
func TestWorkspaceDisplayConverted(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)

	status, body := c.Do("GET", s.URL+"/api/v1/workspaces/current", nil, nil)
	require.Equal(t, 200, status, "body: %v", body)
	ws := body["workspace"].(map[string]any)
	require.Equal(t, false, ws["display_converted"])

	patch := func(extra map[string]any) map[string]any {
		merged := map[string]any{
			"name": ws["name"], "base_currency": ws["base_currency"], "timezone": ws["timezone"],
		}
		for k, v := range extra {
			merged[k] = v
		}
		status, body := c.Do("PATCH", s.URL+"/api/v1/workspaces/current", merged, nil)
		require.Equal(t, 200, status, "body: %v", body)
		return body["workspace"].(map[string]any)
	}

	// Toggle on.
	updated := patch(map[string]any{"display_converted": true})
	require.Equal(t, true, updated["display_converted"])

	// Omitted -> unchanged.
	updated = patch(map[string]any{})
	require.Equal(t, true, updated["display_converted"])

	// Toggle back off.
	updated = patch(map[string]any{"display_converted": false})
	require.Equal(t, false, updated["display_converted"])
}

// TestCurrencyWorkspaceIsolation: user B must not reach user A's
// configured currencies.
func TestCurrencyWorkspaceIsolation(t *testing.T) {
	s := testsupport.NewServer(t)
	alice, _ := testsupport.RegisterUser(t, s)
	bob, _ := testsupport.RegisterUser(t, s)

	status, body := alice.Do("POST", s.URL+"/api/v1/currencies", map[string]any{
		"code": "EUR", "rate_to_base": "0.9",
	}, nil)
	require.Equal(t, 201, status, "body: %v", body)

	// Bob's list is empty.
	status, body = bob.Do("GET", s.URL+"/api/v1/currencies", nil, nil)
	require.Equal(t, 200, status)
	require.Empty(t, body["currencies"])

	// Bob cannot modify or delete Alice's currency by code -> 404.
	status, body = bob.Do("PATCH", s.URL+"/api/v1/currencies/EUR", map[string]any{
		"rate_to_base": "1",
	}, nil)
	require.Equal(t, 404, status, "body: %v", body)
	status, body = bob.Do("DELETE", s.URL+"/api/v1/currencies/EUR", nil, nil)
	require.Equal(t, 404, status, "body: %v", body)

	// Alice still sees hers.
	status, body = alice.Do("GET", s.URL+"/api/v1/currencies", nil, nil)
	require.Equal(t, 200, status)
	require.Len(t, body["currencies"].([]any), 1)
}
