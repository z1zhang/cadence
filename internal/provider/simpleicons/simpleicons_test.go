package simpleicons

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"cadence/internal/provider"
)

func TestSearchFallsBackToFirstWord(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/youtube":
			_, _ = w.Write([]byte("<svg></svg>"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	p, err := New(provider.Config{BaseURL: srv.URL})
	require.NoError(t, err)
	icons, err := p.SearchIcons(context.Background(), "YouTube Premium", 5)
	require.NoError(t, err)
	require.Len(t, icons, 1)
	require.Equal(t, "youtube", icons[0].Slug)
	require.Equal(t, srv.URL+"/youtube", icons[0].PreviewURL)
}

func TestSlugify(t *testing.T) {
	require.Equal(t, "chatgpt-plus", slugify("ChatGPT Plus"))
	require.Equal(t, "acme-cloud", slugify("  Acme_Cloud  "))
	require.Equal(t, "", slugify("+++"))
	require.Equal(t, []string{"youtube-premium", "youtube"}, candidates("YouTube Premium"))
}
