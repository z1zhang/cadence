package config_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"cadence/internal/platform/config"
)

// The rename to CADENCE_* keeps old SUBTRACK_* names working, and the new
// prefix wins when both are present.
func TestEnvPrefersCadenceAndFallsBackToLegacy(t *testing.T) {
	t.Setenv("SUBTRACK_PROBE", "legacy")
	t.Setenv("CADENCE_PROBE", "")
	require.Equal(t, "legacy", config.Env("PROBE"))

	t.Setenv("CADENCE_PROBE", "current")
	require.Equal(t, "current", config.Env("PROBE"))

	require.Empty(t, config.Env("NOT_SET_ANYWHERE"))
}
