// Package provider defines the uniform contracts every third-party data
// source adapter implements. Business code depends only on these
// interfaces; concrete services live in the per-driver subpackages and
// are registered once in the composition root.
package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

// Kind identifies a data-source category.
type Kind string

const (
	KindExchangeRate Kind = "exchange_rate"
	KindIcon         Kind = "icon"
)

// Config is the resolved runtime configuration for one source.
type Config struct {
	BaseURL string
	Timeout time.Duration
	// Options carries driver-specific fields.
	Options map[string]string
}

// Rate is one unified exchange-rate row.
//
// Rate is expressed the way the upstream APIs publish it: the amount of
// Quote you get for one unit of Base. The database stores the reciprocal
// (amount of Base per one Quote) because that is what the settings UI,
// payment snapshots and display conversion all assume; the flip happens
// once, in currency.UpsertSyncedRates.
type Rate struct {
	Base  string
	Quote string
	Rate  decimal.Decimal
	Date  time.Time
}

// Icon is one unified icon search result.
type Icon struct {
	Name       string `json:"name"`
	Slug       string `json:"slug"`
	PreviewURL string `json:"preview_url"`
	SourceURL  string `json:"source_url,omitempty"`
	Provider   string `json:"provider"`
	Format     string `json:"format"`
}

// ExchangeProvider is implemented by every exchange-rate service.
type ExchangeProvider interface {
	FetchRates(ctx context.Context, base string, quotes []string) ([]Rate, error)
	SupportedCurrencies(ctx context.Context) ([]string, error)
	TestConnection(ctx context.Context) error
}

// ErrHistoricalRatesUnsupported is reported when no configured exchange
// source can fetch rates for a specific past date.
var ErrHistoricalRatesUnsupported = errors.New("historical exchange rates are not supported by any configured exchange source")

// HistoricalExchangeProvider is optionally implemented by exchange
// providers that can fetch the rate effective on (or just before) a date.
type HistoricalExchangeProvider interface {
	FetchRatesOn(ctx context.Context, base string, quotes []string, on time.Time) ([]Rate, error)
}

// IconProvider is implemented by every icon service.
type IconProvider interface {
	SearchIcons(ctx context.Context, query string, limit int) ([]Icon, error)
	TestConnection(ctx context.Context) error
}

// ConfigField describes one field the management UI renders.
type ConfigField struct {
	Key         string `json:"key"`
	Label       string `json:"label"`
	Type        string `json:"type"` // text | url | number
	Required    bool   `json:"required"`
	Default     string `json:"default,omitempty"`
	Placeholder string `json:"placeholder,omitempty"`
	Help        string `json:"help,omitempty"`
}

// DriverInfo is the static metadata for a driver.
type DriverInfo struct {
	Driver       string        `json:"driver"`
	Kind         Kind          `json:"kind"`
	Name         string        `json:"name"`
	Description  string        `json:"description"`
	ConfigFields []ConfigField `json:"config_fields"`
}

// ExchangeFactory constructs a provider from resolved config.
type ExchangeFactory func(cfg Config) (ExchangeProvider, error)

// IconFactory constructs a provider from resolved config.
type IconFactory func(cfg Config) (IconProvider, error)

// Registry maps driver keys to factories and metadata. It is built once
// in the composition root and is read-only afterwards.
type Registry struct {
	exchange map[string]ExchangeFactory
	icons    map[string]IconFactory
	info     map[string]DriverInfo
}

// NewRegistry builds an empty registry.
func NewRegistry() *Registry {
	return &Registry{
		exchange: make(map[string]ExchangeFactory),
		icons:    make(map[string]IconFactory),
		info:     make(map[string]DriverInfo),
	}
}

// RegisterExchange adds an exchange-rate driver.
func (r *Registry) RegisterExchange(info DriverInfo, factory ExchangeFactory) {
	info.Kind = KindExchangeRate
	r.exchange[info.Driver] = factory
	r.info[info.Driver] = info
}

// RegisterIcon adds an icon driver.
func (r *Registry) RegisterIcon(info DriverInfo, factory IconFactory) {
	info.Kind = KindIcon
	r.icons[info.Driver] = factory
	r.info[info.Driver] = info
}

// Exchange constructs an exchange provider.
func (r *Registry) Exchange(driver string, cfg Config) (ExchangeProvider, DriverInfo, error) {
	f, ok := r.exchange[driver]
	if !ok {
		return nil, DriverInfo{}, fmt.Errorf("unknown exchange driver %q", driver)
	}
	p, err := f(cfg)
	return p, r.info[driver], err
}

// Icon constructs an icon provider.
func (r *Registry) Icon(driver string, cfg Config) (IconProvider, DriverInfo, error) {
	f, ok := r.icons[driver]
	if !ok {
		return nil, DriverInfo{}, fmt.Errorf("unknown icon driver %q", driver)
	}
	p, err := f(cfg)
	return p, r.info[driver], err
}

// Drivers returns metadata for every registered driver of a kind, in
// a stable order so management UIs do not reshuffle between loads.
func (r *Registry) Drivers(kind Kind) []DriverInfo {
	out := make([]DriverInfo, 0, len(r.info))
	for _, info := range r.info {
		if info.Kind == kind {
			out = append(out, info)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Driver < out[j].Driver })
	return out
}

// DriverInfo returns metadata for one driver.
func (r *Registry) DriverInfo(driver string) (DriverInfo, bool) {
	info, ok := r.info[driver]
	return info, ok
}

// ValidateBaseURL only permits HTTPS, or HTTP for loopback hosts so
// integration tests can point adapters at httptest servers.
func ValidateBaseURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return errors.New("base_url must be an absolute URL")
	}
	switch u.Scheme {
	case "https":
		return nil
	case "http":
		host := u.Hostname()
		if host == "localhost" {
			return nil
		}
		if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
			return nil
		}
		return errors.New("base_url must use https (http is allowed only for localhost)")
	default:
		return errors.New("base_url must use http or https")
	}
}

// NormalizeBaseURL trims trailing slashes.
func NormalizeBaseURL(raw string) string {
	return strings.TrimRight(strings.TrimSpace(raw), "/")
}

// MaxResponseBytes bounds how much of a provider response is parsed. A
// hostile or broken upstream must not be able to exhaust API memory.
const MaxResponseBytes = 2 << 20 // 2 MiB

// HTTPClient returns a client with the configured timeout (10s default).
// Redirects are restricted: a provider that redirects to plain HTTP (or to
// a non-public host) is refused rather than followed, so an admin-entered
// base_url cannot be bounced into an internal endpoint.
func HTTPClient(cfg Config) *http.Client {
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	return &http.Client{
		Timeout: timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return errors.New("too many redirects")
			}
			switch req.URL.Scheme {
			case "https":
				return nil
			case "http":
				host := req.URL.Hostname()
				if host == "localhost" {
					return nil
				}
				if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
					return nil
				}
				return errors.New("refusing redirect to a non-https host")
			default:
				return errors.New("refusing redirect to an unsupported scheme")
			}
		},
	}
}

// DecodeJSON reads a provider JSON response with a hard size limit.
func DecodeJSON(resp *http.Response, v any) error {
	return json.NewDecoder(io.LimitReader(resp.Body, MaxResponseBytes)).Decode(v)
}
