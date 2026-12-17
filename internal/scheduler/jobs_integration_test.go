//go:build integration

package scheduler_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"cadence/internal/testsupport"
)

// TestJobsEndpoint: the settings page reads this; it must list the two
// registered jobs even when this process does not run them.
func TestJobsEndpoint(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)

	status, body := c.Do("GET", s.URL+"/api/v1/jobs", nil, nil)
	require.Equal(t, 200, status, "jobs: %v", body)
	require.Equal(t, "disabled", body["state"], "tests start with jobs disabled")

	jobs := body["jobs"].([]any)
	require.Len(t, jobs, 2)

	byName := map[string]map[string]any{}
	for _, raw := range jobs {
		job := raw.(map[string]any)
		byName[job["name"].(string)] = job
		require.GreaterOrEqual(t, job["interval_seconds"], float64(10), "interval is configured")
		require.NotEmpty(t, job["description"])
	}
	require.Contains(t, byName, "reminders")
	require.Contains(t, byName, "exchange-sync")
	require.Equal(t, "00:00", byName["exchange-sync"]["daily_at"], "exchange sync defaults to UTC midnight")
	require.Nil(t, byName["reminders"]["last_run_at"], "nothing ran yet")

	// Manual run updates the last-run bookkeeping.
	status, body = c.Do("POST", s.URL+"/api/v1/jobs/exchange-sync/run", nil, nil)
	require.Equal(t, 200, status, "run: %v", body)
	job := body["job"].(map[string]any)
	require.NotNil(t, job["last_run_at"])
	require.Nil(t, job["last_error"])
	require.GreaterOrEqual(t, job["last_duration_ms"], float64(0))

	// Unknown job names are a validation error, not a 500.
	status, body = c.Do("POST", s.URL+"/api/v1/jobs/nope/run", nil, nil)
	require.Equal(t, 400, status, "unknown job: %v", body)
}

// TestJobScheduleUpdate: the automation page edits the persisted schedule.
func TestJobScheduleUpdate(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)

	// Schedules are global (one scheduler per deployment): restore them so
	// other tests keep a predictable starting point.
	t.Cleanup(func() {
		_, _ = c.Do("PATCH", s.URL+"/api/v1/jobs/reminders", map[string]any{"interval_seconds": 60}, nil)
		_, _ = c.Do("PATCH", s.URL+"/api/v1/jobs/exchange-sync", map[string]any{"daily_at": "00:00"}, nil)
	})

	status, body := c.Do("PATCH", s.URL+"/api/v1/jobs/reminders", map[string]any{
		"interval_seconds": 300,
	}, nil)
	require.Equal(t, 200, status, "update: %v", body)
	job := body["job"].(map[string]any)
	require.Equal(t, float64(300), job["interval_seconds"])

	// Out-of-range intervals are rejected.
	status, body = c.Do("PATCH", s.URL+"/api/v1/jobs/reminders", map[string]any{
		"interval_seconds": 5,
	}, nil)
	require.Equal(t, 400, status, "too small: %v", body)

	// Exchange sync takes a daily time of day (UTC).
	status, body = c.Do("PATCH", s.URL+"/api/v1/jobs/exchange-sync", map[string]any{
		"daily_at": "03:30",
	}, nil)
	require.Equal(t, 200, status, "daily_at: %v", body)
	require.Equal(t, "03:30", body["job"].(map[string]any)["daily_at"])

	status, body = c.Do("PATCH", s.URL+"/api/v1/jobs/exchange-sync", map[string]any{
		"daily_at": "25:00",
	}, nil)
	require.Equal(t, 400, status, "bad clock: %v", body)

	// Unknown jobs and empty updates are validation errors.
	status, _ = c.Do("PATCH", s.URL+"/api/v1/jobs/nope", map[string]any{"interval_seconds": 60}, nil)
	require.Equal(t, 400, status)
	status, _ = c.Do("PATCH", s.URL+"/api/v1/jobs/reminders", map[string]any{}, nil)
	require.Equal(t, 400, status)
}

// TestJobsRequireLogin: the endpoint is behind auth like everything else.
func TestJobsRequireLogin(t *testing.T) {
	s := testsupport.NewServer(t)

	status, _ := testsupport.NewClient(t).Do("GET", s.URL+"/api/v1/jobs", nil, nil)
	require.Equal(t, 401, status)
}
