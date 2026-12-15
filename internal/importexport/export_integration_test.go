//go:build integration

package importexport_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"cadence/internal/testsupport"
)

func TestExportFullWorkspaceSnapshot(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)

	// Seed: one subscription + one payment.
	status, resp := c.Do("POST", s.URL+"/api/v1/subscriptions", map[string]any{
		"name": "Export Sub", "amount": "15.50", "currency": "USD",
		"billing_interval": 1, "billing_unit": "month", "start_date": "2026-10-01",
	}, nil)
	require.Equal(t, 201, status, "body: %v", resp)
	subID := resp["subscription"].(map[string]any)["id"].(string)

	status, resp = c.Do("POST", s.URL+"/api/v1/payments", map[string]any{
		"subscription_id": subID, "amount": "15.50", "currency": "USD", "paid_at": "2026-10-01",
		"billing_period_start": "2026-10-01", "billing_period_end": "2026-11-01",
	}, nil)
	require.Equal(t, 201, status, "body: %v", resp)

	// Export.
	status, resp = c.Do("GET", s.URL+"/api/v1/import-export/export", nil, nil)
	require.Equal(t, 200, status, "body: %v", resp)

	// The response is JSON with exact string amounts.
	raw, err := json.Marshal(resp)
	require.NoError(t, err)
	var doc struct {
		FormatVersion int `json:"format_version"`
		Workspace     struct {
			BaseCurrency string `json:"base_currency"`
		} `json:"workspace"`
		Categories    []map[string]any `json:"categories"`
		Subscriptions []map[string]any `json:"subscriptions"`
		Payments      []map[string]any `json:"payments"`
	}
	require.NoError(t, json.Unmarshal(raw, &doc))
	require.Equal(t, 1, doc.FormatVersion)
	require.Equal(t, "USD", doc.Workspace.BaseCurrency)
	require.Len(t, doc.Categories, 18, "default categories exported (9 per scope)")
	require.Len(t, doc.Subscriptions, 1)
	require.Equal(t, "15.5", doc.Subscriptions[0]["amount"])
	require.Equal(t, false, doc.Subscriptions[0]["permanent"])
	require.Len(t, doc.Payments, 1)
	require.Equal(t, "15.5", doc.Payments[0]["amount"])
	require.Equal(t, subID, doc.Payments[0]["subscription_id"])
	require.Contains(t, doc.Payments[0]["billing_period_start"], "2026-10-01")
	require.Contains(t, doc.Payments[0]["billing_period_end"], "2026-11-01")
}
