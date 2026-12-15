// Package equipment tracks physical possessions (phones, laptops, cameras …)
// with the numbers that make them comparable: what they cost, how long they
// have been in use, and what they cost per day.
package equipment

import (
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	pkgerrors "cadence/pkg/errors"

	"cadence/internal/category"
)

// Status is the life-cycle state of one piece of equipment.
type Status string

const (
	// StatusInUse: actively used, cost is still accruing.
	StatusInUse Status = "in_use"
	// StatusIdle: kept but not used (cost still accrues, it is not free).
	StatusIdle Status = "idle"
	// StatusRetired: out of service (stored, handed down).
	StatusRetired Status = "retired"
	// StatusSold: out of service and money came back.
	StatusSold Status = "sold"
	// StatusLost: out of service without recovery.
	StatusLost Status = "lost"
)

// Terminal reports whether the status ends the accrual window.
func (s Status) Terminal() bool {
	return s == StatusRetired || s == StatusSold || s == StatusLost
}

// Valid reports whether the string is a known status.
func (s Status) Valid() bool {
	switch s {
	case StatusInUse, StatusIdle, StatusRetired, StatusSold, StatusLost:
		return true
	}
	return false
}

// Equipment is one owned item. Periods of ownership are date-only values at
// UTC midnight, matching the rest of the app.
type Equipment struct {
	ID                     uuid.UUID          `gorm:"column:id;type:uuid;primaryKey"`
	WorkspaceID            uuid.UUID          `gorm:"column:workspace_id;type:uuid"`
	Name                   string             `gorm:"column:name"`
	CategoryID             *uuid.UUID         `gorm:"column:category_id;type:uuid"`
	Category               *category.Category `gorm:"foreignKey:CategoryID;references:ID"`
	BundleID               *uuid.UUID         `gorm:"column:bundle_id;type:uuid"`
	Bundle                 *EquipmentBundle   `gorm:"foreignKey:BundleID;references:ID"`
	Brand                  string             `gorm:"column:brand"`
	Model                  string             `gorm:"column:model"`
	ImageURL               *string            `gorm:"column:image_url"`
	SerialNumber           string             `gorm:"column:serial_number"`
	PurchaseDate           time.Time          `gorm:"column:purchase_date;type:timestamptz"`
	PurchasePrice          decimal.Decimal    `gorm:"column:purchase_price;type:numeric(20,6)"`
	Currency               string             `gorm:"column:currency"`
	BaseAmount             *decimal.Decimal   `gorm:"column:base_amount;type:numeric(20,6)"`
	BaseCurrency           *string            `gorm:"column:base_currency"`
	ExchangeRate           *decimal.Decimal   `gorm:"column:exchange_rate;type:numeric(20,10)"`
	ExpectedLifespanMonths *int               `gorm:"column:expected_lifespan_months"`
	WarrantyEnd            *time.Time         `gorm:"column:warranty_end;type:timestamptz"`
	Vendor                 string             `gorm:"column:vendor"`
	Notes                  string             `gorm:"column:notes"`
	Status                 string             `gorm:"column:status"`
	RetiredAt              *time.Time         `gorm:"column:retired_at;type:timestamptz"`
	ResaleAmount           *decimal.Decimal   `gorm:"column:resale_amount;type:numeric(20,6)"`
	CreatedAt              time.Time          `gorm:"column:created_at;type:timestamptz"`
	UpdatedAt              time.Time          `gorm:"column:updated_at;type:timestamptz"`
}

// TableName pins the (prefixed) table name.
func (Equipment) TableName() string { return "cadence_equipment" }

// EquipmentBundle is a named group of items bought together. Members stay
// independent equipment rows; the bundle only links them and carries the
// shared name shown in lists and details.
type EquipmentBundle struct {
	ID          uuid.UUID `gorm:"column:id;type:uuid;primaryKey"`
	WorkspaceID uuid.UUID `gorm:"column:workspace_id;type:uuid"`
	Name        string    `gorm:"column:name"`
	CreatedAt   time.Time `gorm:"column:created_at;type:timestamptz"`
	UpdatedAt   time.Time `gorm:"column:updated_at;type:timestamptz"`
}

// TableName pins the (prefixed) table name.
func (EquipmentBundle) TableName() string { return "cadence_equipment_bundle" }

// Input is the create/update payload. PATCH semantics: nil leaves a field
// unchanged; empty strings clear optional text.
type Input struct {
	Name                   *string `json:"name"`
	CategoryID             *string `json:"category_id"`
	BundleName             *string `json:"bundle_name"`
	Brand                  *string `json:"brand"`
	Model                  *string `json:"model"`
	ImageURL               *string `json:"image_url"`
	SerialNumber           *string `json:"serial_number"`
	PurchaseDate           *string `json:"purchase_date"`
	PurchasePrice          *string `json:"purchase_price"`
	Currency               *string `json:"currency"`
	ExpectedLifespanMonths *int    `json:"expected_lifespan_months"`
	WarrantyEnd            *string `json:"warranty_end"`
	Vendor                 *string `json:"vendor"`
	Notes                  *string `json:"notes"`
	Status                 *string `json:"status"`
	RetiredAt              *string `json:"retired_at"`
	ResaleAmount           *string `json:"resale_amount"`
}

// Cost is the derived view: how long the item has served and what that works
// out to per day. All amounts stay in the item's own currency.
type Cost struct {
	// DaysHeld counts whole days in service (never below 1, so a same-day
	// purchase does not divide by zero).
	DaysHeld int
	// NetCost is purchase price minus money recovered (never below zero).
	NetCost decimal.Decimal
	// DailyCost is NetCost / DaysHeld.
	DailyCost decimal.Decimal
	// MonthlyCost normalizes the daily figure (30.4375 days/month).
	MonthlyCost decimal.Decimal
	// ResidualValue estimates what is left of the value given the expected
	// lifespan; nil when no lifespan was set or the item is out of service.
	ResidualValue *decimal.Decimal
}

// averageMonthDays mirrors recurrence.averageMonthDays (146097/400/12).
var averageMonthDays = decimal.RequireFromString("30.4375")

// Compute derives the cost view for one item at a point in time.
func Compute(e Equipment, now time.Time) Cost {
	return computeCost(e, now)
}

// computeCost is split out so tests can drive it directly.
func computeCost(e Equipment, now time.Time) Cost {
	start := dateOnly(e.PurchaseDate)
	end := dateOnly(now)
	if Status(e.Status).Terminal() && e.RetiredAt != nil {
		end = dateOnly(*e.RetiredAt)
	}
	days := int(end.Sub(start).Hours() / 24)
	if days < 1 {
		days = 1
	}

	netCost := e.PurchasePrice
	if e.ResaleAmount != nil {
		netCost = netCost.Sub(*e.ResaleAmount)
	}
	if netCost.Sign() < 0 {
		netCost = decimal.Zero
	}

	daily := netCost.Div(decimal.NewFromInt(int64(days)))

	var residual *decimal.Decimal
	if !Status(e.Status).Terminal() && e.ExpectedLifespanMonths != nil && *e.ExpectedLifespanMonths > 0 {
		lifespanDays := averageMonthDays.Mul(decimal.NewFromInt(int64(*e.ExpectedLifespanMonths)))
		if lifespanDays.Sign() > 0 {
			remaining := lifespanDays.Sub(decimal.NewFromInt(int64(days)))
			if remaining.Sign() < 0 {
				remaining = decimal.Zero
			}
			value := e.PurchasePrice.Mul(remaining).Div(lifespanDays)
			// Never more than what was paid, never negative.
			if value.GreaterThan(e.PurchasePrice) {
				value = e.PurchasePrice
			}
			if value.Sign() < 0 {
				value = decimal.Zero
			}
			residual = &value
		}
	}

	return Cost{
		DaysHeld:      days,
		NetCost:       netCost,
		DailyCost:     daily,
		MonthlyCost:   daily.Mul(averageMonthDays),
		ResidualValue: residual,
	}
}

// dateOnly truncates to UTC midnight so day counts ignore clock time.
func dateOnly(t time.Time) time.Time {
	u := t.UTC()
	return time.Date(u.Year(), u.Month(), u.Day(), 0, 0, 0, 0, time.UTC)
}

// parseDate parses a date-only or RFC 3339 timestamp (webutil style).
func parseDate(raw string) (time.Time, error) {
	for _, layout := range []string{"2006-01-02", time.RFC3339} {
		if t, err := time.Parse(layout, raw); err == nil {
			return dateOnly(t), nil
		}
	}
	return time.Time{}, fmt.Errorf("must be an ISO 8601 date")
}

func field(name, msg string) error {
	return pkgerrors.ErrValidation.WithDetails(pkgerrors.Field(name, msg))
}

// invalid is a tiny helper so validation errors read consistently.
func invalid(name, format string, args ...any) error {
	return field(name, fmt.Sprintf(format, args...))
}
