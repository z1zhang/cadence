//go:build integration

package paymentmethod_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"subtrack/internal/testsupport"
)

func TestPaymentMethodCRUD(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)

	status, body := c.Do("GET", s.URL+"/api/v1/payment-methods", nil, nil)
	require.Equal(t, 200, status, "body: %v", body)
	require.Len(t, body["payment_methods"].([]any), 7, "default payment methods")

	status, body = c.Do("POST", s.URL+"/api/v1/payment-methods", map[string]any{
		"name": "Company Card", "description": " reimbursed monthly ", "sort_order": 10,
	}, nil)
	require.Equal(t, 201, status, "body: %v", body)
	pm := body["payment_method"].(map[string]any)
	require.Equal(t, "Company Card", pm["name"])
	id := pm["id"].(string)

	// Duplicate name -> 409.
	status, body = c.Do("POST", s.URL+"/api/v1/payment-methods", map[string]any{
		"name": "Company Card",
	}, nil)
	require.Equal(t, 409, status, "body: %v", body)

	// Update.
	status, body = c.Do("PATCH", s.URL+"/api/v1/payment-methods/"+id, map[string]any{
		"name": "Personal Card", "description": "Visa",
	}, nil)
	require.Equal(t, 200, status, "body: %v", body)
	require.Equal(t, "Personal Card", body["payment_method"].(map[string]any)["name"])
	require.Equal(t, 10, int(body["payment_method"].(map[string]any)["sort_order"].(float64)))

	// Delete.
	status, _ = c.Do("DELETE", s.URL+"/api/v1/payment-methods/"+id, nil, nil)
	require.Equal(t, 200, status)
}

// TestPaymentMethodWorkspaceIsolation mirrors the category isolation
// test: B never reaches A's payment method.
func TestPaymentMethodWorkspaceIsolation(t *testing.T) {
	s := testsupport.NewServer(t)
	alice, _ := testsupport.RegisterUser(t, s)
	bob, _ := testsupport.RegisterUser(t, s)

	status, body := alice.Do("POST", s.URL+"/api/v1/payment-methods", map[string]any{
		"name": "Alice Only",
	}, nil)
	require.Equal(t, 201, status, "body: %v", body)
	pmID := body["payment_method"].(map[string]any)["id"].(string)

	status, body = bob.Do("PATCH", s.URL+"/api/v1/payment-methods/"+pmID, map[string]any{
		"name": "Hacked",
	}, nil)
	require.Equal(t, 404, status, "foreign PATCH: %v", body)

	status, body = bob.Do("DELETE", s.URL+"/api/v1/payment-methods/"+pmID, nil, nil)
	require.Equal(t, 404, status, "foreign DELETE: %v", body)

	// Alice's method survives.
	status, body = alice.Do("GET", s.URL+"/api/v1/payment-methods", nil, nil)
	require.Equal(t, 200, status)
	found := false
	for _, raw := range body["payment_methods"].([]any) {
		if raw.(map[string]any)["id"] == pmID {
			found = true
		}
	}
	require.True(t, found, "Alice's payment method was tampered with")
}
