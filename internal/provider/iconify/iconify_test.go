package iconify

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"cadence/internal/provider"
)

func TestSearchIcons(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/search", r.URL.Path)
		require.Equal(t, "netflix", r.URL.Query().Get("query"))
		require.Equal(t, "2", r.URL.Query().Get("limit"))
		_, _ = w.Write([]byte(`{"icons":["simple-icons:netflix","logos:netflix-icon"]}`))
	}))
	defer srv.Close()

	p, err := New(provider.Config{BaseURL: srv.URL})
	require.NoError(t, err)
	icons, err := p.SearchIcons(context.Background(), "netflix", 2)
	require.NoError(t, err)
	require.Len(t, icons, 2)
	require.Equal(t, "simple-icons:netflix", icons[0].Slug)
	require.Equal(t, srv.URL+"/simple-icons/netflix.svg", icons[0].PreviewURL)
	require.Equal(t, "iconify", icons[0].Provider)
	require.Equal(t, "svg", icons[0].Format)
}

func TestSearchError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "rate limited", http.StatusTooManyRequests)
	}))
	defer srv.Close()

	p, err := New(provider.Config{BaseURL: srv.URL})
	require.NoError(t, err)
	_, err = p.SearchIcons(context.Background(), "x", 5)
	require.Error(t, err)
}
