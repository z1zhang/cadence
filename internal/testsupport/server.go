//go:build integration

// Package testsupport assembles the full application for integration
// tests. Wiring is shared with production via internal/app — the
// tested assembly IS the production assembly; this package only adds
// the HTTP test harness (cookie-jar clients, per-test users).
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

	"subtrack/internal/app"
	"subtrack/internal/identity"
	"subtrack/internal/platform/config"
	"subtrack/internal/platform/httpserver"
	"subtrack/internal/platform/security"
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

	srv := httptest.NewServer(httpserver.Router(config.HTTP{}, log, nil, func(r chi.Router) {
		app.Mount(r, pool, app.Config{
			CookieName: "test_session",
			Secure:     false,
			SessionTTL: identity.SessionTTL,
			// Generous: tests register/login many users rapidly.
			LoginRate: security.NewRateLimiter(1000, time.Minute),
		}, log)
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

// DoUnchecked is Do without testing assertions: it returns the raw
// status and body instead of asserting, so it is safe to call from
// non-test goroutines (require.FailNow is only legal on the test
// goroutine). The caller reports failures.
func (c *Client) DoUnchecked(method, url string, body any, headers map[string]string) (int, []byte, error) {
	var reader io.Reader
	if body != nil {
		buf, err := json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
		reader = bytes.NewReader(buf)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		return 0, nil, err
	}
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
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return resp.StatusCode, raw, err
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

// LoginUser returns a second independent client for the same account
// (own session) — used for concurrency tests.
func LoginUser(t *testing.T, s *Server, email string) *Client {
	t.Helper()
	c := NewClient(t)
	status, body := c.Do("POST", s.URL+"/api/v1/auth/login", map[string]string{
		"email":    email,
		"password": "password1",
	}, nil)
	require.Equal(t, 200, status, "login failed: %v", body)
	return c
}
