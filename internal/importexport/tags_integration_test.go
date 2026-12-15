//go:build integration

package importexport_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"cadence/internal/testsupport"
)

// TestExportImportSubscriptionTags keeps subscription tags in the export
// document and restores them (creating tag dictionary entries as needed).
func TestExportImportSubscriptionTags(t *testing.T) {
	s := testsupport.NewServer(t)
	src, _ := testsupport.RegisterUser(t, s)
	dst, _ := testsupport.RegisterUser(t, s)

	status, body := src.Do("POST", s.URL+"/api/v1/subscriptions", map[string]any{
		"name": "Tagged Sub", "amount": "10.00", "currency": "USD",
		"billing_interval": 1, "billing_unit": "month", "start_date": "2026-06-01",
		"tags": []string{"工作", "共享"},
	}, nil)
	require.Equal(t, 201, status, "create subscription: %v", body)

	status, exported := src.Do("GET", s.URL+"/api/v1/import-export/export", nil, nil)
	require.Equal(t, 200, status, "export: %v", exported)
	subs := exported["subscriptions"].([]any)
	require.Len(t, subs, 1)
	require.ElementsMatch(t, []any{"工作", "共享"}, subs[0].(map[string]any)["tags"])

	payload, err := json.Marshal(exported)
	require.NoError(t, err)
	status, body = dst.Do("POST", s.URL+"/api/v1/import-export/import", json.RawMessage(payload), nil)
	require.Equal(t, 200, status, "import: %v", body)

	status, body = dst.Do("GET", s.URL+"/api/v1/subscriptions", nil, nil)
	require.Equal(t, 200, status, "list subscriptions: %v", body)
	imported := body["subscriptions"].([]any)
	require.Len(t, imported, 1)
	require.ElementsMatch(t, []any{"工作", "共享"}, imported[0].(map[string]any)["tags"])

	// The tag dictionary entries are reusable after import.
	status, body = dst.Do("GET", s.URL+"/api/v1/dictionary?kind=tag", nil, nil)
	require.Equal(t, 200, status, "tags: %v", body)
	require.Len(t, body["items"].([]any), 2)
}
