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
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"cadence/internal/app"
	"cadence/internal/identity"
	"cadence/internal/platform/config"
	"cadence/internal/platform/database"
	"cadence/internal/platform/httpserver"
	"cadence/internal/platform/security"
	"cadence/internal/scheduler"
)

// Server is a fully-wired test instance.
type Server struct {
	URL     string
	Pool    *pgxpool.Pool
	DB      *gorm.DB
	Cleanup func()
}

// NewServer builds the application against the configured CADENCE_DATABASE_*
// settings.
func NewServer(t *testing.T) *Server {
	t.Helper()

	dbURL, err := config.DatabaseURLFromEnv()
	require.NoError(t, err)
	if dbURL == "" {
		t.Skip("CADENCE_DATABASE_HOST not set; skipping integration test")
	}
	pool, err := pgxpool.New(context.Background(), dbURL)
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	db, err := database.NewGORM(pool)
	require.NoError(t, err)

	log := slog.New(slog.DiscardHandler)

	var sched *scheduler.Scheduler
	srv := httptest.NewServer(httpserver.Router(config.HTTP{}, log, nil, func(r chi.Router) {
		sched = app.Mount(r, pool, db, app.Config{
			CookieName: "test_session",
			SessionTTL: identity.SessionTTL,
			// Generous: tests register/login many users rapidly.
			LoginRate: security.NewRateLimiter(1000, time.Minute),
		}, log)
	}))
	// Jobs stay disabled: a running tick would expire fixtures owned by
	// other packages. /jobs still lists the definitions.
	if sched != nil {
		sched.Start(context.Background(), nil, false)
	}
	t.Cleanup(srv.Close)

	return &Server{URL: srv.URL, Pool: pool, DB: db}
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

// RawDo performs a request with the client's cookie jar and returns the
// raw response (binary bodies, headers). The caller closes the body.
func (c *Client) RawDo(req *http.Request) (*http.Response, error) {
	return c.hc.Do(req)
}

// DoMultipart uploads one file field (used by the asset tests). Returns
// the status and the decoded JSON body.
func (c *Client) DoMultipart(method, url, field, filename string, data []byte) (int, map[string]any) {
	c.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	part, err := mw.CreateFormFile(field, filename)
	require.NoError(c.t, err)
	_, err = part.Write(data)
	require.NoError(c.t, err)
	require.NoError(c.t, mw.Close())

	req, err := http.NewRequest(method, url, &buf)
	require.NoError(c.t, err)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("X-Requested-With", "XMLHttpRequest")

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

// RegisterUser creates a unique user through the identity service and
// returns a logged-in client plus the username. The workspace is switched
// to USD for tests that use USD fixtures; use RegisterUserWithDefaultCurrency
// when asserting the product default.
func RegisterUser(t *testing.T, s *Server) (*Client, string) {
	t.Helper()
	return registerUser(t, s, "USD")
}

// RegisterUserWithDefaultCurrency creates a unique user without changing
// the workspace's default base currency.
func RegisterUserWithDefaultCurrency(t *testing.T, s *Server) (*Client, string) {
	t.Helper()
	return registerUser(t, s, "")
}

func registerUser(t *testing.T, s *Server, baseCurrency string) (*Client, string) {
	t.Helper()
	userName := fmt.Sprintf("it-%s", uuid.NewString()[:12])
	svc := identity.NewService(identity.NewRepository(s.DB), identity.SessionTTL)
	result, err := svc.CreateUser(context.Background(), userName, "", "password1")
	require.NoError(t, err, "create test user")
	if baseCurrency != "" {
		require.NoError(t, s.DB.Exec(
			"UPDATE cadence_workspace SET base_currency = ? WHERE id = ?",
			baseCurrency, result.WorkspaceID,
		).Error)
	}

	c := NewClient(t)
	status, body := c.Do("POST", s.URL+"/api/v1/auth/login", map[string]string{
		"username": userName,
		"password": "password1",
	}, nil)
	require.Equal(t, 200, status, "login failed: %v", body)
	return c, userName
}

// LoginUser returns a second independent client for the same account
// (own session) — used for concurrency tests.
func LoginUser(t *testing.T, s *Server, userName string) *Client {
	t.Helper()
	c := NewClient(t)
	status, body := c.Do("POST", s.URL+"/api/v1/auth/login", map[string]string{
		"username": userName,
		"password": "password1",
	}, nil)
	require.Equal(t, 200, status, "login failed: %v", body)
	return c
}
