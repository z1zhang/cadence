package erapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"cadence/internal/provider"
)

func TestFetchRates(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/latest/USD", r.URL.Path)
		_, _ = w.Write([]byte(`{
			"result":"success",
			"base_code":"USD",
			"time_last_update_unix":1762387200,
			"rates":{"USD":1,"EUR":0.92,"CNY":7.12,"JPY":150.1}
		}`))
	}))
	defer srv.Close()

	p, err := New(provider.Config{BaseURL: srv.URL})
	require.NoError(t, err)

	rates, err := p.FetchRates(context.Background(), "USD", []string{"EUR", "CNY"})
	require.NoError(t, err)
	require.Len(t, rates, 2)
	require.Equal(t, "CNY", rates[0].Quote)
	require.Equal(t, "7.12", rates[0].Rate.String())
	require.Equal(t, time.Unix(1762387200, 0).UTC(), rates[0].Date)
}

func TestProviderError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"result":"error","error-type":"unsupported-code"}`))
	}))
	defer srv.Close()

	p, err := New(provider.Config{BaseURL: srv.URL})
	require.NoError(t, err)
	_, err = p.FetchRates(context.Background(), "USD", nil)
	require.ErrorContains(t, err, "unsupported-code")
}
