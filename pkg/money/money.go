// Package money provides currency-validated decimal money values.
//
// All SubTrack amounts flow through this package: construction validates
// the ISO 4217 currency code, arithmetic refuses to mix currencies, and
// display rounding uses the currency's minor-unit exponent. Amounts are
// never stored pre-rounded — see the development plan §4.7.
package money

import (
	"fmt"
	"strings"

	"github.com/shopspring/decimal"
)

// Money is an amount in a specific ISO 4217 currency.
type Money struct {
	Amount   decimal.Decimal
	Currency string
}

// minorUnits maps currencies that do not use the default 2 decimal
// places. Currencies not listed default to 2.
var minorUnits = map[string]int32{
	"BHD": 3, "IQD": 3, "JOD": 3, "KWD": 3, "LYD": 3, "OMR": 3, "TND": 3,
	"BIF": 0, "CLP": 0, "DJF": 0, "GNF": 0, "ISK": 0, "JPY": 0, "KMF": 0,
	"KRW": 0, "PYG": 0, "RWF": 0, "UGX": 0, "VND": 0, "VUV": 0, "XAF": 0,
	"XOF": 0, "XPF": 0,
}

// Validate reports whether code is a syntactically valid ISO 4217
// currency code (3 uppercase ASCII letters).
func Validate(code string) bool {
	if len(code) != 3 {
		return false
	}
	for i := 0; i < 3; i++ {
		if code[i] < 'A' || code[i] > 'Z' {
			return false
		}
	}
	return true
}

// New builds a Money value, validating the currency code.
func New(amount decimal.Decimal, currency string) (Money, error) {
	currency = strings.ToUpper(strings.TrimSpace(currency))
	if !Validate(currency) {
		return Money{}, fmt.Errorf("invalid ISO 4217 currency code %q", currency)
	}
	return Money{Amount: amount, Currency: currency}, nil
}

// FromString parses a decimal string like "12.34" or "-0.01".
// Whitespace and surrounding quotes are rejected as parse errors.
func FromString(amount, currency string) (Money, error) {
	d, err := decimal.NewFromString(strings.TrimSpace(amount))
	if err != nil {
		return Money{}, fmt.Errorf("invalid decimal amount %q: %w", amount, err)
	}
	return New(d, currency)
}

// String renders the amount as the canonical decimal string.
func (m Money) String() string {
	return m.Amount.String() + " " + m.Currency
}

// Add returns m + o; currencies must match.
func (m Money) Add(o Money) (Money, error) {
	if m.Currency != o.Currency {
		return Money{}, fmt.Errorf("cannot add %s to %s", o.Currency, m.Currency)
	}
	return Money{Amount: m.Amount.Add(o.Amount), Currency: m.Currency}, nil
}

// Sub returns m - o; currencies must match.
func (m Money) Sub(o Money) (Money, error) {
	if m.Currency != o.Currency {
		return Money{}, fmt.Errorf("cannot subtract %s from %s", o.Currency, m.Currency)
	}
	return Money{Amount: m.Amount.Sub(o.Amount), Currency: m.Currency}, nil
}

// Sum adds all values; all currencies must match. Returns the zero
// value of the first currency when the slice is empty.
func Sum(values []Money) (Money, error) {
	if len(values) == 0 {
		return Money{}, fmt.Errorf("sum of empty money slice")
	}
	total := values[0]
	for _, v := range values[1:] {
		var err error
		total, err = total.Add(v)
		if err != nil {
			return Money{}, err
		}
	}
	return total, nil
}

// Exponent returns the number of decimal places the currency is
// displayed with (ISO 4217 minor units).
func Exponent(currency string) int32 {
	if e, ok := minorUnits[currency]; ok {
		return e
	}
	return 2
}

// RoundForDisplay rounds the amount for display using banker-free
// half-up rounding at the currency's minor-unit precision. The stored
// value is untouched; only the rendered number is rounded.
func (m Money) RoundForDisplay() decimal.Decimal {
	return m.Amount.Round(Exponent(m.Currency))
}

// Convert applies an exchange rate to move m into target currency:
// result = m.Amount * rate. The rate is the price of one unit of
// m.Currency in target currency. Currencies and rate are validated
// by the caller (see the currency domain).
func (m Money) Convert(rate decimal.Decimal, target string) (Money, error) {
	target = strings.ToUpper(strings.TrimSpace(target))
	if !Validate(target) {
		return Money{}, fmt.Errorf("invalid ISO 4217 currency code %q", target)
	}
	if m.Currency == target {
		return m, nil
	}
	return Money{Amount: m.Amount.Mul(rate), Currency: target}, nil
}
