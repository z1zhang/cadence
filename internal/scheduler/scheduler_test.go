//go:build integration

package scheduler_test

import (
	"context"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cadence/internal/platform/config"
	"cadence/internal/platform/database"
	"cadence/internal/scheduler"
)

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))
}

func newTestScheduler() *scheduler.Scheduler {
	s := scheduler.New(testLogger(), nil)
	s.LeaderRetry = 100 * time.Millisecond
	s.Register("noop", "does nothing", time.Hour, func(context.Context, scheduler.Config) (string, error) {
		return "ok", nil
	})
	return s
}

// TestElectionUnderAdvisoryLock: exactly one process runs the jobs; a
// standby takes over once the leader goes away (a standby that never
// retried would leave the deployment without a runner).
func TestElectionUnderAdvisoryLock(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	dbURL, err := config.DatabaseURLFromEnv()
	require.NoError(t, err)
	require.NotEmpty(t, dbURL, "CADENCE_DATABASE_HOST is not set")
	pool, err := database.New(ctx, database.Config{URL: dbURL, MaxConns: 4})
	require.NoError(t, err)
	defer pool.Close()

	first := newTestScheduler()
	first.Start(ctx, pool, true)
	require.Equal(t, scheduler.StateLeader, first.State())

	second := newTestScheduler()
	second.Start(ctx, pool, true)
	require.Equal(t, scheduler.StateStandby, second.State(), "a second scheduler must not tick")

	// The leader dies: the standby must notice and promote itself.
	first.Stop(ctx)
	require.Eventually(t, func() bool {
		return second.State() == scheduler.StateLeader
	}, 5*time.Second, 50*time.Millisecond, "standby promotes after the leader stops")
	second.Stop(ctx)

	// With the lock released, a fresh scheduler becomes leader at once.
	third := newTestScheduler()
	third.Start(ctx, pool, true)
	require.Equal(t, scheduler.StateLeader, third.State())
	third.Stop(ctx)
}

// TestJobsDisabledState: with jobs disabled the scheduler reports it and
// never runs anything.
func TestJobsDisabledState(t *testing.T) {
	s := scheduler.New(testLogger(), nil)
	ran := false
	s.Register("noop", "does nothing", time.Hour, func(context.Context, scheduler.Config) (string, error) {
		ran = true
		return "", nil
	})
	s.Start(context.Background(), nil, false)
	time.Sleep(50 * time.Millisecond)
	require.Equal(t, scheduler.StateDisabled, s.State())
	require.False(t, ran)
}
