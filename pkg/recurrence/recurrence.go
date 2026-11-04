// Package recurrence implements SubTrack's billing cycle math.
//
// It is the single source of truth for period arithmetic: subscriptions,
// payment periods, forecasts and reminders all derive dates from here —
// nowhere else may add months or years to a date.
//
// Rules (development plan §4.3 and v1.1 supplement):
//
//   - Cycles are (interval, unit) pairs: 1 month, 3 months, 2 years, …
//   - The anchor date's day-of-month is the fixed anchor. When advancing
//     by k cycles the theoretical date is anchor+k*interval months; if
//     the target month has fewer days, the date is clamped to the last
//     day of that month. The anchor is NOT reset by clamping, so
//     monthly from Jan 31 goes Feb 28 → Mar 31, not Mar 28.
//   - Day and week cycles are plain day arithmetic (no clamping).
//   - Occurrences are always computed from the anchor, never chained
//     from the previous (possibly clamped) occurrence.
//   - Clock time (hour/minute/second) is preserved in the input's
//     location; DST transitions are corrected so the wall-clock reading
//     stays stable (see fixDST).
package recurrence

import (
	"fmt"
	"time"

	"github.com/shopspring/decimal"
)

// Unit is a billing cycle unit.
type Unit string

const (
	UnitDay   Unit = "day"
	UnitWeek  Unit = "week"
	UnitMonth Unit = "month"
	UnitYear  Unit = "year"
)

// Cycle is a billing cycle: every Interval Units.
type Cycle struct {
	Interval int
	Unit     Unit
}

// ParseUnit converts a unit string (as stored in billing_unit) to a Unit.
func ParseUnit(s string) (Unit, error) {
	switch Unit(s) {
	case UnitDay, UnitWeek, UnitMonth, UnitYear:
		return Unit(s), nil
	default:
		return "", fmt.Errorf("invalid billing unit %q", s)
	}
}

// Validate reports whether the cycle can be used.
func (c Cycle) Validate() error {
	if _, err := ParseUnit(string(c.Unit)); err != nil {
		return err
	}
	if c.Interval <= 0 {
		return fmt.Errorf("billing interval must be > 0, got %d", c.Interval)
	}
	return nil
}

// daysIn returns the number of days in the given month.
func daysIn(year int, month time.Month) int {
	// Day 0 of the next month is the last day of this month.
	return time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

// fixDST returns t adjusted so its local wall clock shows the same
// hour as ref, even across DST transitions. time.Date resolves
// nonexistent local times by shifting; we shift back so a 09:00
// billing stays 09:00 local.
func fixDST(t, ref time.Time) time.Time {
	if t.Hour() == ref.Hour() {
		return t
	}
	candidate := t.Add(time.Duration(ref.Hour()-t.Hour()) * time.Hour)
	// Only accept the correction when it restores the hour exactly.
	if candidate.Hour() == ref.Hour() {
		return candidate
	}
	return t
}

// wallDate builds a date in ref's location with the calendar fields
// (year, month, day) and the wall-clock time of ref.
func wallDate(year int, month time.Month, day int, ref time.Time) time.Time {
	t := time.Date(year, month, day, ref.Hour(), ref.Minute(), ref.Second(), ref.Nanosecond(), ref.Location())
	return fixDST(t, ref)
}

// Nth returns the date of the k-th occurrence after anchor (k >= 1).
// Occurrences are computed from the anchor directly, so month-end
// clamping never accumulates drift. k < 1 returns the anchor itself.
func Nth(anchor time.Time, c Cycle, k int) time.Time {
	if k < 1 {
		return anchor
	}
	switch c.Unit {
	case UnitDay:
		return anchor.AddDate(0, 0, k*c.Interval)
	case UnitWeek:
		return anchor.AddDate(0, 0, 7*k*c.Interval)
	case UnitMonth:
		return addMonths(anchor, k*c.Interval)
	case UnitYear:
		return addMonths(anchor, 12*k*c.Interval)
	default:
		return anchor
	}
}

// addMonths returns ref advanced by n months, clamping the day to the
// target month's last day while keeping ref's day-of-month as the
// anchor (clamping does not reset the anchor — see the package docs).
func addMonths(ref time.Time, n int) time.Time {
	// months are 1-based; convert to 0-based total for the arithmetic.
	totalMonth := ref.Year()*12 + int(ref.Month()) - 1 + n
	targetYear := totalMonth / 12
	targetMonth := time.Month(totalMonth%12 + 1)

	day := ref.Day()
	if last := daysIn(targetYear, targetMonth); day > last {
		day = last
	}
	return wallDate(targetYear, targetMonth, day, ref)
}

// Next returns the first occurrence strictly after t.
// anchor is the subscription's anchor date (start date, or the date of
// the most recent manual reset).
func Next(anchor time.Time, c Cycle, t time.Time) time.Time {
	k := estimateK(anchor, c, t)

	// Walk back to the last occurrence at or before t (k = 0 means the
	// anchor itself).
	for k > 0 && Nth(anchor, c, k).After(t) {
		k--
	}
	// Walk forward past t.
	for !Nth(anchor, c, k+1).After(t) {
		k++
	}
	return Nth(anchor, c, k+1)
}

// estimateK guesses an occurrence index at or near t; Next corrects the
// guess, so this only needs to be approximately right.
func estimateK(anchor time.Time, c Cycle, t time.Time) int {
	if t.Before(anchor) {
		return 0
	}
	var cyclesBetween int
	switch c.Unit {
	case UnitDay:
		cyclesBetween = int(t.Sub(anchor).Hours()/24) / c.Interval
	case UnitWeek:
		cyclesBetween = int(t.Sub(anchor).Hours()/24/7) / c.Interval
	case UnitMonth:
		cyclesBetween = monthDiff(anchor, t) / c.Interval
	case UnitYear:
		cyclesBetween = monthDiff(anchor, t) / (12 * c.Interval)
	}
	if cyclesBetween < 1 {
		return 1
	}
	return cyclesBetween
}

// monthDiff is the number of whole months from a to b, floored at 0.
func monthDiff(a, b time.Time) int {
	d := (b.Year()-a.Year())*12 + int(b.Month()) - int(a.Month())
	if d < 0 {
		return 0
	}
	return d
}

// Occurrences returns all occurrence dates in [from, until), in order.
// from is inclusive, until is exclusive; comparisons use the exact
// occurrence instants.
func Occurrences(anchor time.Time, c Cycle, from, until time.Time) []time.Time {
	if !until.After(from) {
		return nil
	}
	var result []time.Time
	// First occurrence at or after from.
	next := Next(anchor, c, from.Add(-time.Nanosecond))
	for next.Before(until) {
		result = append(result, next)
		next = Next(anchor, c, next)
	}
	return result
}

// PeriodEnd returns the end of the billing period that starts at start.
// Callers must pass an anchor consistent with the domain rules: the
// subscription anchor, unless start came from a manual date reset (in
// which case the domain resets the anchor too — see plan §4.3 v1.1).
func PeriodEnd(anchor time.Time, c Cycle, start time.Time) time.Time {
	return Next(anchor, c, start)
}

// averageMonthDays is the mean Gregorian month length
// (146097/400/12 = 30.436875), used only to normalize day/week cycle
// costs. Calendar cycles (month/year) use exact month arithmetic.
var averageMonthDays = decimal.RequireFromString("30.436875")

// MonthsPerCycle returns the number of months per cycle as a decimal,
// for cost normalization:
//   - month cycles: exactly interval
//   - year cycles: 12 * interval
//   - day/week cycles: days / 30.436875
func MonthsPerCycle(c Cycle) decimal.Decimal {
	switch c.Unit {
	case UnitDay:
		return decimal.NewFromInt(int64(c.Interval)).Div(averageMonthDays)
	case UnitWeek:
		return decimal.NewFromInt(int64(c.Interval) * 7).Div(averageMonthDays)
	case UnitMonth:
		return decimal.NewFromInt(int64(c.Interval))
	case UnitYear:
		return decimal.NewFromInt(int64(c.Interval) * 12)
	default:
		return decimal.Zero
	}
}

// NormalizeMonthly converts a per-cycle amount into a monthly amount.
// Month/year cycles divide exactly; day/week cycles scale by the mean
// month length with 20-digit precision. The result keeps full precision;
// display rounding happens at render time only (plan §4.7).
func NormalizeMonthly(amount decimal.Decimal, c Cycle) decimal.Decimal {
	switch c.Unit {
	case UnitDay:
		return amount.Mul(averageMonthDays).DivRound(decimal.NewFromInt(int64(c.Interval)), 20)
	case UnitWeek:
		return amount.Mul(averageMonthDays).DivRound(decimal.NewFromInt(int64(c.Interval)*7), 20)
	case UnitMonth:
		return amount.DivRound(decimal.NewFromInt(int64(c.Interval)), 20)
	case UnitYear:
		return amount.DivRound(decimal.NewFromInt(int64(c.Interval)*12), 20)
	default:
		return decimal.Zero
	}
}

// NormalizeYearly converts a per-cycle amount into a yearly amount:
// NormalizeMonthly(amount, c) * 12.
func NormalizeYearly(amount decimal.Decimal, c Cycle) decimal.Decimal {
	return NormalizeMonthly(amount, c).Mul(decimal.NewFromInt(12))
}
