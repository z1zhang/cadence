//go:build integration

package datasource_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cadence/internal/testsupport"
)

// fakeExchange serves the er-api shape the erapi driver consumes.
func fakeExchange(hits *int32) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(hits, 1)
		if r.URL.Path != "/latest/USD" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"result":                "success",
			"base_code":             "USD",
			"time_last_update_unix": time.Now().Unix(),
			"rates":                 map[string]string{"USD": "1", "EUR": "0.9", "CNY": "7.2"},
		})
	}))
}

// fakeIcons serves the Iconify search shape.
func fakeIcons(hits *int32) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(hits, 1)
		if r.URL.Path != "/search" {
			http.NotFound(w, r)
			return
		}
		if got := r.URL.Query().Get("query"); got == "" {
			http.Error(w, "missing query", http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"icons": []string{"logos:github", "simple-icons:git"},
		})
	}))
}

func createSource(t *testing.T, c *testsupport.Client, url, kind, driver, name string, config map[string]any) map[string]any {
	t.Helper()
	status, body := c.Do("POST", url+"/api/v1/data-sources", map[string]any{
		"kind": kind, "driver": driver, "name": name, "config": config,
	}, nil)
	require.Equal(t, 201, status, "create source: %v", body)
	return body["data_source"].(map[string]any)
}

func listSources(t *testing.T, c *testsupport.Client, url, kind string) []map[string]any {
	t.Helper()
	status, body := c.Do("GET", url+"/api/v1/data-sources?kind="+kind, nil, nil)
	require.Equal(t, 200, status, "list sources: %v", body)
	raw := body["data_sources"].([]any)
	out := make([]map[string]any, len(raw))
	for i, item := range raw {
		out[i] = item.(map[string]any)
	}
	return out
}

func findByName(t *testing.T, rows []map[string]any, name string) map[string]any {
	t.Helper()
	for _, row := range rows {
		if row["name"] == name {
			return row
		}
	}
	t.Fatalf("source %q not found in %v", name, rows)
	return nil
}

// TestDataSourceCatalogCRUDAndExclusivity covers the management
// surface: driver catalog, create, edit, enable (switching the other
// source off), disable and delete.
func TestDataSourceCatalogCRUDAndExclusivity(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)

	// Driver catalog is kind-filtered.
	status, body := c.Do("GET", s.URL+"/api/v1/data-sources/providers?kind=exchange_rate", nil, nil)
	require.Equal(t, 200, status, "providers: %v", body)
	drivers := map[string]bool{}
	for _, p := range body["providers"].([]any) {
		info := p.(map[string]any)
		drivers[info["driver"].(string)] = true
		require.Equal(t, "exchange_rate", info["kind"])
		require.NotEmpty(t, info["config_fields"])
	}
	require.True(t, drivers["erapi"], "erapi must be registered: %v", drivers)
	require.True(t, drivers["frankfurter"], "frankfurter must be registered: %v", drivers)

	status, body = c.Do("GET", s.URL+"/api/v1/data-sources/providers?kind=icon", nil, nil)
	require.Equal(t, 200, status)
	for _, p := range body["providers"].([]any) {
		require.Equal(t, "icon", p.(map[string]any)["kind"])
	}

	var hits int32
	fake := fakeExchange(&hits)
	defer fake.Close()

	first := createSource(t, c, s.URL, "exchange_rate", "erapi", "Primary", map[string]any{
		"base_url": fake.URL, "timeout_ms": "3000",
	})
	require.Equal(t, false, first["enabled"], "new sources start disabled")
	require.Equal(t, false, first["has_secret"])
	firstID := first["id"].(string)

	// Config is validated: non-loopback HTTP is rejected.
	status, body = c.Do("POST", s.URL+"/api/v1/data-sources", map[string]any{
		"kind": "exchange_rate", "driver": "erapi", "name": "Insecure",
		"config": map[string]any{"base_url": "http://example.com"},
	}, nil)
	require.Equal(t, 400, status, "plain-http base_url must fail: %v", body)

	second := createSource(t, c, s.URL, "exchange_rate", "frankfurter", "Backup", map[string]any{
		"base_url": fake.URL,
	})
	secondID := second["id"].(string)

	// Enabling one source disables the other of the same kind.
	status, body = c.Do("POST", s.URL+"/api/v1/data-sources/"+firstID+"/enable", nil, nil)
	require.Equal(t, 200, status, "enable first: %v", body)
	rows := listSources(t, c, s.URL, "exchange_rate")
	require.Equal(t, true, findByName(t, rows, "Primary")["enabled"])

	status, body = c.Do("POST", s.URL+"/api/v1/data-sources/"+secondID+"/enable", nil, nil)
	require.Equal(t, 200, status, "enable second: %v", body)
	rows = listSources(t, c, s.URL, "exchange_rate")
	require.Equal(t, false, findByName(t, rows, "Primary")["enabled"])
	require.Equal(t, true, findByName(t, rows, "Backup")["enabled"])

	// Edit the name; config survives when omitted.
	status, body = c.Do("PATCH", s.URL+"/api/v1/data-sources/"+firstID, map[string]any{
		"name": "Renamed",
	}, nil)
	require.Equal(t, 200, status, "patch: %v", body)
	updated := body["data_source"].(map[string]any)
	require.Equal(t, "Renamed", updated["name"])
	require.Equal(t, fake.URL, updated["config"].(map[string]any)["base_url"])

	// Disable then delete.
	status, _ = c.Do("POST", s.URL+"/api/v1/data-sources/"+secondID+"/disable", nil, nil)
	require.Equal(t, 200, status)
	status, _ = c.Do("DELETE", s.URL+"/api/v1/data-sources/"+secondID, nil, nil)
	require.Equal(t, 200, status)
	status, body = c.Do("GET", s.URL+"/api/v1/data-sources/"+secondID, nil, nil)
	require.Equal(t, 404, status, "deleted source must be gone: %v", body)
}

// TestExchangeSyncWritesRates drives a full sync: configured quote
// currencies are fetched from the fake provider and stored as dated
// rows attributed to the driver.
func TestExchangeSyncWritesRates(t *testing.T) {
	s := testsupport.NewServer(t)
	c, _ := testsupport.RegisterUser(t, s)

	var hits int32
	fake := fakeExchange(&hits)
	defer fake.Close()

	// The sync only fetches configured currencies (base excluded).
	for _, code := range []string{"EUR", "CNY"} {
		status, body := c.Do("POST", s.URL+"/api/v1/currencies", map[string]any{"code": code}, nil)
		require.Contains(t, []int{200, 201}, status, "configure currency: %v", body)
	}

	src := createSource(t, c, s.URL, "exchange_rate", "erapi", "Sync Me", map[string]any{
		"base_url": fake.URL,
	})
	id := src["id"].(string)

	// Disabled sources cannot sync.
	status, body := c.Do("POST", s.URL+"/api/v1/data-sources/"+id+"/sync", nil, nil)
	require.Equal(t, 409, status, "disabled sync: %v", body)

	status, body = c.Do("POST", s.URL+"/api/v1/data-sources/"+id+"/enable", nil, nil)
	require.Equal(t, 200, status, "enable: %v", body)

	status, body = c.Do("POST", s.URL+"/api/v1/data-sources/"+id+"/sync", nil, nil)
	require.Equal(t, 200, status, "sync: %v", body)
	result := body["result"].(map[string]any)
	require.Equal(t, float64(2), result["rates"], "EUR + CNY written: %v", result)

	// Rates are now visible with the driver as source.
	status, body = c.Do("GET", s.URL+"/api/v1/exchange-rates", nil, nil)
	require.Equal(t, 200, status)
	rates := body["rates"].([]any)
	require.Len(t, rates, 2)
	for _, r := range rates {
		row := r.(map[string]any)
		require.Equal(t, "erapi", row["source"])
		require.Contains(t, []string{"EUR", "CNY"}, row["quote_currency"])

		// The provider publishes "1 USD = 0.9 EUR / 7.2 CNY"; the stored
		// row must be the reciprocal ("1 EUR = ? USD"), because payment
		// snapshots and display conversion multiply by it.
		want := 1 / 0.9
		if row["quote_currency"] == "CNY" {
			want = 1 / 7.2
		}
		got, err := strconv.ParseFloat(fmt.Sprint(row["rate"]), 64)
		require.NoError(t, err, "rate is a decimal string: %v", row["rate"])
		require.InDelta(t, want, got, 1e-9,
			"synced rate for %v must be inverted (got %v, want %v)", row["quote_currency"], got, want)
	}

	// The source records its last sync outcome.
	rows := listSources(t, c, s.URL, "exchange_rate")
	synced := findByName(t, rows, "Sync Me")
	require.Equal(t, "success", synced["last_sync_status"])
	require.Equal(t, float64(0), synced["sync_failures"])
	require.NotNil(t, synced["last_sync_at"])
	require.GreaterOrEqual(t, atomic.LoadInt32(&hits), int32(1))
}

// TestIconSearchCachesAndIsolates covers the icon endpoint: no active
// source is a 409, an active source returns results, repeated searches
// hit the cache, and another workspace sees neither the source nor the
// cache.
func TestIconSearchCachesAndIsolates(t *testing.T) {
	s := testsupport.NewServer(t)
	alice, _ := testsupport.RegisterUser(t, s)

	var hits int32
	fake := fakeIcons(&hits)
	defer fake.Close()

	// Create first (disabled): search must fail with 409.
	src := createSource(t, alice, s.URL, "icon", "iconify", "Icons", map[string]any{
		"base_url": fake.URL,
	})
	id := src["id"].(string)

	status, body := alice.Do("GET", s.URL+"/api/v1/icons/search?q=git", nil, nil)
	require.Equal(t, 409, status, "no enabled icon source: %v", body)

	status, body = alice.Do("POST", s.URL+"/api/v1/data-sources/"+id+"/enable", nil, nil)
	require.Equal(t, 200, status, "enable: %v", body)

	status, body = alice.Do("GET", s.URL+"/api/v1/icons/search?q=Git", nil, nil)
	require.Equal(t, 200, status, "search: %v", body)
	icons := body["icons"].([]any)
	require.Len(t, icons, 2)
	first := icons[0].(map[string]any)
	require.Equal(t, "iconify", first["provider"])
	require.Contains(t, first["preview_url"], fake.URL)
	require.Equal(t, int32(1), atomic.LoadInt32(&hits))

	// Same query (normalised to lowercase) is served from cache.
	status, body = alice.Do("GET", s.URL+"/api/v1/icons/search?q=git", nil, nil)
	require.Equal(t, 200, status, "cached search: %v", body)
	require.Len(t, body["icons"].([]any), 2)
	require.Equal(t, int32(1), atomic.LoadInt32(&hits), "second search must hit the cache")

	// Missing query is a validation error.
	status, body = alice.Do("GET", s.URL+"/api/v1/icons/search", nil, nil)
	require.Equal(t, 400, status, "empty query: %v", body)

	// Isolation: Bob sees none of Alice's sources and cannot use them.
	bob, _ := testsupport.RegisterUser(t, s)
	status, body = bob.Do("GET", s.URL+"/api/v1/data-sources?kind=icon", nil, nil)
	require.Equal(t, 200, status)
	require.Empty(t, body["data_sources"])
	status, body = bob.Do("GET", s.URL+"/api/v1/data-sources/"+id, nil, nil)
	require.Equal(t, 404, status, "cross-workspace read: %v", body)
	status, body = bob.Do("DELETE", s.URL+"/api/v1/data-sources/"+id, nil, nil)
	require.Equal(t, 404, status, "cross-workspace delete: %v", body)
	status, body = bob.Do("POST", s.URL+"/api/v1/data-sources/"+id+"/sync", nil, nil)
	require.Equal(t, 404, status, "cross-workspace sync: %v", body)
	status, body = bob.Do("GET", s.URL+"/api/v1/icons/search?q=git", nil, nil)
	require.Equal(t, 409, status, "Bob has no icon source: %v", body)
}
