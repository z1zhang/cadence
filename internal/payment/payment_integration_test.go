//go:build integration

package payment_test

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cadence/internal/testsupport"
)

// TestPaymentAutoFetchesMissingHistoricalRate verifies that a foreign
// currency charge with no local rate on/before its payment date asks a
// configured historical-capable source and stores the fetched snapshot.
func TestPaymentAutoFetchesMissingHistoricalRate(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)

	var hits int32
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		if r.URL.Path != "/2025-06-16" ||
			r.URL.Query().Get("from") != "USD" ||
			r.URL.Query().Get("to") != "EUR" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"base":"USD","date":"2025-06-16","rates":{"EUR":0.5}}`))
	}))
	defer fake.Close()

	// Keep only the fake Frankfurter source enabled.
	status, body := c.Do("GET", s.URL+"/api/v1/data-sources?kind=exchange_rate", nil, nil)
	require.Equal(t, 200, status, "list sources: %v", body)
	for _, raw := range body["data_sources"].([]any) {
		src := raw.(map[string]any)
		if src["enabled"] != true {
			continue
		}
		status, body = c.Do("PATCH", s.URL+"/api/v1/data-sources/"+src["id"].(string), map[string]any{
			"enabled": false,
		}, nil)
		require.Equal(t, 200, status, "disable source: %v", body)
	}
	// Leave the active source as Open ER API (latest-only). A configured
	// Frankfurter source is available for historical fallback even though
	// it is not the active daily-sync source.
	status, body = c.Do("POST", s.URL+"/api/v1/data-sources", map[string]any{
		"kind": "exchange_rate", "driver": "erapi", "name": "Latest Only",
		"config": map[string]any{"base_url": fake.URL, "timeout_ms": "3000"},
	}, nil)
	require.Equal(t, 201, status, "create latest source: %v", body)
	latestSourceID := body["data_source"].(map[string]any)["id"].(string)
	status, body = c.Do("POST", s.URL+"/api/v1/data-sources/"+latestSourceID+"/enable", nil, nil)
	require.Equal(t, 200, status, "enable latest source: %v", body)

	status, body = c.Do("POST", s.URL+"/api/v1/data-sources", map[string]any{
		"kind": "exchange_rate", "driver": "frankfurter", "name": "History Fetch Test",
		"config": map[string]any{"base_url": fake.URL, "timeout_ms": "3000"},
	}, nil)
	require.Equal(t, 201, status, "create source: %v", body)
	require.Equal(t, false, body["data_source"].(map[string]any)["enabled"],
		"historical fallback source starts disabled")

	status, body = c.Do("POST", s.URL+"/api/v1/subscriptions", map[string]any{
		"name": "EUR History Sub", "amount": "10.00", "currency": "EUR",
		"billing_interval": 1, "billing_unit": "month", "start_date": "2025-01-01",
	}, nil)
	require.Equal(t, 201, status, "create subscription: %v", body)
	subID := body["subscription"].(map[string]any)["id"].(string)

	status, body = c.Do("POST", s.URL+"/api/v1/payments", map[string]any{
		"subscription_id": subID, "amount": "10.00", "currency": "EUR",
		"paid_at": "2025-06-16",
	}, nil)
	require.Equal(t, 201, status, "charge with auto history: %v", body)
	charge := body["payment"].(map[string]any)
	require.Equal(t, "2", charge["exchange_rate"])
	require.Equal(t, "20", charge["base_amount"])
	require.Equal(t, "USD", charge["base_currency"])
	require.Equal(t, int32(1), atomic.LoadInt32(&hits))

	// The fetched rate is now local history and is reused.
	status, body = c.Do("POST", s.URL+"/api/v1/payments", map[string]any{
		"subscription_id": subID, "amount": "5.00", "currency": "EUR",
		"paid_at": "2025-06-16",
	}, nil)
	require.Equal(t, 201, status, "second charge: %v", body)
	require.Equal(t, int32(1), atomic.LoadInt32(&hits), "rate must be reused")
}

// TestPaymentBillingPeriodAssociation verifies that a linked recurring
// subscription supplies its current period by default, explicit periods
// can override it, malformed periods are rejected, a cycle can be
// reclassified as a one-time charge, permanent subscriptions have none,
// and refunds inherit the
// original charge's period.
func TestPaymentBillingPeriodAssociation(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)
	today := time.Now().UTC().Format(time.DateOnly)

	status, resp := c.Do("POST", s.URL+"/api/v1/subscriptions", map[string]any{
		"name": "Period Test Sub", "amount": "10.00", "currency": "USD",
		"billing_interval": 1, "billing_unit": "month", "start_date": today,
	}, nil)
	require.Equal(t, 201, status, "create subscription: %v", resp)
	sub := resp["subscription"].(map[string]any)
	subID := sub["id"].(string)

	// No explicit period: inherit the subscription's current period.
	status, resp = c.Do("POST", s.URL+"/api/v1/payments", map[string]any{
		"subscription_id": subID, "amount": "10.00", "currency": "USD", "paid_at": today,
	}, nil)
	require.Equal(t, 201, status, "charge: %v", resp)
	charge := resp["payment"].(map[string]any)
	require.Equal(t, sub["current_period_start"], charge["billing_period_start"])
	require.Equal(t, sub["current_period_end"], charge["billing_period_end"])
	chargeID := charge["id"].(string)

	// Clearing a cycle's period without reclassifying it is rejected.
	status, resp = c.Do("PATCH", s.URL+"/api/v1/payments/"+chargeID, map[string]any{
		"billing_period_start": "", "billing_period_end": "",
	}, nil)
	require.Equal(t, 400, status, "clear period without kind: %v", resp)

	// A one-time charge has no billing period.
	status, resp = c.Do("PATCH", s.URL+"/api/v1/payments/"+chargeID, map[string]any{
		"billing_kind":         "one_time",
		"billing_period_start": "", "billing_period_end": "",
	}, nil)
	require.Equal(t, 200, status, "clear period: %v", resp)
	require.Equal(t, "one_time", resp["payment"].(map[string]any)["billing_kind"])
	require.Nil(t, resp["payment"].(map[string]any)["billing_period_start"])
	require.Nil(t, resp["payment"].(map[string]any)["billing_period_end"])

	// Explicit periods override the inherited one.
	status, resp = c.Do("POST", s.URL+"/api/v1/payments", map[string]any{
		"subscription_id": subID, "amount": "10.00", "currency": "USD", "paid_at": today,
		"billing_period_start": "2024-01-01", "billing_period_end": "2024-02-01",
	}, nil)
	require.Equal(t, 201, status, "explicit period: %v", resp)
	periodCharge := resp["payment"].(map[string]any)
	require.Contains(t, periodCharge["billing_period_start"], "2024-01-01")
	require.Contains(t, periodCharge["billing_period_end"], "2024-02-01")

	// One-sided and inverted periods are rejected.
	status, resp = c.Do("POST", s.URL+"/api/v1/payments", map[string]any{
		"amount": "1.00", "currency": "USD", "paid_at": today,
		"billing_period_start": "2024-01-01",
	}, nil)
	require.Equal(t, 400, status, "one-sided period: %v", resp)
	status, resp = c.Do("POST", s.URL+"/api/v1/payments", map[string]any{
		"amount": "1.00", "currency": "USD", "paid_at": today,
		"billing_period_start": "2024-02-01", "billing_period_end": "2024-01-01",
	}, nil)
	require.Equal(t, 400, status, "inverted period: %v", resp)

	// Refunds inherit their parent charge's period.
	status, resp = c.Do("POST", s.URL+"/api/v1/payments/refunds", map[string]any{
		"parent_payment_id": periodCharge["id"], "amount": "2.00", "paid_at": today,
	}, nil)
	require.Equal(t, 201, status, "refund: %v", resp)
	refund := resp["payment"].(map[string]any)
	require.Equal(t, periodCharge["billing_period_start"], refund["billing_period_start"])
	require.Equal(t, periodCharge["billing_period_end"], refund["billing_period_end"])

	// Permanent subscriptions do not supply a period.
	status, resp = c.Do("POST", s.URL+"/api/v1/subscriptions", map[string]any{
		"name": "Lifetime", "amount": "99.00", "currency": "USD",
		"start_date": today, "permanent": true,
	}, nil)
	require.Equal(t, 201, status, "permanent subscription: %v", resp)
	permanentID := resp["subscription"].(map[string]any)["id"].(string)
	status, resp = c.Do("POST", s.URL+"/api/v1/payments", map[string]any{
		"subscription_id": permanentID, "amount": "99.00", "currency": "USD", "paid_at": today,
	}, nil)
	require.Equal(t, 201, status, "permanent charge: %v", resp)
	require.Nil(t, resp["payment"].(map[string]any)["billing_period_start"])
	require.Nil(t, resp["payment"].(map[string]any)["billing_period_end"])
}

func createSubscription(t *testing.T, c *testsupport.Client, s *testsupport.Server) string {
	t.Helper()
	status, resp := c.Do("POST", s.URL+"/api/v1/subscriptions", map[string]any{
		"name": "Payment Test Sub", "amount": "10.00", "currency": "USD",
		"billing_interval": 1, "billing_unit": "month", "start_date": "2025-01-01",
	}, nil)
	require.Equal(t, 201, status, "body: %v", resp)
	return resp["subscription"].(map[string]any)["id"].(string)
}

func createCharge(t *testing.T, c *testsupport.Client, s *testsupport.Server, subID string) map[string]any {
	t.Helper()
	status, resp := c.Do("POST", s.URL+"/api/v1/payments", map[string]any{
		"subscription_id": subID, "amount": "289.00", "currency": "USD", "paid_at": "2025-01-31",
	}, nil)
	require.Equal(t, 201, status, "body: %v", resp)
	return resp["payment"].(map[string]any)
}

// TestPaymentChargeLifecycle covers charge creation, the exchange
// snapshot and metadata patching.
func TestPaymentChargeLifecycle(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)
	subID := createSubscription(t, c, s)

	p := createCharge(t, c, s, subID)
	require.Equal(t, "charge", p["record_type"])
	require.Equal(t, "289", p["amount"])
	require.Equal(t, "USD", p["currency"])
	// Same currency as base: snapshot rate is exactly 1.
	require.Equal(t, "1", p["exchange_rate"])
	require.Equal(t, "USD", p["base_currency"])
	require.Equal(t, "289", p["base_amount"])
	require.NotContains(t, p, "status")
	require.NotContains(t, p, "voided_at")

	// Cross-currency charge requires a manual rate (v1.1).
	status, resp := c.Do("POST", s.URL+"/api/v1/payments", map[string]any{
		"amount": "100.00", "currency": "EUR", "paid_at": "2025-02-01",
	}, nil)
	require.Equal(t, 400, status, "cross-currency without rate: %v", resp)

	status, resp = c.Do("POST", s.URL+"/api/v1/payments", map[string]any{
		"amount": "100.00", "currency": "EUR", "paid_at": "2025-02-01",
		"exchange_rate": "7.25",
	}, nil)
	require.Equal(t, 201, status, "body: %v", resp)
	eur := resp["payment"].(map[string]any)
	require.Equal(t, "7.25", eur["exchange_rate"])
	require.Equal(t, "USD", eur["base_currency"])
	require.Equal(t, "725", eur["base_amount"])

	// Metadata PATCH works independently of the financial fields.
	status, resp = c.Do("PATCH", s.URL+"/api/v1/payments/"+p["id"].(string), map[string]any{
		"notes": "paid via company card",
	}, nil)
	require.Equal(t, 200, status, "metadata patch: %v", resp)
	require.Equal(t, "paid via company card", resp["payment"].(map[string]any)["notes"])

	// A charge linked to a subscription keeps that subscription's currency.
	status, resp = c.Do("POST", s.URL+"/api/v1/payments", map[string]any{
		"subscription_id": subID, "amount": "10.00", "currency": "EUR",
		"paid_at": "2025-01-31", "exchange_rate": "1.10",
	}, nil)
	require.Equal(t, 400, status, "linked currency mismatch: %v", resp)

	// Linking a foreign subscription fails validation.
	other, _ := testsupport.RegisterUser(t, s)
	otherSub := createSubscription(t, other, s)
	status, resp = c.Do("POST", s.URL+"/api/v1/payments", map[string]any{
		"subscription_id": otherSub, "amount": "5.00", "currency": "USD", "paid_at": "2025-03-01",
	}, nil)
	require.Equal(t, 400, status, "foreign subscription: %v", resp)
}

// TestPaymentPaidAtIsEditable verifies that the payment date can be
// corrected on both charges and refunds without touching amount/currency
// or the exchange snapshot.
func TestPaymentPaidAtIsEditable(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)
	subID := createSubscription(t, c, s)
	charge := createCharge(t, c, s, subID)

	status, resp := c.Do("POST", s.URL+"/api/v1/payments/refunds", map[string]any{
		"parent_payment_id": charge["id"], "amount": "5.00", "paid_at": "2025-02-15",
	}, nil)
	require.Equal(t, 201, status, "refund: %v", resp)
	refund := resp["payment"].(map[string]any)

	for _, payment := range []map[string]any{charge, refund} {
		status, resp = c.Do("PATCH", s.URL+"/api/v1/payments/"+payment["id"].(string), map[string]any{
			"paid_at": "2025-02-10",
		}, nil)
		require.Equal(t, 200, status, "patch paid_at: %v", resp)
		updated := resp["payment"].(map[string]any)
		require.Contains(t, updated["paid_at"], "2025-02-10")
		require.Equal(t, payment["amount"], updated["amount"])
		require.Equal(t, payment["currency"], updated["currency"])
	}

	status, resp = c.Do("PATCH", s.URL+"/api/v1/payments/"+charge["id"].(string), map[string]any{
		"paid_at": "not-a-date",
	}, nil)
	require.Equal(t, 400, status, "invalid paid_at: %v", resp)
}

// TestPaymentEditFieldsAndRefundConstraints verifies full charge/refund
// editing while keeping subscription ownership immutable and preventing
// financial edits that would invalidate refunds.
func TestPaymentEditFieldsAndRefundConstraints(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)
	status, resp := c.Do("POST", s.URL+"/api/v1/subscriptions", map[string]any{
		"name": "EUR Payment Test Sub", "amount": "10.00", "currency": "EUR",
		"billing_interval": 1, "billing_unit": "month", "start_date": "2025-01-01",
	}, nil)
	require.Equal(t, 201, status, "create subscription: %v", resp)
	subID := resp["subscription"].(map[string]any)["id"].(string)

	status, resp = c.Do("POST", s.URL+"/api/v1/payments", map[string]any{
		"subscription_id": subID, "amount": "100.00", "currency": "EUR",
		"paid_at": "2025-02-01", "exchange_rate": "1.10",
	}, nil)
	require.Equal(t, 201, status, "create charge: %v", resp)
	charge := resp["payment"].(map[string]any)
	chargeID := charge["id"].(string)

	status, resp = c.Do("PATCH", s.URL+"/api/v1/payments/"+chargeID, map[string]any{
		"amount": "120.00", "paid_at": "2025-02-02",
	}, nil)
	require.Equal(t, 200, status, "edit charge: %v", resp)
	updated := resp["payment"].(map[string]any)
	require.Equal(t, "120", updated["amount"])
	require.Equal(t, "1.1", updated["exchange_rate"])
	require.Equal(t, "132", updated["base_amount"])
	require.Contains(t, updated["paid_at"], "2025-02-02")
	require.Equal(t, subID, updated["subscription_id"])

	status, resp = c.Do("PATCH", s.URL+"/api/v1/payments/"+chargeID, map[string]any{
		"exchange_rate": "1.50",
	}, nil)
	require.Equal(t, 400, status, "exchange rate must not be editable: %v", resp)

	status, resp = c.Do("PATCH", s.URL+"/api/v1/payments/"+chargeID, map[string]any{
		"currency": "USD",
	}, nil)
	require.Equal(t, 400, status, "currency must not be editable: %v", resp)

	status, resp = c.Do("POST", s.URL+"/api/v1/payments/refunds", map[string]any{
		"parent_payment_id": chargeID, "amount": "20.00", "paid_at": "2025-02-03",
	}, nil)
	require.Equal(t, 201, status, "refund: %v", resp)
	refund := resp["payment"].(map[string]any)
	refundID := refund["id"].(string)

	// Refund amount stays within the parent's refundable remainder.
	status, resp = c.Do("PATCH", s.URL+"/api/v1/payments/"+refundID, map[string]any{
		"amount": "30.00",
	}, nil)
	require.Equal(t, 200, status, "edit refund amount: %v", resp)
	require.Equal(t, "30", resp["payment"].(map[string]any)["amount"])

	status, resp = c.Do("PATCH", s.URL+"/api/v1/payments/"+refundID, map[string]any{
		"amount": "130.00",
	}, nil)
	require.Equal(t, 400, status, "refund above remainder: %v", resp)

	status, resp = c.Do("PATCH", s.URL+"/api/v1/payments/"+refundID, map[string]any{
		"currency": "USD",
	}, nil)
	require.Equal(t, 400, status, "refund currency is inherited: %v", resp)

	// A charge with refunds keeps its financial snapshot.
	status, resp = c.Do("PATCH", s.URL+"/api/v1/payments/"+chargeID, map[string]any{
		"amount": "110.00",
	}, nil)
	require.Equal(t, 400, status, "charge amount with refunds: %v", resp)
}

// TestPaymentRefundRules covers the v1.1 refund model.
func TestPaymentRefundRules(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)
	subID := createSubscription(t, c, s)
	charge := createCharge(t, c, s, subID)
	chargeID := charge["id"].(string)

	// Refund a part.
	status, resp := c.Do("POST", s.URL+"/api/v1/payments/refunds", map[string]any{
		"parent_payment_id": chargeID, "amount": "100.00", "paid_at": "2025-02-15",
		"transaction_id": "refund-txn-1",
	}, nil)
	require.Equal(t, 201, status, "body: %v", resp)
	refund := resp["payment"].(map[string]any)
	require.Equal(t, "refund", refund["record_type"])
	require.Equal(t, "USD", refund["currency"])
	require.Equal(t, "refund-txn-1", refund["transaction_id"])
	// Refund inherits the charge's exchange snapshot.
	require.Equal(t, "1", refund["exchange_rate"])
	require.Equal(t, "100", refund["base_amount"])
	// …and its subscription, so the UI shows the service instead of
	// "not linked" and the category breakdown stays correct.
	require.Equal(t, subID, refund["subscription_id"])

	// Over-refunding the remainder is rejected: 289 - 100 = 189 left.
	status, resp = c.Do("POST", s.URL+"/api/v1/payments/refunds", map[string]any{
		"parent_payment_id": chargeID, "amount": "190.00", "paid_at": "2025-02-20",
	}, nil)
	require.Equal(t, 409, status, "over-refund: %v", resp)

	// Refunding the exact remainder works.
	status, resp = c.Do("POST", s.URL+"/api/v1/payments/refunds", map[string]any{
		"parent_payment_id": chargeID, "amount": "189.00", "paid_at": "2025-02-25",
	}, nil)
	require.Equal(t, 201, status, "body: %v", resp)

	// Filtering by subscription returns the charge and both refunds.
	status, resp = c.Do("GET", s.URL+"/api/v1/payments?subscription_id="+subID, nil, nil)
	require.Equal(t, 200, status, "list by subscription: %v", resp)
	require.Equal(t, 3, int(resp["total"].(float64)), "charge + 2 refunds")

	// Now nothing is left.
	status, resp = c.Do("POST", s.URL+"/api/v1/payments/refunds", map[string]any{
		"parent_payment_id": chargeID, "amount": "0.01", "paid_at": "2025-02-26",
	}, nil)
	require.Equal(t, 409, status, "fully refunded: %v", resp)

	// A refund cannot be refunded.
	refundID := refund["id"].(string)
	status, resp = c.Do("POST", s.URL+"/api/v1/payments/refunds", map[string]any{
		"parent_payment_id": refundID, "amount": "1.00", "paid_at": "2025-03-01",
	}, nil)
	require.Equal(t, 400, status, "refund of refund: %v", resp)

	// Deleting a charge with refunds is refused.
	status, resp = c.Do("DELETE", s.URL+"/api/v1/payments/"+chargeID, nil, nil)
	require.Equal(t, 409, status, "delete charge with refunds: %v", resp)
}

// TestPaymentDelete covers the permanent delete path.
func TestPaymentDelete(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)
	subID := createSubscription(t, c, s)

	charge := createCharge(t, c, s, subID)
	id := charge["id"].(string)

	// List includes it.
	status, resp := c.Do("GET", s.URL+"/api/v1/payments", nil, nil)
	require.Equal(t, 200, status)
	require.Equal(t, 1, int(resp["total"].(float64)))

	// Delete removes it from the database, list and detail.
	status, resp = c.Do("DELETE", s.URL+"/api/v1/payments/"+id, nil, nil)
	require.Equal(t, 200, status, "delete: %v", resp)
	require.Equal(t, "deleted", resp["status"])
	var rows int64
	require.NoError(t, s.DB.Raw(
		"SELECT count(*) FROM cadence_subscription_bill WHERE id = ?", id,
	).Scan(&rows).Error)
	require.Zero(t, rows, "deleted payment must not remain in the database")
	status, resp = c.Do("GET", s.URL+"/api/v1/payments/"+id, nil, nil)
	require.Equal(t, 404, status, "deleted detail: %v", resp)
	status, resp = c.Do("GET", s.URL+"/api/v1/payments", nil, nil)
	require.Equal(t, 200, status)
	require.Equal(t, 0, int(resp["total"].(float64)))

	// Double delete -> 404.
	status, _ = c.Do("DELETE", s.URL+"/api/v1/payments/"+id, nil, nil)
	require.Equal(t, 404, status)
}

// Refunds are deleted individually; a charge becomes deletable once its
// refunds are gone.
func TestPaymentDeleteRefundAndCharge(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)
	subID := createSubscription(t, c, s)
	chargeID := createCharge(t, c, s, subID)["id"].(string)

	status, body := c.Do("POST", s.URL+"/api/v1/payments/refunds", map[string]any{
		"parent_payment_id": chargeID, "amount": "5.00", "paid_at": "2025-03-01",
	}, nil)
	require.Equal(t, 201, status, "refund: %v", body)
	refundID := body["payment"].(map[string]any)["id"].(string)

	status, body = c.Do("DELETE", s.URL+"/api/v1/payments/"+chargeID, nil, nil)
	require.Equal(t, 409, status, "charge with refund: %v", body)

	status, body = c.Do("DELETE", s.URL+"/api/v1/payments/"+refundID, nil, nil)
	require.Equal(t, 200, status, "delete refund: %v", body)
	status, body = c.Do("DELETE", s.URL+"/api/v1/payments/"+chargeID, nil, nil)
	require.Equal(t, 200, status, "delete charge after refund: %v", body)

	var rows int64
	require.NoError(t, s.DB.Raw(
		"SELECT count(*) FROM cadence_subscription_bill WHERE id IN (?, ?)",
		chargeID, refundID,
	).Scan(&rows).Error)
	require.Zero(t, rows)
}

// TestPaymentListFilteringAndIsolation covers list conventions and the
// §11 top-priority isolation requirement.
func TestPaymentListFilteringAndIsolation(t *testing.T) {
	s := testsupport.NewServer(t)
	alice, _ := testsupport.RegisterUser(t, s)
	subA := createSubscription(t, alice, s)
	pa := createCharge(t, alice, s, subA)

	// Bob never reaches Alice's payment.
	bob, _ := testsupport.RegisterUser(t, s)
	status, resp := bob.Do("GET", s.URL+"/api/v1/payments/"+pa["id"].(string), nil, nil)
	require.Equal(t, 404, status, "foreign GET: %v", resp)
	status, resp = bob.Do("PATCH", s.URL+"/api/v1/payments/"+pa["id"].(string), map[string]any{"notes": "hax"}, nil)
	require.Equal(t, 404, status, "foreign PATCH: %v", resp)
	status, resp = bob.Do("DELETE", s.URL+"/api/v1/payments/"+pa["id"].(string), nil, nil)
	require.Equal(t, 404, status, "foreign DELETE: %v", resp)
	status, resp = bob.Do("POST", s.URL+"/api/v1/payments/refunds", map[string]any{
		"parent_payment_id": pa["id"].(string), "amount": "1.00", "paid_at": "2025-03-01",
	}, nil)
	require.Equal(t, 404, status, "foreign refund: %v", resp)
	status, resp = bob.Do("GET", s.URL+"/api/v1/payments", nil, nil)
	require.Equal(t, 200, status)
	require.Equal(t, 0, int(resp["total"].(float64)))

	// Alice's list filters by subscription and record_type.
	status, resp = alice.Do("GET", s.URL+"/api/v1/payments?subscription_id="+subA, nil, nil)
	require.Equal(t, 200, status)
	require.Equal(t, 1, int(resp["total"].(float64)))

	status, resp = alice.Do("GET", s.URL+"/api/v1/payments?record_type=refund", nil, nil)
	require.Equal(t, 200, status)
	require.Equal(t, 0, int(resp["total"].(float64)))

	status, resp = alice.Do("GET", s.URL+"/api/v1/payments?record_type=bogus", nil, nil)
	require.Equal(t, 400, status, "bad record_type: %v", resp)

	// Validation errors.
	status, resp = alice.Do("POST", s.URL+"/api/v1/payments", map[string]any{
		"amount": "0", "currency": "USD", "paid_at": "2025-01-01",
	}, nil)
	require.Equal(t, 400, status, "zero amount: %v", resp)

	status, resp = alice.Do("POST", s.URL+"/api/v1/payments", map[string]any{
		"amount": "5.00", "currency": "usd1", "paid_at": "2025-01-01",
	}, nil)
	require.Equal(t, 400, status, "bad currency: %v", resp)

	status, resp = alice.Do("POST", s.URL+"/api/v1/payments", map[string]any{
		"amount": "5.00", "currency": "USD", "paid_at": "not-a-date",
	}, nil)
	require.Equal(t, 400, status, "bad paid_at: %v", resp)
}

// TestRefundConcurrentDoesNotExceedCharge is the financial-invariant
// race test (v1.1 §4.7: refunds never exceed the charge): two sessions
// concurrently try to refund the FULL charge amount; exactly one must
// win, the other must get a 409 — never two 201s.
func TestRefundConcurrentDoesNotExceedCharge(t *testing.T) {
	s := testsupport.NewServer(t)
	alice1, userName := testsupport.RegisterUser(t, s)
	alice2 := testsupport.LoginUser(t, s, userName)

	subID := createSubscription(t, alice1, s)
	charge := createCharge(t, alice1, s, subID)
	chargeID := charge["id"].(string)

	const attempts = 6
	for round := 0; round < attempts; round++ {
		charge = createCharge(t, alice1, s, subID)
		chargeID = charge["id"].(string)

		start := make(chan struct{})
		results := make(chan int, 2)
		var wg sync.WaitGroup
		refund := func(c *testsupport.Client) {
			defer wg.Done()
			<-start
			status, _, err := c.DoUnchecked("POST", s.URL+"/api/v1/payments/refunds", map[string]any{
				"parent_payment_id": chargeID,
				"amount":            "289.00",
				"paid_at":           "2025-02-01",
			}, nil)
			if err != nil {
				t.Errorf("refund request failed: %v", err)
				results <- 0
				return
			}
			results <- status
		}
		wg.Add(2)
		go refund(alice1)
		go refund(alice2)
		close(start)
		wg.Wait()
		close(results)

		wins, conflicts := 0, 0
		for st := range results {
			switch st {
			case 201:
				wins++
			case 409:
				conflicts++
			default:
				t.Fatalf("unexpected refund status %d (round %d)", st, round)
			}
		}
		require.Equal(t, 1, wins, "round %d: both concurrent refunds succeeded — refund invariant broken", round)
		require.Equal(t, 1, conflicts, "round %d", round)
	}
}
