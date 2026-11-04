package money

import (
	"testing"

	"github.com/shopspring/decimal"
)

func mustMoney(t *testing.T, amount, currency string) Money {
	t.Helper()
	m, err := FromString(amount, currency)
	if err != nil {
		t.Fatalf("FromString(%q, %q): %v", amount, currency, err)
	}
	return m
}

func TestValidate(t *testing.T) {
	valid := []string{"USD", "CNY", "EUR", "JPY", "XYZ"}
	for _, c := range valid {
		if !Validate(c) {
			t.Errorf("Validate(%q) = false, want true", c)
		}
	}
	invalid := []string{"usd", "US", "USDD", "U5D", "", "美元"}
	for _, c := range invalid {
		if Validate(c) {
			t.Errorf("Validate(%q) = true, want false", c)
		}
	}
}

func TestFromString(t *testing.T) {
	tests := []struct {
		in      string
		want    string
		wantErr bool
	}{
		{in: "12.34", want: "12.34"},
		{in: " 9.99 ", want: "9.99"},
		{in: "0", want: "0"},
		{in: "-0.01", want: "-0.01"},
		{in: "1234567.891234", want: "1234567.891234"},
		{in: "1,234.56", wantErr: true},
		{in: "abc", wantErr: true},
		{in: "", wantErr: true},
		{in: "NaN", wantErr: true},
	}
	for _, tc := range tests {
		m, err := FromString(tc.in, "USD")
		if tc.wantErr {
			if err == nil {
				t.Errorf("FromString(%q) err = nil, want error", tc.in)
			}
			continue
		}
		if err != nil {
			t.Errorf("FromString(%q): %v", tc.in, err)
			continue
		}
		if m.Amount.String() != tc.want {
			t.Errorf("FromString(%q) = %s, want %s", tc.in, m.Amount.String(), tc.want)
		}
	}
}

func TestAddCurrencyMismatch(t *testing.T) {
	a := mustMoney(t, "10.00", "USD")
	b := mustMoney(t, "5.00", "EUR")
	if _, err := a.Add(b); err == nil {
		t.Error("Add with mismatched currencies: err = nil, want error")
	}
	if _, err := a.Sub(b); err == nil {
		t.Error("Sub with mismatched currencies: err = nil, want error")
	}
}

func TestAdd(t *testing.T) {
	a := mustMoney(t, "0.1", "USD")
	b := mustMoney(t, "0.2", "USD")
	sum, err := a.Add(b)
	if err != nil {
		t.Fatalf("Add: %v", err)
	}
	// The classic float64 trap: must be exactly 0.3, not 0.30000000000000004.
	if sum.Amount.String() != "0.3" {
		t.Errorf("0.1 + 0.2 = %s, want 0.3", sum.Amount.String())
	}
}

func TestRoundForDisplay(t *testing.T) {
	tests := []struct {
		amount   string
		currency string
		want     string
	}{
		{"12.345", "USD", "12.35"}, // half-up at 2 places
		{"12.344", "USD", "12.34"},
		{"12.5", "JPY", "13"}, // JPY has 0 decimals
		{"12.4", "JPY", "12"},
		{"12.3456", "KWD", "12.346"}, // KWD has 3 decimals
		{"-12.345", "USD", "-12.35"}, // half-up away from zero
	}
	for _, tc := range tests {
		m := mustMoney(t, tc.amount, tc.currency)
		if got := m.RoundForDisplay().String(); got != tc.want {
			t.Errorf("RoundForDisplay(%s %s) = %s, want %s", tc.amount, tc.currency, got, tc.want)
		}
	}
}

func TestConvert(t *testing.T) {
	m := mustMoney(t, "100.00", "USD")
	rate := decimal.RequireFromString("7.25")
	got, err := m.Convert(rate, "CNY")
	if err != nil {
		t.Fatalf("Convert: %v", err)
	}
	if got.Currency != "CNY" {
		t.Errorf("Convert currency = %s, want CNY", got.Currency)
	}
	if got.Amount.String() != "725" {
		t.Errorf("Convert amount = %s, want 725", got.Amount.String())
	}

	// Same currency returns the value unchanged even with a bogus rate.
	same, err := m.Convert(decimal.RequireFromString("99"), "USD")
	if err != nil {
		t.Fatalf("Convert same currency: %v", err)
	}
	if !same.Amount.Equal(m.Amount) {
		t.Errorf("Convert same currency changed amount: %s", same.Amount.String())
	}
}

func TestSum(t *testing.T) {
	values := []Money{
		mustMoney(t, "10.01", "USD"),
		mustMoney(t, "20.02", "USD"),
		mustMoney(t, "30.03", "USD"),
	}
	got, err := Sum(values)
	if err != nil {
		t.Fatalf("Sum: %v", err)
	}
	if got.Amount.String() != "60.06" {
		t.Errorf("Sum = %s, want 60.06", got.Amount.String())
	}

	if _, err := Sum(nil); err == nil {
		t.Error("Sum(nil): err = nil, want error")
	}

	mixed := []Money{mustMoney(t, "1", "USD"), mustMoney(t, "1", "EUR")}
	if _, err := Sum(mixed); err == nil {
		t.Error("Sum(mixed currencies): err = nil, want error")
	}
}
