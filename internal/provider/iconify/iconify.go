// Package iconify adapts the Iconify search API.
package iconify

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"cadence/internal/provider"
)

// DefaultBaseURL is the public Iconify API.
const DefaultBaseURL = "https://api.iconify.design"

// Info describes the driver for the management UI.
var Info = provider.DriverInfo{
	Driver:      "iconify",
	Name:        "Iconify",
	Description: "Full-text icon search across public icon sets. No API key required.",
	ConfigFields: []provider.ConfigField{
		{Key: "base_url", Label: "API base URL", Type: "url", Default: DefaultBaseURL},
		{Key: "timeout_ms", Label: "Timeout (ms)", Type: "number", Default: "8000"},
	},
}

// Provider implements provider.IconProvider.
type Provider struct {
	base   string
	client *http.Client
}

// New builds an Iconify provider.
func New(cfg provider.Config) (provider.IconProvider, error) {
	base := provider.NormalizeBaseURL(cfg.BaseURL)
	if base == "" {
		base = DefaultBaseURL
	}
	if err := provider.ValidateBaseURL(base); err != nil {
		return nil, err
	}
	return &Provider{base: base, client: provider.HTTPClient(cfg)}, nil
}

// SearchIcons queries Iconify and maps the result to unified entries.
func (p *Provider) SearchIcons(ctx context.Context, query string, limit int) ([]provider.Icon, error) {
	if limit <= 0 {
		limit = 12
	}
	u := p.base + "/search?query=" + url.QueryEscape(query) + "&limit=" + strconv.Itoa(limit)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, http.NoBody)
	if err != nil {
		return nil, fmt.Errorf("build iconify request: %w", err)
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch iconify search: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("iconify returned %s", resp.Status)
	}

	var body struct {
		Icons []string `json:"icons"`
	}
	if err := provider.DecodeJSON(resp, &body); err != nil {
		return nil, fmt.Errorf("decode iconify response: %w", err)
	}

	out := make([]provider.Icon, 0, len(body.Icons))
	for _, id := range body.Icons {
		prefix, name, ok := strings.Cut(id, ":")
		if !ok || prefix == "" || name == "" {
			continue
		}
		out = append(out, provider.Icon{
			Name:       strings.ReplaceAll(name, "-", " "),
			Slug:       id,
			PreviewURL: p.base + "/" + prefix + "/" + name + ".svg",
			SourceURL:  "https://icon-sets.iconify.design/" + prefix + "/" + name + "/",
			Provider:   "iconify",
			Format:     "svg",
		})
	}
	return out, nil
}

// TestConnection runs a one-result search.
func (p *Provider) TestConnection(ctx context.Context) error {
	_, err := p.SearchIcons(ctx, "github", 1)
	return err
}
