// Package frankfurter adapts the free ECB reference-rate API.
package frankfurter

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"cadence/internal/provider"
)

// DefaultBaseURL is the public Frankfurter endpoint.
const DefaultBaseURL = "https://api.frankfurter.app"

// Info describes the driver for the management UI.
var Info = provider.DriverInfo{
	Driver:      "frankfurter",
	Name:        "Frankfurter",
	Description: "Free ECB reference rates; supports historical lookup. No API key required.",
	ConfigFields: []provider.ConfigField{
		{Key: "base_url", Label: "API base URL", Type: "url", Default: DefaultBaseURL},
		{Key: "timeout_ms", Label: "Timeout (ms)", Type: "number", Default: "10000"},
	},
}

// Provider implements provider.ExchangeProvider.
type Provider struct {
	base   string
	client *http.Client
}

// New builds a Frankfurter provider.
func New(cfg provider.Config) (provider.ExchangeProvider, error) {
	base := provider.NormalizeBaseURL(cfg.BaseURL)
	if base == "" {
		base = DefaultBaseURL
	}
	if err := provider.ValidateBaseURL(base); err != nil {
		return nil, err
	}
	return &Provider{base: base, client: provider.HTTPClient(cfg)}, nil
}

// FetchRates returns base -> quote rates for the given quotes.
func (p *Provider) FetchRates(ctx context.Context, base string, quotes []string) ([]provider.Rate, error) {
	return p.fetchRates(ctx, "/latest", base, quotes)
}

// FetchRatesOn returns the ECB reference rates effective on or before on.
func (p *Provider) FetchRatesOn(
	ctx context.Context,
	base string,
	quotes []string,
	on time.Time,
) ([]provider.Rate, error) {
	return p.fetchRates(ctx, "/"+on.UTC().Format(time.DateOnly), base, quotes)
}

func (p *Provider) fetchRates(
	ctx context.Context,
	endpoint, base string,
	quotes []string,
) ([]provider.Rate, error) {
	u := p.base + endpoint + "?from=" + url.QueryEscape(base)
	if len(quotes) > 0 {
		u += "&to=" + url.QueryEscape(strings.Join(quotes, ","))
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, http.NoBody)
	if err != nil {
		return nil, fmt.Errorf("build frankfurter request: %w", err)
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch frankfurter rates: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("frankfurter returned %s", resp.Status)
	}

	var body struct {
		Base  string                 `json:"base"`
		Date  string                 `json:"date"`
		Rates map[string]json.Number `json:"rates"`
	}
	if err := provider.DecodeJSON(resp, &body); err != nil {
		return nil, fmt.Errorf("decode frankfurter response: %w", err)
	}
	date, err := time.Parse(time.DateOnly, body.Date)
	if err != nil {
		return nil, fmt.Errorf("frankfurter date %q: %w", body.Date, err)
	}

	out := make([]provider.Rate, 0, len(body.Rates))
	for quote, raw := range body.Rates {
		rate, err := decimal.NewFromString(raw.String())
		if err != nil {
			return nil, fmt.Errorf("frankfurter rate %s/%s: %w", base, quote, err)
		}
		if !rate.IsPositive() {
			continue
		}
		out = append(out, provider.Rate{Base: base, Quote: quote, Rate: rate, Date: date})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Quote < out[j].Quote })
	return out, nil
}

// SupportedCurrencies lists the currencies the source knows.
func (p *Provider) SupportedCurrencies(ctx context.Context) ([]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.base+"/currencies", http.NoBody)
	if err != nil {
		return nil, fmt.Errorf("build frankfurter request: %w", err)
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch frankfurter currencies: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("frankfurter returned %s", resp.Status)
	}

	var body map[string]string
	if err := provider.DecodeJSON(resp, &body); err != nil {
		return nil, fmt.Errorf("decode frankfurter currencies: %w", err)
	}
	out := make([]string, 0, len(body))
	for code := range body {
		out = append(out, code)
	}
	sort.Strings(out)
	return out, nil
}

// TestConnection fetches one pair.
func (p *Provider) TestConnection(ctx context.Context) error {
	_, err := p.FetchRates(ctx, "USD", []string{"EUR"})
	return err
}
