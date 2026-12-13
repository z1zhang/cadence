// Package simpleicons adapts the Simple Icons CDN.
//
// Simple Icons has no official search API. This adapter resolves the
// query to slug candidates and checks them against the CDN, returning
// at most a handful of exact matches. Full-text discovery belongs to
// the Iconify adapter.
package simpleicons

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"cadence/internal/provider"
)

// DefaultBaseURL is the public Simple Icons CDN.
const DefaultBaseURL = "https://cdn.simpleicons.org"

// Info describes the driver for the management UI.
var Info = provider.DriverInfo{
	Driver:      "simpleicons",
	Name:        "Simple Icons",
	Description: "Exact slug lookup against the Simple Icons CDN (no full-text search API).",
	ConfigFields: []provider.ConfigField{
		{Key: "base_url", Label: "CDN base URL", Type: "url", Default: DefaultBaseURL},
		{Key: "timeout_ms", Label: "Timeout (ms)", Type: "number", Default: "8000"},
	},
}

// Provider implements provider.IconProvider.
type Provider struct {
	base   string
	client *http.Client
}

// New builds a Simple Icons provider.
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

// SearchIcons checks slug candidates derived from the query.
func (p *Provider) SearchIcons(ctx context.Context, query string, limit int) ([]provider.Icon, error) {
	if limit <= 0 {
		limit = 6
	}
	seen := map[string]bool{}
	out := make([]provider.Icon, 0, 2)
	for _, slug := range candidates(query) {
		if seen[slug] {
			continue
		}
		seen[slug] = true
		ok, err := p.exists(ctx, slug)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		out = append(out, provider.Icon{
			Name:       slug,
			Slug:       slug,
			PreviewURL: p.base + "/" + slug,
			SourceURL:  "https://simpleicons.org/icons/" + slug + ".svg",
			Provider:   "simpleicons",
			Format:     "svg",
		})
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (p *Provider) exists(ctx context.Context, slug string) (bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.base+"/"+slug, http.NoBody)
	if err != nil {
		return false, fmt.Errorf("build simpleicons request: %w", err)
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return false, fmt.Errorf("fetch simpleicons icon %q: %w", slug, err)
	}
	defer func() { _ = resp.Body.Close() }()
	switch resp.StatusCode {
	case http.StatusOK:
		return true, nil
	case http.StatusNotFound:
		return false, nil
	default:
		return false, fmt.Errorf("simpleicons returned %s for %q", resp.Status, slug)
	}
}

// TestConnection checks a known icon.
func (p *Provider) TestConnection(ctx context.Context) error {
	ok, err := p.exists(ctx, "github")
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("simpleicons probe icon not found")
	}
	return nil
}

// candidates returns slug guesses ordered by specificity:
//   - "YouTube Premium" -> youtube-premium, youtube
//   - "ChatGPT Plus"    -> chatgpt-plus, chatgpt
//   - "Acme Cloud Pro"  -> acme-cloud-pro, acme-cloud, acme
func candidates(query string) []string {
	slug := slugify(query)
	if slug == "" {
		return nil
	}
	seen := map[string]bool{}
	out := make([]string, 0, 4)
	add := func(s string) {
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	add(slug)
	// Strip common plan suffixes, then fall back to the first word.
	for _, suffix := range []string{"-premium", "-plus", "-pro", "-plan", "-subscription"} {
		if trimmed, ok := strings.CutSuffix(slug, suffix); ok {
			add(trimmed)
		}
	}
	if first, _, ok := strings.Cut(slug, "-"); ok {
		add(first)
	}
	return out
}

func slugify(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	dash := false
	for _, r := range s {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			dash = false
		case r == ' ' || r == '-' || r == '_' || r == '.' || r == '+':
			if !dash && b.Len() > 0 {
				b.WriteByte('-')
				dash = true
			}
		}
	}
	return strings.TrimRight(b.String(), "-")
}
