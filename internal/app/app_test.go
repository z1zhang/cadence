package app

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestClockReached pins the reminder time-of-day gate: notifications are
// held until the configured UTC clock, while cycle advancement runs on
// every tick regardless.
func TestClockReached(t *testing.T) {
	at := func(h, m int) time.Time {
		return time.Date(2026, 12, 13, h, m, 0, 0, time.UTC)
	}

	cases := []struct {
		now  time.Time
		gate string
		want bool
	}{
		{at(8, 59), "09:00", false},
		{at(9, 0), "09:00", true},
		{at(9, 1), "09:00", true},
		{at(23, 59), "09:00", true},
		{at(0, 0), "00:00", true},
		{at(12, 0), "", true},         // no gate
		{at(12, 0), "nonsense", true}, // fail open
	}
	for _, c := range cases {
		require.Equal(t, c.want, clockReached(c.now, c.gate), "now=%s gate=%q", c.now.Format("15:04"), c.gate)
	}
}
