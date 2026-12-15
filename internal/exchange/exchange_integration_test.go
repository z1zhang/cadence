//go:build integration

package exchange_test

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"cadence/internal/testsupport"
)

// fakeErAPI serves the er-api shape the erapi driver consumes.
func fakeErAPI(hits *int32) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(hits, 1)
		if r.URL.Path != "/latest/USD" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"result":"success","base_code":"USD","rates":{"USD":1,"CNY":7.15}}`))
	}))
}

// TestManualJobRunForcesSync: "立即执行" must fetch again even though the
// source already synced today; the scheduled tick keeps the daily filter.
func TestManualJobRunForcesSync(t *testing.T) {
	s := testsupport.NewServer(t)
	c, userName := testsupport.RegisterUser(t, s)

	var hits int32
	fake := fakeErAPI(&hits)
	defer fake.Close()

	// The sync only fetches configured currencies (base excluded).
	for _, code := range []string{"CNY"} {
		status, body := c.Do("POST", s.URL+"/api/v1/currencies", map[string]any{"code": code}, nil)
		require.Contains(t, []int{200, 201}, status, "configure currency: %v", body)
	}

	// New workspaces get seeded sources; disable those so the manual run
	// only touches the fake one (and never the real network).
	status, body := c.Do("GET", s.URL+"/api/v1/data-sources?kind=exchange_rate", nil, nil)
	require.Equal(t, 200, status, "list sources: %v", body)
	for _, raw := range body["data_sources"].([]any) {
		src := raw.(map[string]any)
		if src["enabled"] == true {
			st, b := c.Do("PATCH", s.URL+"/api/v1/data-sources/"+src["id"].(string), map[string]any{
				"enabled": false,
			}, nil)
			require.Equal(t, 200, st, "disable seeded source: %v", b)
		}
	}

	status, body = c.Do("POST", s.URL+"/api/v1/data-sources", map[string]any{
		"kind": "exchange_rate", "driver": "erapi", "name": "Manual",
		"config": map[string]any{"base_url": fake.URL, "timeout_ms": "3000"},
	}, nil)
	require.Equal(t, 201, status, "create source: %v", body)
	sourceID := body["data_source"].(map[string]any)["id"].(string)

	status, body = c.Do("POST", s.URL+"/api/v1/data-sources/"+sourceID+"/enable", nil, nil)
	require.Equal(t, 200, status, "enable: %v", body)

	// First sync marks the source as synced today.
	status, body = c.Do("POST", s.URL+"/api/v1/data-sources/"+sourceID+"/sync", nil, nil)
	require.Equal(t, 200, status, "first sync: %v", body)
	require.Equal(t, int32(1), atomic.LoadInt32(&hits))

	// The scheduled pass would skip it (already synced today)…
	status, body = c.Do("POST", s.URL+"/api/v1/jobs/exchange-sync/run", nil, nil)
	require.Equal(t, 200, status, "manual run: %v", body)
	job := body["job"].(map[string]any)
	require.Equal(t, "forced=1", job["last_detail"], "manual run forces the sync")
	require.Equal(t, int32(2), atomic.LoadInt32(&hits), "provider must be called again")
	require.Nil(t, job["last_error"])

	// …and same-day imports overwrite rather than append: one row per
	// currency per day, with the newest value.
	var rows int64
	err := s.DB.Raw(`
		SELECT count(*) FROM cadence_exchange_rate r
		JOIN cadence_workspace w ON w.id = r.workspace_id
		JOIN cadence_workspace_member m ON m.workspace_id = w.id
		JOIN "cadence_user" u ON u.id = m.user_id
		WHERE u.user_name = ?`, userName).Scan(&rows).Error
	require.NoError(t, err)
	require.Equal(t, int64(1), rows, "same-day import overwrites the row")
}
