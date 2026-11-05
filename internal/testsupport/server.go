//go:build integration

// Package testsupport assembles the full application (identity,
// workspace, business domains) for integration tests — the same wiring
// as cmd/api/main.go.
package testsupport

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"subtrack/internal/analytics"
	"subtrack/internal/category"
	"subtrack/internal/currency"
	"subtrack/internal/identity"
	"subtrack/internal/importexport"
	"subtrack/internal/payment"
	"subtrack/internal/paymentmethod"
	"subtrack/internal/platform/config"
	"subtrack/internal/platform/httpserver"
	"subtrack/internal/platform/security"
	"subtrack/internal/subscription"
	"subtrack/internal/workspace"
)

// Server is a fully-wired test instance.
type Server struct {
	URL     string
	Pool    *pgxpool.Pool
	Cleanup func()
}

// NewServer builds the application against SUBTRACK_DATABASE_URL.
func NewServer(t *testing.T) *Server {
	t.Helper()

	dbURL := os.Getenv("SUBTRACK_DATABASE_URL")
	if dbURL == "" {
		t.Skip("SUBTRACK_DATABASE_URL not set; skipping integration test")
	}
	pool, err := pgxpool.New(context.Background(), dbURL)
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	log := slog.New(slog.DiscardHandler)

	repo := identity.NewRepository(pool)
	identitySvc := identity.NewService(repo)
	auth := identity.NewMiddleware(identitySvc, "test_session", log)
	identityHandler := identity.NewHandler(identitySvc, identity.HandlerConfig{
		CookieName: "test_session",
		Secure:     false,
		LoginRate:  security.NewRateLimiter(1000, time.Minute),
	}, log)
	identityHandler.SetMiddleware(auth)

	wsMiddleware := workspace.NewMiddleware(workspace.NewRepository(pool), log)
	wsHandler := workspace.NewHandler(workspace.NewService(workspace.NewRepository(pool)), log)
	categoryHandler := category.NewHandler(category.NewService(pool), log)
	currencyHandler := currency.NewHandler(currency.NewService(pool), log)
	paymentMethodHandler := paymentmethod.NewHandler(paymentmethod.NewService(pool), log)
	subscriptionHandler := subscription.NewHandler(subscription.NewService(subscription.NewRepository(pool)), log)
	paymentHandler := payment.NewHandler(payment.NewService(pool), log)
	analyticsHandler := analytics.NewHandler(analytics.NewService(pool), log)
	importExportHandler := importexport.NewHandler(pool, log)

	srv := httptest.NewServer(httpserver.Router(config.HTTP{}, log, nil, func(r chi.Router) {
		r.Route("/api/v1", func(r chi.Router) {
			identityHandler.Routes(r)
			r.Group(func(r chi.Router) {
				r.Use(auth.RequireLogin)
				r.Use(wsMiddleware.RequireWorkspace)
				wsHandler.Routes(r)
				categoryHandler.Routes(r)
				currencyHandler.Routes(r)
				paymentMethodHandler.Routes(r)
				subscriptionHandler.Routes(r)
				paymentHandler.Routes(r)
				analyticsHandler.Routes(r)
				importExportHandler.Routes(r)
			})
		})
	}))
	t.Cleanup(srv.Close)

	return &Server{URL: srv.URL, Pool: pool}
}

// Client is a browser-ish HTTP client with a cookie jar and the
// anti-CSRF header on writes.
type Client struct {
	t  *testing.T
	hc *http.Client
}

// NewClient builds an independent client (own cookie jar = own session).
func NewClient(t *testing.T) *Client {
	jar, err := cookiejar.New(nil)
	require.NoError(t, err)
	return &Client{t: t, hc: &http.Client{Jar: jar, Timeout: 10 * time.Second}}
}

// Do performs a request; body (if non-nil) is JSON-encoded. Returns the
// status and the decoded JSON body.
func (c *Client) Do(method, url string, body any, headers map[string]string) (int, map[string]any) {
	c.t.Helper()
	var reader io.Reader
	if body != nil {
		buf, err := json.Marshal(body)
		require.NoError(c.t, err)
		reader = bytes.NewReader(buf)
	}
	req, err := http.NewRequest(method, url, reader)
	require.NoError(c.t, err)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if method != http.MethodGet && method != http.MethodHead {
		req.Header.Set("X-Requested-With", "XMLHttpRequest")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := c.hc.Do(req)
	require.NoError(c.t, err)
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	require.NoError(c.t, err)
	var out map[string]any
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &out)
	}
	return resp.StatusCode, out
}

// RegisterUser registers a unique user and returns the client with its
// session cookie set plus the user's email.
func RegisterUser(t *testing.T, s *Server) (*Client, string) {
	t.Helper()
	c := NewClient(t)
	email := fmt.Sprintf("it-%s@test.subtrack.dev", uuid.NewString()[:12])
	status, body := c.Do("POST", s.URL+"/api/v1/auth/register", map[string]string{
		"email":        email,
		"password":     "password1",
		"display_name": "Isolation Tester",
	}, nil)
	require.Equal(t, 201, status, "register failed: %v", body)
	return c, email
}
