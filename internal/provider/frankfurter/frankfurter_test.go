package frankfurter

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cadence/internal/provider"
)

func TestFetchRatesAndCurrencies(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest":
			require.Equal(t, "USD", r.URL.Query().Get("from"))
			require.Equal(t, "EUR,CNY", r.URL.Query().Get("to"))
			_, _ = w.Write([]byte(`{"base":"USD","date":"2026-11-06","rates":{"EUR":0.92,"CNY":7.12}}`))
		case "/currencies":
			_, _ = w.Write([]byte(`{"EUR":"Euro","CNY":"Chinese Yuan"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	p, err := New(provider.Config{BaseURL: srv.URL})
	require.NoError(t, err)

	rates, err := p.FetchRates(context.Background(), "USD", []string{"EUR", "CNY"})
	require.NoError(t, err)
	require.Len(t, rates, 2)
	require.Equal(t, "CNY", rates[0].Quote)
	require.Equal(t, "7.12", rates[0].Rate.String())
	require.Equal(t, time.Date(2026, 11, 6, 0, 0, 0, 0, time.UTC), rates[0].Date)

	currencies, err := p.SupportedCurrencies(context.Background())
	require.NoError(t, err)
	require.Equal(t, []string{"CNY", "EUR"}, currencies)
}

func TestFetchRatesOn(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/2026-06-15", r.URL.Path)
		require.Equal(t, "USD", r.URL.Query().Get("from"))
		require.Equal(t, "EUR", r.URL.Query().Get("to"))
		_, _ = w.Write([]byte(`{"base":"USD","date":"2026-06-12","rates":{"EUR":0.92}}`))
	}))
	defer srv.Close()

	p, err := New(provider.Config{BaseURL: srv.URL})
	require.NoError(t, err)
	history, ok := p.(provider.HistoricalExchangeProvider)
	require.True(t, ok, "frankfurter must support historical lookups")

	rates, err := history.FetchRatesOn(
		context.Background(), "USD", []string{"EUR"},
		time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC),
	)
	require.NoError(t, err)
	require.Len(t, rates, 1)
	require.Equal(t, "EUR", rates[0].Quote)
	require.Equal(t, "0.92", rates[0].Rate.String())
	require.Equal(t, time.Date(2026, 6, 12, 0, 0, 0, 0, time.UTC), rates[0].Date)
}

func TestErrorsAndTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusTooManyRequests)
	}))
	defer srv.Close()

	p, err := New(provider.Config{BaseURL: srv.URL, Timeout: time.Second})
	require.NoError(t, err)
	_, err = p.FetchRates(context.Background(), "USD", nil)
	require.Error(t, err)

	_, err = New(provider.Config{BaseURL: "ftp://example.com"})
	require.Error(t, err)
}
