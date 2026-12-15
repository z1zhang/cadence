// Package erapi adapts the free open.er-api.com exchange-rate service.
package erapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"time"

	"github.com/shopspring/decimal"

	"cadence/internal/provider"
)

// DefaultBaseURL is the public open.er-api.com endpoint.
const DefaultBaseURL = "https://open.er-api.com/v6"

// Info describes the driver for the management UI.
var Info = provider.DriverInfo{
	Driver:      "erapi",
	Name:        "Open ER API",
	Description: "Free daily exchange rates; latest only, historical lookup is not supported.",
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

// New builds an open.er-api.com provider.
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

type latestResponse struct {
	Result            string                 `json:"result"`
	BaseCode          string                 `json:"base_code"`
	TimeLastUpdateUTC int64                  `json:"time_last_update_unix"`
	Rates             map[string]json.Number `json:"rates"`
	ErrorType         string                 `json:"error-type"`
}

func (p *Provider) latest(ctx context.Context, base string) (*latestResponse, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.base+"/latest/"+base, http.NoBody)
	if err != nil {
		return nil, fmt.Errorf("build er-api request: %w", err)
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch er-api rates: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("er-api returned %s", resp.Status)
	}

	var body latestResponse
	if err := provider.DecodeJSON(resp, &body); err != nil {
		return nil, fmt.Errorf("decode er-api response: %w", err)
	}
	if body.Result != "success" {
		return nil, fmt.Errorf("er-api error: %s", body.ErrorType)
	}
	return &body, nil
}

// FetchRates returns base -> quote rates.
func (p *Provider) FetchRates(ctx context.Context, base string, quotes []string) ([]provider.Rate, error) {
	body, err := p.latest(ctx, base)
	if err != nil {
		return nil, err
	}
	date := time.Now().UTC()
	if body.TimeLastUpdateUTC > 0 {
		date = time.Unix(body.TimeLastUpdateUTC, 0).UTC()
	}

	wanted := make(map[string]bool, len(quotes))
	for _, q := range quotes {
		wanted[q] = true
	}

	out := make([]provider.Rate, 0, len(quotes))
	for quote, raw := range body.Rates {
		if len(wanted) > 0 && !wanted[quote] {
			continue
		}
		if quote == base {
			continue
		}
		rate, err := decimal.NewFromString(raw.String())
		if err != nil {
			return nil, fmt.Errorf("er-api rate %s/%s: %w", base, quote, err)
		}
		if !rate.IsPositive() {
			continue
		}
		out = append(out, provider.Rate{Base: base, Quote: quote, Rate: rate, Date: date})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Quote < out[j].Quote })
	return out, nil
}

// SupportedCurrencies lists every currency in the latest USD table.
func (p *Provider) SupportedCurrencies(ctx context.Context) ([]string, error) {
	body, err := p.latest(ctx, "USD")
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(body.Rates))
	for code := range body.Rates {
		out = append(out, code)
	}
	sort.Strings(out)
	return out, nil
}

// TestConnection fetches the USD table.
func (p *Provider) TestConnection(ctx context.Context) error {
	_, err := p.latest(ctx, "USD")
	return err
}
