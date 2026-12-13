//go:build integration

package payment_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"cadence/internal/testsupport"
)

// TestBackfilledChargeRemembersRate: recording a historical payment with a
// typed-in rate stores that rate for the payment day, so the same period
// can be filled in without re-entering it.
func TestBackfilledChargeRemembersRate(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)

	// EUR differs from the USD base, and no rate exists yet.
	status, body := c.Do("POST", s.URL+"/api/v1/payments", map[string]any{
		"amount": "40.00", "currency": "EUR", "paid_at": "2026-01-15",
	}, nil)
	require.Equal(t, 400, status, "no rate and no explicit value: %v", body)

	status, body = c.Do("POST", s.URL+"/api/v1/payments", map[string]any{
		"amount": "40.00", "currency": "EUR", "paid_at": "2026-01-15",
		"exchange_rate": "1.10",
	}, nil)
	require.Equal(t, 201, status, "backfilled charge: %v", body)
	charge := body["payment"].(map[string]any)
	require.Equal(t, "1.1", charge["exchange_rate"])
	require.Equal(t, "44", charge["base_amount"])

	// The typed rate is remembered for that day…
	status, body = c.Do("GET", s.URL+"/api/v1/exchange-rates/rate?quote=EUR&on=2026-01-15", nil, nil)
	require.Equal(t, 200, status, "remembered rate: %v", body)
	rate := body["rate"].(map[string]any)
	require.Equal(t, "1.1", rate["rate"])
	require.Equal(t, "manual", rate["source"])

	// …and a later payment finds it without being told again.
	status, body = c.Do("POST", s.URL+"/api/v1/payments", map[string]any{
		"amount": "40.00", "currency": "EUR", "paid_at": "2026-02-15",
	}, nil)
	require.Equal(t, 201, status, "later charge reuses the remembered rate: %v", body)
	require.Equal(t, "1.1", body["payment"].(map[string]any)["exchange_rate"])
}
