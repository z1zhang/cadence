package recurrence

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

// utc returns a UTC date at 09:00 — the standard test clock.
func utc(year int, month time.Month, day int) time.Time {
	return time.Date(year, month, day, 9, 0, 0, 0, time.UTC)
}

func TestParseUnit(t *testing.T) {
	for _, s := range []string{"day", "week", "month", "year"} {
		if _, err := ParseUnit(s); err != nil {
			t.Errorf("ParseUnit(%q): %v", s, err)
		}
	}
	for _, s := range []string{"", "months", "Day", "quarter", "1"} {
		if _, err := ParseUnit(s); err == nil {
			t.Errorf("ParseUnit(%q) err = nil, want error", s)
		}
	}
}

func TestCycleValidate(t *testing.T) {
	if err := (Cycle{1, UnitMonth}).Validate(); err != nil {
		t.Errorf("valid cycle: %v", err)
	}
	if err := (Cycle{0, UnitMonth}).Validate(); err == nil {
		t.Error("interval 0: err = nil, want error")
	}
	if err := (Cycle{1, "quarter"}).Validate(); err == nil {
		t.Error("unit quarter: err = nil, want error")
	}
}

// TestNthMonthEndClamping is the plan's core requirement: Jan 31 monthly
// must clamp to Feb 28/29 and then RETURN to day 31 — the anchor never
// drifts.
func TestNthMonthEndClamping(t *testing.T) {
	tests := []struct {
		anchor time.Time
		k      int
		want   time.Time
	}{
		{utc(2025, 1, 31), 1, utc(2025, 2, 28)}, // non-leap
		{utc(2025, 1, 31), 2, utc(2025, 3, 31)}, // anchor restored
		{utc(2025, 1, 31), 3, utc(2025, 4, 30)},
		{utc(2025, 1, 31), 5, utc(2025, 6, 30)},
		{utc(2025, 8, 31), 1, utc(2025, 9, 30)},
		{utc(2025, 8, 31), 2, utc(2025, 10, 31)},
		{utc(2024, 1, 31), 1, utc(2024, 2, 29)}, // leap year
		{utc(2024, 2, 29), 1, utc(2024, 3, 29)}, // Feb 29 anchor, monthly
		{utc(2025, 1, 30), 1, utc(2025, 2, 28)},
	}
	monthly := Cycle{1, UnitMonth}
	for _, tc := range tests {
		got := Nth(tc.anchor, monthly, tc.k)
		if !got.Equal(tc.want) {
			t.Errorf("Nth(%s, monthly, %d) = %s, want %s",
				tc.anchor.Format("2006-01-02"), tc.k, got.Format("2006-01-02"), tc.want.Format("2006-01-02"))
		}
	}
}

// TestNthYearlyLeapDay: a yearly subscription starting Feb 29 must land
// on Feb 29 again in the next leap year.
func TestNthYearlyLeapDay(t *testing.T) {
	anchor := utc(2024, 2, 29)
	yearly := Cycle{1, UnitYear}
	tests := []struct {
		k    int
		want time.Time
	}{
		{1, utc(2025, 2, 28)},
		{2, utc(2026, 2, 28)},
		{3, utc(2027, 2, 28)},
		{4, utc(2028, 2, 29)}, // leap again — anchor day returns
	}
	for _, tc := range tests {
		got := Nth(anchor, yearly, tc.k)
		if !got.Equal(tc.want) {
			t.Errorf("Nth(Feb29, yearly, %d) = %s, want %s", tc.k, got.Format("2006-01-02"), tc.want.Format("2006-01-02"))
		}
	}
}

func TestNthQuarterlyAndSemiannual(t *testing.T) {
	quarterly := Cycle{3, UnitMonth}
	anchor := utc(2025, 1, 31)
	// Theoretical dates: Apr 31 → Apr 30, Jul 31, Oct 31, Jan 31.
	for k, wantDay := range map[int]int{1: 30, 2: 31, 3: 31, 4: 31} {
		wantMonth := time.Month(1 + 3*k)
		wantYear := 2025
		if wantMonth > 12 {
			wantMonth -= 12
			wantYear++
		}
		got := Nth(anchor, quarterly, k)
		want := time.Date(wantYear, wantMonth, wantDay, 9, 0, 0, 0, time.UTC)
		if !got.Equal(want) {
			t.Errorf("Nth(Jan31, quarterly, %d) = %s, want %s", k, got.Format("2006-01-02"), want.Format("2006-01-02"))
		}
	}

	semi := Cycle{6, UnitMonth}
	got := Nth(utc(2025, 1, 31), semi, 1)
	if want := utc(2025, 7, 31); !got.Equal(want) {
		t.Errorf("Nth(Jan31, semiannual, 1) = %s, want %s", got.Format("2006-01-02"), want.Format("2006-01-02"))
	}
}

func TestNthDayAndWeek(t *testing.T) {
	daily := Cycle{1, UnitDay}
	got := Nth(utc(2025, 2, 27), daily, 2)
	if want := utc(2025, 3, 1); !got.Equal(want) {
		t.Errorf("daily: got %s, want %s (no month emulation)", got, want)
	}

	weekly := Cycle{2, UnitWeek}
	got = Nth(utc(2025, 1, 1), weekly, 1)
	if want := utc(2025, 1, 15); !got.Equal(want) {
		t.Errorf("biweekly: got %s, want %s", got, want)
	}
}

func TestNext(t *testing.T) {
	monthly := Cycle{1, UnitMonth}
	anchor := utc(2025, 1, 31)

	// t exactly on an occurrence: strictly after means the next one.
	got := Next(anchor, monthly, utc(2025, 2, 28))
	if want := utc(2025, 3, 31); !got.Equal(want) {
		t.Errorf("Next(on occurrence) = %s, want %s", got.Format("2006-01-02"), want.Format("2006-01-02"))
	}

	// t between occurrences.
	got = Next(anchor, monthly, utc(2025, 3, 10))
	if want := utc(2025, 3, 31); !got.Equal(want) {
		t.Errorf("Next(mid-month) = %s, want %s", got.Format("2006-01-02"), want.Format("2006-01-02"))
	}

	// t before the anchor: first occurrence.
	got = Next(anchor, monthly, utc(2024, 6, 1))
	if want := utc(2025, 2, 28); !got.Equal(want) {
		t.Errorf("Next(before anchor) = %s, want %s", got.Format("2006-01-02"), want.Format("2006-01-02"))
	}

	// t far in the future of the anchor.
	got = Next(utc(2020, 1, 31), monthly, utc(2026, 11, 4))
	if want := utc(2026, 11, 30); !got.Equal(want) {
		t.Errorf("Next(far) = %s, want %s", got.Format("2006-01-02"), want.Format("2006-01-02"))
	}

	// t one nanosecond before an occurrence.
	got = Next(anchor, monthly, utc(2025, 2, 28).Add(-time.Nanosecond))
	if want := utc(2025, 2, 28); !got.Equal(want) {
		t.Errorf("Next(ns before) = %s, want %s", got.Format("2006-01-02"), want.Format("2006-01-02"))
	}
}

// TestNoAnchorDriftAcrossYears: 24 consecutive monthly occurrences from
// a Jan 31 anchor must keep alternating month-end / day-31 forever.
func TestNoAnchorDriftAcrossYears(t *testing.T) {
	monthly := Cycle{1, UnitMonth}
	anchor := utc(2025, 1, 31)
	var prev time.Time
	for k := 1; k <= 24; k++ {
		occ := Nth(anchor, monthly, k)
		if k > 1 {
			if diff := occ.Sub(prev); diff < 20*24*time.Hour || diff > 32*24*time.Hour {
				t.Fatalf("occurrence %d (%s) is %.1f days after previous — drift detected", k, occ, diff.Hours()/24)
			}
		}
		// Long months keep day 31, short months clamp.
		days := daysIn(occ.Year(), occ.Month())
		if occ.Day() != 31 && occ.Day() != days {
			t.Errorf("occurrence %d: day %d is neither 31 nor month-end %d", k, occ.Day(), days)
		}
		prev = occ
	}
}

func TestOccurrences(t *testing.T) {
	monthly := Cycle{1, UnitMonth}
	anchor := utc(2025, 1, 31)

	got := Occurrences(anchor, monthly, utc(2025, 2, 1), utc(2025, 5, 1))
	wantDays := []time.Time{utc(2025, 2, 28), utc(2025, 3, 31), utc(2025, 4, 30)}
	if len(got) != len(wantDays) {
		t.Fatalf("Occurrences len = %d, want %d (%v)", len(got), len(wantDays), got)
	}
	for i, w := range wantDays {
		if !got[i].Equal(w) {
			t.Errorf("Occurrences[%d] = %s, want %s", i, got[i].Format("2006-01-02"), w.Format("2006-01-02"))
		}
	}

	// from exactly on an occurrence is inclusive.
	got = Occurrences(anchor, monthly, utc(2025, 2, 28), utc(2025, 3, 31))
	if len(got) != 1 || !got[0].Equal(utc(2025, 2, 28)) {
		t.Errorf("Occurrences inclusive-from = %v, want [2025-02-28]", got)
	}

	// until exactly on an occurrence is exclusive.
	got = Occurrences(anchor, monthly, utc(2025, 2, 28), utc(2025, 4, 30))
	if len(got) != 2 {
		t.Errorf("Occurrences exclusive-until = %v, want 2 entries", got)
	}

	// empty window.
	if got := Occurrences(anchor, monthly, utc(2025, 5, 1), utc(2025, 5, 1)); got != nil {
		t.Errorf("Occurrences(empty window) = %v, want nil", got)
	}
}

func TestPeriodEnd(t *testing.T) {
	monthly := Cycle{1, UnitMonth}
	// Current period started 2025-02-28 (clamped from a Jan 31 anchor).
	end := PeriodEnd(utc(2025, 1, 31), monthly, utc(2025, 2, 28))
	if want := utc(2025, 3, 31); !end.Equal(want) {
		t.Errorf("PeriodEnd = %s, want %s", end.Format("2006-01-02"), want.Format("2006-01-02"))
	}
}

// TestDSTPreservesWallClock: monthly occurrences crossing a US DST
// transition must stay at the same local wall-clock time.
func TestDSTPreservesWallClock(t *testing.T) {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Skipf("tzdata unavailable: %v", err)
	}
	anchor := time.Date(2026, 2, 14, 9, 0, 0, 0, ny) // EST
	monthly := Cycle{1, UnitMonth}

	// 2026-03-14 is after the spring-forward transition (Mar 8, 2026).
	got := Nth(anchor, monthly, 1)
	if got.Hour() != 9 || got.Minute() != 0 {
		t.Errorf("after spring-forward: wall clock = %02d:%02d, want 09:00", got.Hour(), got.Minute())
	}

	// And back across fall-back (Nov 1, 2026).
	got = Nth(anchor, monthly, 9)
	if got.Month() != time.November || got.Day() != 14 || got.Hour() != 9 {
		t.Errorf("after fall-back: = %s, want 2026-11-14 09:00", got.Format(time.RFC3339))
	}
}

func TestMonthsPerCycle(t *testing.T) {
	tests := []struct {
		cycle Cycle
		want  string
	}{
		{Cycle{1, UnitMonth}, "1"},
		{Cycle{3, UnitMonth}, "3"},
		{Cycle{1, UnitYear}, "12"},
		{Cycle{2, UnitYear}, "24"},
		{Cycle{1, UnitWeek}, "0.22998"}, // 7 / 30.436875
		{Cycle{1, UnitDay}, "0.03285"},  // 1 / 30.436875
	}
	for _, tc := range tests {
		got := MonthsPerCycle(tc.cycle)
		want := decimal.RequireFromString(tc.want)
		// Compare at 5 decimal places — day/week values are periodic.
		if !got.Round(5).Equal(want) {
			t.Errorf("MonthsPerCycle(%v) = %s, want ~%s", tc.cycle, got, tc.want)
		}
	}
}

func TestNormalizeMonthlyAndYearly(t *testing.T) {
	tests := []struct {
		cycle  Cycle
		amount string
		wantM  string
		wantY  string
	}{
		// $120/year = $10/month = $120/year.
		{Cycle{1, UnitYear}, "120", "10", "120"},
		// $30/quarter = $10/month.
		{Cycle{3, UnitMonth}, "30", "10", "120"},
		// $10/month is already monthly.
		{Cycle{1, UnitMonth}, "10", "10", "120"},
		// $60 half-yearly = $10/month.
		{Cycle{6, UnitMonth}, "60", "10", "120"},
	}
	for _, tc := range tests {
		amount := decimal.RequireFromString(tc.amount)
		gotM := NormalizeMonthly(amount, tc.cycle)
		if wantM := decimal.RequireFromString(tc.wantM); !gotM.Equal(wantM) {
			t.Errorf("NormalizeMonthly(%s, %v) = %s, want %s", tc.amount, tc.cycle, gotM, tc.wantM)
		}
		gotY := NormalizeYearly(amount, tc.cycle)
		if wantY := decimal.RequireFromString(tc.wantY); !gotY.Equal(wantY) {
			t.Errorf("NormalizeYearly(%s, %v) = %s, want %s", tc.amount, tc.cycle, gotY, tc.wantY)
		}
	}

	// Weekly keeps full precision; rounding is display-only.
	weekly := decimal.RequireFromString("10")
	gotM := NormalizeMonthly(weekly, Cycle{1, UnitWeek})
	wantM := decimal.RequireFromString("43.48125") // 10 * 30.436875 / 7
	if !gotM.Equal(wantM) {
		t.Errorf("NormalizeMonthly(10, weekly) = %s, want %s (full precision)", gotM, wantM)
	}
}
