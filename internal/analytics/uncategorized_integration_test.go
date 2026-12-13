//go:build integration

package analytics_test

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestUncategorizedBucketIsLanguageNeutral: payments without a category
// come back with no id and an empty name, so the UI can label them in the
// user's language instead of receiving a hardcoded English string.
func TestUncategorizedBucketIsLanguageNeutral(t *testing.T) {
	s, c := setup(t)

	status, body := c.Do("POST", s.URL+"/api/v1/payments", map[string]any{
		"amount": "12.00", "currency": "USD", "paid_at": "2026-12-01",
	}, nil)
	require.Equal(t, 201, status, "uncategorized charge: %v", body)

	status, body = c.Do("GET", s.URL+"/api/v1/analytics/overview", nil, nil)
	require.Equal(t, 200, status)

	categories := body["actual"].(map[string]any)["by_category"].([]any)
	require.NotEmpty(t, categories)
	row := categories[0].(map[string]any)
	require.NotContains(t, row, "id", "uncategorized has no category id")
	require.Equal(t, "", row["name"], "the name is left to the client's i18n")
	require.Equal(t, "12.00", row["total"])
}
