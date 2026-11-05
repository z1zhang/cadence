package currency

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
)

func TestFrankfurterFetchParsesRates(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "USD", r.URL.Query().Get("from"))
		require.Equal(t, "EUR,CNY", r.URL.Query().Get("to"))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"base":"USD","date":"2026-11-05","rates":{"EUR":0.9231,"CNY":7.24}}`))
	}))
	defer srv.Close()

	fc := frankfurterClient{baseURL: srv.URL, http: srv.Client()}
	rates, date, err := fc.Fetch(context.Background(), "USD", []string{"EUR", "CNY"})
	require.NoError(t, err)
	require.Equal(t, "2026-11-05", date.Format("2006-01-02"))
	require.Equal(t, decimal.NewFromFloat(0.9231), rates["EUR"])
	require.Equal(t, decimal.NewFromFloat(7.24), rates["CNY"])
}

func TestFrankfurterFetchNon200(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer srv.Close()

	fc := frankfurterClient{baseURL: srv.URL, http: srv.Client()}
	_, _, err := fc.Fetch(context.Background(), "USD", []string{"EUR"})
	require.Error(t, err)
}

// The client must propagate context cancellation (worker shutdown).
func TestFrankfurterFetchContextCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	fc := frankfurterClient{baseURL: "http://127.0.0.1:0", http: &http.Client{Timeout: 5 * time.Second}}
	_, _, err := fc.Fetch(ctx, "USD", []string{"EUR"})
	require.Error(t, err)
}
