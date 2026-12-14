package equipment_test

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"

	"cadence/internal/equipment"
)

func date(y int, m time.Month, d int) time.Time {
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func TestComputeDailyCost(t *testing.T) {
	bought := date(2026, 1, 1)
	e := equipment.Equipment{
		PurchaseDate:  bought,
		PurchasePrice: decimal.RequireFromString("3000"),
		Currency:      "CNY",
		Status:        string(equipment.StatusInUse),
	}

	// 30 whole days later: 3000 / 30 = 100 per day.
	cost := equipment.Compute(e, date(2026, 1, 31))
	require.Equal(t, 30, cost.DaysHeld)
	require.Equal(t, "100", cost.DailyCost.String())
	require.Equal(t, "3043.75", cost.MonthlyCost.Round(2).String())
}

func TestComputeSameDayIsOneDay(t *testing.T) {
	e := equipment.Equipment{
		PurchaseDate:  date(2026, 3, 1),
		PurchasePrice: decimal.RequireFromString("99"),
		Currency:      "USD",
		Status:        string(equipment.StatusInUse),
	}
	cost := equipment.Compute(e, date(2026, 3, 1))
	require.Equal(t, 1, cost.DaysHeld)
	require.Equal(t, "99", cost.DailyCost.String())
}

func TestComputeResaleReducesNetCost(t *testing.T) {
	resale := decimal.RequireFromString("500")
	e := equipment.Equipment{
		PurchaseDate:  date(2026, 1, 1),
		PurchasePrice: decimal.RequireFromString("3000"),
		Currency:      "CNY",
		Status:        string(equipment.StatusSold),
		RetiredAt:     ptr(date(2026, 1, 11)),
		ResaleAmount:  &resale,
	}
	cost := equipment.Compute(e, date(2026, 6, 1))
	require.Equal(t, 10, cost.DaysHeld, "accrual stops at retirement")
	require.Equal(t, "2500", cost.NetCost.String())
	require.Equal(t, "250", cost.DailyCost.String())
	require.Nil(t, cost.ResidualValue, "retired items carry no residual estimate")
}

func TestComputeResidualFromLifespan(t *testing.T) {
	months := 24
	e := equipment.Equipment{
		PurchaseDate:           date(2026, 1, 1),
		PurchasePrice:          decimal.RequireFromString("2400"),
		Currency:               "CNY",
		Status:                 string(equipment.StatusInUse),
		ExpectedLifespanMonths: &months,
	}
	// Half the expected life (365.25 days of 730.5) → ~50% left.
	cost := equipment.Compute(e, date(2027, 1, 1))
	require.NotNil(t, cost.ResidualValue)
	require.InDelta(t, 1200, cost.ResidualValue.InexactFloat64(), 5)

	// Past the lifespan: zero residual, cost keeps accruing.
	cost = equipment.Compute(e, date(2029, 1, 1))
	require.NotNil(t, cost.ResidualValue)
	require.True(t, cost.ResidualValue.IsZero())
}

func TestComputeNetCostNeverNegative(t *testing.T) {
	resale := decimal.RequireFromString("400")
	e := equipment.Equipment{
		PurchaseDate:  date(2026, 1, 1),
		PurchasePrice: decimal.RequireFromString("300"),
		Status:        string(equipment.StatusSold),
		RetiredAt:     ptr(date(2026, 1, 2)),
		ResaleAmount:  &resale,
	}
	cost := equipment.Compute(e, date(2026, 1, 5))
	require.True(t, cost.NetCost.IsZero())
	require.True(t, cost.DailyCost.IsZero())
}

func ptr(t time.Time) *time.Time { return &t }
