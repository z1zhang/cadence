//go:build integration

package currency_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"subtrack/internal/testsupport"
)

// TestCurrencyConfigSet covers the configured-currency set: add,
// idempotent re-add, base-currency rejection, delete, isolation.
func TestCurrencyConfigSet(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)

	// Empty list, but the built-in ISO 4217 table is returned.
	status, body := c.Do("GET", s.URL+"/api/v1/currencies", nil, nil)
	require.Equal(t, 200, status, "body: %v", body)
	require.Empty(t, body["currencies"])
	require.NotEmpty(t, body["available"].([]any))

	status, body = c.Do("POST", s.URL+"/api/v1/currencies", map[string]any{"code": "EUR"}, nil)
	require.Equal(t, 201, status, "body: %v", body)

	// Idempotent re-add -> 200.
	status, body = c.Do("POST", s.URL+"/api/v1/currencies", map[string]any{"code": "EUR"}, nil)
	require.Equal(t, 200, status, "body: %v", body)

	// Validation: unknown code, base currency.
	status, body = c.Do("POST", s.URL+"/api/v1/currencies", map[string]any{"code": "XYZ"}, nil)
	require.Equal(t, 400, status, "unknown code: %v", body)
	status, body = c.Do("POST", s.URL+"/api/v1/currencies", map[string]any{"code": "USD"}, nil)
	require.Equal(t, 400, status, "base currency: %v", body)

	// Delete, then 404 on repeat.
	status, body = c.Do("DELETE", s.URL+"/api/v1/currencies/EUR", nil, nil)
	require.Equal(t, 200, status, "body: %v", body)
	status, body = c.Do("DELETE", s.URL+"/api/v1/currencies/EUR", nil, nil)
	require.Equal(t, 404, status, "body: %v", body)

	// Isolation: Bob cannot add to, or delete from, Alice's set.
	alice, _ := testsupport.RegisterUser(t, s)
	bob, _ := testsupport.RegisterUser(t, s)
	alice.Do("POST", s.URL+"/api/v1/currencies", map[string]any{"code": "EUR"}, nil)
	status, body = bob.Do("GET", s.URL+"/api/v1/currencies", nil, nil)
	require.Equal(t, 200, status)
	require.Empty(t, body["currencies"])
	status, body = bob.Do("DELETE", s.URL+"/api/v1/currencies/EUR", nil, nil)
	require.Equal(t, 404, status, "body: %v", body)
}

// TestExchangeRatesManualHistory covers the append-only rate history:
// record, latest-per-currency listing, same-day conflict, older dates
// for snapshot lookups.
func TestExchangeRatesManualHistory(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)

	// Record a rate for EUR, dated 10 days ago.
	old := time.Now().UTC().AddDate(0, 0, -10).Format("2006-01-02")
	status, body := c.Do("POST", s.URL+"/api/v1/exchange-rates", map[string]any{
		"quote_currency": "EUR", "rate": "0.90", "rate_date": old,
	}, nil)
	require.Equal(t, 201, status, "body: %v", body)
	rate := body["rate"].(map[string]any)
	require.Equal(t, "EUR", rate["quote_currency"])
	require.Equal(t, "0.9", rate["rate"])
	require.Equal(t, "manual", rate["source"])

	// Same day + currency -> 409 (append-only).
	status, body = c.Do("POST", s.URL+"/api/v1/exchange-rates", map[string]any{
		"quote_currency": "EUR", "rate": "0.95", "rate_date": old,
	}, nil)
	require.Equal(t, 409, status, "same-day duplicate: %v", body)

	// A newer dated row becomes the latest.
	status, body = c.Do("POST", s.URL+"/api/v1/exchange-rates", map[string]any{
		"quote_currency": "EUR", "rate": "0.95",
	}, nil)
	require.Equal(t, 201, status, "body: %v", body)

	status, body = c.Do("GET", s.URL+"/api/v1/exchange-rates", nil, nil)
	require.Equal(t, 200, status, "body: %v", body)
	rates := body["rates"].([]any)
	require.Len(t, rates, 1)
	latest := rates[0].(map[string]any)
	require.Equal(t, "0.95", latest["rate"])
	require.Equal(t, "USD", body["base_currency"])

	// Validation: unknown currency, non-positive rate.
	status, body = c.Do("POST", s.URL+"/api/v1/exchange-rates", map[string]any{
		"quote_currency": "XYZ", "rate": "1",
	}, nil)
	require.Equal(t, 400, status, "body: %v", body)
	status, body = c.Do("POST", s.URL+"/api/v1/exchange-rates", map[string]any{
		"quote_currency": "EUR", "rate": "0",
	}, nil)
	require.Equal(t, 400, status, "body: %v", body)
}

// TestWorkspaceDisplayConverted covers the global conversion toggle.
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

	updated := patch(map[string]any{"display_converted": true})
	require.Equal(t, true, updated["display_converted"])

	updated = patch(map[string]any{})
	require.Equal(t, true, updated["display_converted"])

	updated = patch(map[string]any{"display_converted": false})
	require.Equal(t, false, updated["display_converted"])
}

// TestPaymentAutoRateLookup: a cross-currency charge with no explicit
// rate freezes the newest recorded rate on or before the payment date;
// with no recorded rate the request fails with the explicit error.
func TestPaymentAutoRateLookup(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)

	sub := map[string]any{
		"name": "Rate Test", "amount": "10.00", "currency": "USD",
		"billing_interval": 1, "billing_unit": "month", "start_date": "2026-01-01",
	}
	status, body := c.Do("POST", s.URL+"/api/v1/subscriptions", sub, nil)
	require.Equal(t, 201, status, "body: %v", body)
	subID := body["subscription"].(map[string]any)["id"].(string)

	// No rate recorded yet -> explicit validation error.
	status, body = c.Do("POST", s.URL+"/api/v1/payments", map[string]any{
		"subscription_id": subID, "amount": "100.00", "currency": "EUR", "paid_at": "2026-06-15",
	}, nil)
	require.Equal(t, 400, status, "missing rate must fail loudly: %v", body)

	// A rate dated before the payment is frozen into the snapshot.
	status, body = c.Do("POST", s.URL+"/api/v1/exchange-rates", map[string]any{
		"quote_currency": "EUR", "rate": "1.10", "rate_date": "2026-06-01",
	}, nil)
	require.Equal(t, 201, status, "body: %v", body)

	status, body = c.Do("POST", s.URL+"/api/v1/payments", map[string]any{
		"subscription_id": subID, "amount": "100.00", "currency": "EUR", "paid_at": "2026-06-15",
	}, nil)
	require.Equal(t, 201, status, "body: %v", body)
	payment := body["payment"].(map[string]any)
	require.Equal(t, "1.1", payment["exchange_rate"])
	require.Equal(t, "110", payment["base_amount"])
	require.Equal(t, "USD", payment["base_currency"])
}
