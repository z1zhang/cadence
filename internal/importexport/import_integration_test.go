//go:build integration

package importexport_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"cadence/internal/testsupport"
)

// buildWorkspace populates a workspace with one subscription, one
// charge and one refund so exports have real content.
func buildWorkspace(t *testing.T, c *testsupport.Client, s *testsupport.Server) (subID, chargeID string) {
	t.Helper()
	status, body := c.Do("POST", s.URL+"/api/v1/subscriptions", map[string]any{
		"name": "Import Source", "amount": "20.00", "currency": "USD",
		"billing_interval": 1, "billing_unit": "month", "start_date": "2026-06-01",
	}, nil)
	require.Equal(t, 201, status, "body: %v", body)
	subID = body["subscription"].(map[string]any)["id"].(string)

	status, body = c.Do("POST", s.URL+"/api/v1/payments", map[string]any{
		"subscription_id": subID, "amount": "20.00", "currency": "USD", "paid_at": "2026-06-01",
	}, nil)
	require.Equal(t, 201, status, "body: %v", body)
	chargeID = body["payment"].(map[string]any)["id"].(string)

	status, body = c.Do("POST", s.URL+"/api/v1/payments/refunds", map[string]any{
		"parent_payment_id": chargeID, "amount": "5.00", "paid_at": "2026-06-10",
	}, nil)
	require.Equal(t, 201, status, "body: %v", body)
	return subID, chargeID
}

// TestExportImportRoundTrip exports workspace A and imports it into
// fresh workspace B: reference data matches by name (no duplicates),
// subscriptions and payments land, periods are recomputed.
func TestExportImportRoundTrip(t *testing.T) {
	s := testsupport.NewServer(t)
	src, _ := testsupport.RegisterUser(t, s)
	dst, _ := testsupport.RegisterUser(t, s)
	_, _ = buildWorkspace(t, src, s)

	// Export (the response body IS the export document).
	status, exported := src.Do("GET", s.URL+"/api/v1/import-export/export", nil, nil)
	require.Equal(t, 200, status, "body: %v", exported)
	require.EqualValues(t, 1, exported["format_version"])
	require.Len(t, exported["subscriptions"].([]any), 1)
	require.Len(t, exported["payments"].([]any), 2)
	payload, err := json.Marshal(exported)
	require.NoError(t, err)

	// Preview into B: matched categories (B has the same seeded defaults),
	// one new subscription, one charge one refund.
	status, body := dst.Do("POST", s.URL+"/api/v1/import-export/import?preview=true", json.RawMessage(payload), nil)
	require.Equal(t, 200, status, "body: %v", body)
	require.Equal(t, true, body["preview"])
	counts := body["counts"].(map[string]any)
	require.EqualValues(t, 1, counts["charges"])
	require.EqualValues(t, 1, counts["refunds"])

	// Nothing written in preview mode.
	status, body = dst.Do("GET", s.URL+"/api/v1/payments", nil, nil)
	require.Equal(t, 200, status)
	require.Empty(t, body["payments"].([]any))

	// Apply.
	status, body = dst.Do("POST", s.URL+"/api/v1/import-export/import", json.RawMessage(payload), nil)
	require.Equal(t, 200, status, "body: %v", body)
	counts = body["counts"].(map[string]any)
	require.EqualValues(t, 18, counts["categories_matched"], "B already has the 18 seeded categories")
	require.EqualValues(t, 1, counts["subscriptions"])
	require.EqualValues(t, 1, counts["charges"])
	require.EqualValues(t, 1, counts["refunds"])

	// The imported data is live in B: subscription with a future paid-through
	// date (periods recomputed from the 2026-06-01 start date), payments
	// linked and the refund attached to the remapped charge.
	status, body = dst.Do("GET", s.URL+"/api/v1/subscriptions", nil, nil)
	require.Equal(t, 200, status, "body: %v", body)
	subs := body["subscriptions"].([]any)
	require.Len(t, subs, 1)
	imported := subs[0].(map[string]any)
	require.Equal(t, "Import Source", imported["name"])
	require.NotNil(t, imported["paid_through_date"])

	status, body = dst.Do("GET", s.URL+"/api/v1/payments", nil, nil)
	require.Equal(t, 200, status, "body: %v", body)
	pays := body["payments"].([]any)
	require.Len(t, pays, 2)
	var charge, refund map[string]any
	for _, raw := range pays {
		p := raw.(map[string]any)
		if p["record_type"] == "charge" {
			charge = p
		} else {
			refund = p
		}
	}
	require.NotNil(t, charge)
	require.NotNil(t, refund)
	require.Equal(t, imported["id"], charge["subscription_id"])
	require.Equal(t, charge["id"], refund["parent_payment_id"])
}

// Permanent subscriptions and payment billing periods survive export/import.
func TestImportPermanentAndPeriod(t *testing.T) {
	s := testsupport.NewServer(t)
	src, _ := testsupport.RegisterUser(t, s)
	dst, _ := testsupport.RegisterUser(t, s)

	status, body := src.Do("POST", s.URL+"/api/v1/subscriptions", map[string]any{
		"name": "Lifetime Import", "amount": "199.00", "currency": "USD",
		"start_date": "2026-01-01", "permanent": true,
	}, nil)
	require.Equal(t, 201, status, "create permanent: %v", body)

	status, body = src.Do("POST", s.URL+"/api/v1/payments", map[string]any{
		"amount": "5.00", "currency": "USD", "paid_at": "2026-01-01",
		"billing_period_start": "2026-01-01", "billing_period_end": "2026-02-01",
	}, nil)
	require.Equal(t, 201, status, "create period payment: %v", body)

	status, exported := src.Do("GET", s.URL+"/api/v1/import-export/export", nil, nil)
	require.Equal(t, 200, status, "export: %v", exported)
	payload, err := json.Marshal(exported)
	require.NoError(t, err)

	status, body = dst.Do("POST", s.URL+"/api/v1/import-export/import", json.RawMessage(payload), nil)
	require.Equal(t, 200, status, "import: %v", body)

	status, body = dst.Do("GET", s.URL+"/api/v1/subscriptions", nil, nil)
	require.Equal(t, 200, status, "list subscriptions: %v", body)
	subs := body["subscriptions"].([]any)
	require.Len(t, subs, 1)
	importedSub := subs[0].(map[string]any)
	require.Equal(t, true, importedSub["permanent"])
	require.Nil(t, importedSub["current_period_end"])
	require.Nil(t, importedSub["paid_through_date"])

	status, body = dst.Do("GET", s.URL+"/api/v1/payments", nil, nil)
	require.Equal(t, 200, status, "list payments: %v", body)
	pays := body["payments"].([]any)
	require.Len(t, pays, 1)
	importedPayment := pays[0].(map[string]any)
	require.Contains(t, importedPayment["billing_period_start"], "2026-01-01")
	require.Contains(t, importedPayment["billing_period_end"], "2026-02-01")
}

// Billing kinds and plan-change service periods survive export/import.
func TestImportPreservesBillingKinds(t *testing.T) {
	s := testsupport.NewServer(t)
	src, _ := testsupport.RegisterUser(t, s)
	dst, _ := testsupport.RegisterUser(t, s)

	status, body := src.Do("POST", s.URL+"/api/v1/subscriptions", map[string]any{
		"name": "Plan Change Import", "amount": "20.00", "currency": "USD",
		"billing_interval": 1, "billing_unit": "month", "start_date": "2026-01-01",
	}, nil)
	require.Equal(t, 201, status, "create subscription: %v", body)
	subID := body["subscription"].(map[string]any)["id"].(string)

	status, body = src.Do("POST", s.URL+"/api/v1/payments", map[string]any{
		"subscription_id": subID, "amount": "20.00", "currency": "USD",
		"paid_at": "2026-01-01", "billing_kind": "cycle",
		"billing_period_start": "2026-01-01", "billing_period_end": "2026-02-01",
		"notes": "cycle",
	}, nil)
	require.Equal(t, 201, status, "cycle charge: %v", body)

	status, body = src.Do("POST", s.URL+"/api/v1/payments", map[string]any{
		"subscription_id": subID, "amount": "4.00", "currency": "USD",
		"paid_at": "2026-01-15", "billing_kind": "adjustment",
		"billing_period_start": "2026-01-01", "billing_period_end": "2026-02-01",
		"service_period_start": "2026-01-15", "service_period_end": "2026-02-01",
		"notes": "adjustment",
	}, nil)
	require.Equal(t, 201, status, "adjustment charge: %v", body)

	status, body = src.Do("POST", s.URL+"/api/v1/payments", map[string]any{
		"subscription_id": subID, "amount": "3.00", "currency": "USD",
		"paid_at": "2026-01-20", "billing_kind": "one_time", "notes": "one-time",
	}, nil)
	require.Equal(t, 201, status, "one-time charge: %v", body)

	status, exported := src.Do("GET", s.URL+"/api/v1/import-export/export", nil, nil)
	require.Equal(t, 200, status, "export: %v", exported)
	payload, err := json.Marshal(exported)
	require.NoError(t, err)

	status, body = dst.Do("POST", s.URL+"/api/v1/import-export/import", json.RawMessage(payload), nil)
	require.Equal(t, 200, status, "import: %v", body)

	status, body = dst.Do("GET", s.URL+"/api/v1/payments", nil, nil)
	require.Equal(t, 200, status, "list payments: %v", body)
	pays := body["payments"].([]any)
	require.Len(t, pays, 3)
	byNote := map[string]map[string]any{}
	for _, raw := range pays {
		payment := raw.(map[string]any)
		byNote[payment["notes"].(string)] = payment
	}
	require.Equal(t, "cycle", byNote["cycle"]["billing_kind"])
	require.Equal(t, "adjustment", byNote["adjustment"]["billing_kind"])
	require.Contains(t, byNote["adjustment"]["service_period_start"], "2026-01-15")
	require.Contains(t, byNote["adjustment"]["service_period_end"], "2026-02-01")
	require.Equal(t, "one_time", byNote["one-time"]["billing_kind"])
	require.Nil(t, byNote["one-time"]["billing_period_start"])
}

// TestImportInvalidPayloadRejected: parse-level failures (unknown
// currency, non-positive amount) are 400s before anything is written.
func TestImportInvalidPayloadRejected(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)

	bad := map[string]any{
		"format_version": 1,
		"workspace":      map[string]any{"base_currency": "USD"},
		"subscriptions": []any{map[string]any{
			"name": "Broken", "amount": "10.00", "currency": "CYN",
			"billing_interval": 1, "billing_unit": "month", "start_date": "2026-01-01",
		}},
	}
	payload, _ := json.Marshal(bad)
	status, body := c.Do("POST", s.URL+"/api/v1/import-export/import", json.RawMessage(payload), nil)
	require.Equal(t, 400, status, "body: %v", body)
}

// TestImportMidTransactionFailureLeavesNoTrace: a payload that parses
// and validates but blows up at INSERT time (amount beyond the
// NUMERIC(20,6) column) must roll the whole import back — the category
// created earlier in the same transaction must not survive.
func TestImportMidTransactionFailureLeavesNoTrace(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)

	payload, _ := json.Marshal(map[string]any{
		"format_version": 1,
		"workspace":      map[string]any{"base_currency": "USD"},
		"categories":     []any{map[string]any{"name": "LeakCanary"}},
		"subscriptions": []any{map[string]any{
			"name": "Huge", "amount": "100000000000000000000", "currency": "USD",
			"billing_interval": 1, "billing_unit": "month", "start_date": "2026-01-01",
		}},
	})
	status, _ := c.Do("POST", s.URL+"/api/v1/import-export/import", json.RawMessage(payload), nil)
	require.GreaterOrEqual(t, status, 400, "overflowing amount must fail the import")

	// The category insert from the same transaction must have rolled back.
	status, body := c.Do("GET", s.URL+"/api/v1/categories", nil, nil)
	require.Equal(t, 200, status)
	for _, raw := range body["categories"].([]any) {
		require.NotEqual(t, "LeakCanary", raw.(map[string]any)["name"], "partial import leaked a category")
	}
}

// TestImportRejectsBadFormat: unknown format versions and non-JSON are
// validation errors.
func TestImportRejectsBadFormat(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)

	status, body := c.Do("POST", s.URL+"/api/v1/import-export/import", json.RawMessage(`{"format_version": 99}`), nil)
	require.Equal(t, 400, status, "body: %v", body)

	// A non-object JSON body also fails validation.
	status, body = c.Do("POST", s.URL+"/api/v1/import-export/import", "not an object", nil)
	require.Equal(t, 400, status, "body: %v", body)
}
