//go:build integration

// Auth integration tests run against a REAL PostgreSQL instance.
//
//	CADENCE_DATABASE_HOST=192.168.1.202 CADENCE_DATABASE_PORT=5432 \
//	CADENCE_DATABASE_USER=cadence CADENCE_DATABASE_PASSWORD=<pw> \
//	CADENCE_DATABASE_NAME=cadence CADENCE_DATABASE_SSLMODE=disable
//	go test -tags=integration ./internal/identity/
//
// They cover service-side user creation, username login, session lifecycle,
// duplicate detection, CSRF rejection, password change revocation and login
// rate limiting. Public registration is intentionally disabled.

package identity

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"cadence/internal/platform/config"
	"cadence/internal/platform/database"
	"cadence/internal/platform/httpserver"
	"cadence/internal/platform/security"
	pkgerrors "cadence/pkg/errors"
)

func setupServer(t *testing.T) (*httptest.Server, *pgxpool.Pool) {
	t.Helper()
	return setupServerWithRate(t, security.NewRateLimiter(1000, time.Minute))
}

func setupServerWithRate(t *testing.T, limiter *security.RateLimiter) (*httptest.Server, *pgxpool.Pool) {
	t.Helper()

	dbURL, err := config.DatabaseURLFromEnv()
	require.NoError(t, err)
	if dbURL == "" {
		t.Skip("CADENCE_DATABASE_HOST not set; skipping integration test")
	}
	pool, err := pgxpool.New(t.Context(), dbURL)
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	gdb, err := database.NewGORM(pool)
	require.NoError(t, err)
	repo := NewRepository(gdb)
	svc := NewService(repo, SessionTTL)
	auth := NewMiddleware(svc, "test_session", testLogger())
	h := NewHandler(svc, HandlerConfig{
		CookieName: "test_session",
		// Generous except for the focused rate-limit test.
		LoginRate: limiter,
	}, testLogger())
	h.SetMiddleware(auth)

	srv := httptest.NewServer(httpserver.Router(config.HTTP{}, testLogger(), nil,
		func(cr chi.Router) { cr.Route("/api/v1", h.Routes) }))
	t.Cleanup(srv.Close)
	return srv, pool
}

func newIdentityService(t *testing.T, pool *pgxpool.Pool) *Service {
	t.Helper()
	gdb, err := database.NewGORM(pool)
	require.NoError(t, err)
	return NewService(NewRepository(gdb), SessionTTL)
}

// client is a browser-ish client that honors cookies and sends the
// anti-CSRF header on every write.
type client struct {
	t  *testing.T
	hc *http.Client
}

func newClient(t *testing.T) *client {
	jar, err := cookiejar.New(nil)
	require.NoError(t, err)
	return &client{t: t, hc: &http.Client{Jar: jar, Timeout: 10 * time.Second}}
}

func (c *client) do(method, url string, body any) (int, map[string]any) {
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

func testLogger() *slog.Logger {
	return slog.New(slog.DiscardHandler)
}

func uniqueEmail() string {
	return fmt.Sprintf("it-%s@test.cadence.dev", uuid.NewString()[:12])
}

func uniqueUsername() string {
	return fmt.Sprintf("it-%s", uuid.NewString()[:12])
}

func TestCreateUserCreatesWorkspaceAndDefaults(t *testing.T) {
	srv, pool := setupServer(t)
	svc := newIdentityService(t, pool)

	userName := uniqueUsername()
	email := uniqueEmail()
	result, err := svc.CreateUser(t.Context(), userName, email, "password1")
	require.NoError(t, err)

	// Login uses the username, not the email.
	c := newClient(t)
	status, body := c.do("POST", srv.URL+"/api/v1/auth/login", map[string]string{
		"username": userName,
		"password": "password1",
	})
	require.Equal(t, 200, status, "body: %v", body)
	user := body["user"].(map[string]any)
	require.Equal(t, userName, user["user_name"])
	require.Equal(t, email, user["email"])

	// The session carries the same profile.
	status, body = c.do("GET", srv.URL+"/api/v1/auth/session", nil)
	require.Equal(t, 200, status, "body: %v", body)
	require.Equal(t, userName, body["user"].(map[string]any)["user_name"])
	createdAt, _ := body["user"].(map[string]any)["created_at"].(string)
	require.NotEmpty(t, createdAt)
	require.NotContains(t, createdAt, "0001-01-01")

	// The workspace got the default dictionaries.
	var nCat, nChannel int
	require.NoError(t, pool.QueryRow(t.Context(),
		`SELECT count(*) FILTER (WHERE kind IN ('subscription_category', 'equipment_category')),
		        count(*) FILTER (WHERE kind = 'purchase_channel')
		 FROM cadence_dictionary_item WHERE workspace_id = $1`, result.WorkspaceID).Scan(&nCat, &nChannel))
	require.Equal(t, 18, nCat, "default categories (plan 4.5)")
	require.Equal(t, 6, nChannel, "default purchase channels")

	// The public registration endpoint is gone.
	status, _ = newClient(t).do("POST", srv.URL+"/api/v1/auth/register", map[string]string{
		"username": "other", "password": "password1",
	})
	require.Equal(t, http.StatusNotFound, status)
}

func TestCreateUserWithoutEmail(t *testing.T) {
	srv, pool := setupServer(t)
	svc := newIdentityService(t, pool)

	userName := uniqueUsername()
	result, err := svc.CreateUser(t.Context(), userName, "", "password1")
	require.NoError(t, err)
	require.Nil(t, result.User.Email)

	c := newClient(t)
	status, body := c.do("POST", srv.URL+"/api/v1/auth/login", map[string]string{
		"username": userName,
		"password": "password1",
	})
	require.Equal(t, 200, status, "body: %v", body)
	require.Nil(t, body["user"].(map[string]any)["email"])
}

func TestCreateUserRejectsDuplicateUsernameAndEmail(t *testing.T) {
	_, pool := setupServer(t)
	svc := newIdentityService(t, pool)

	userName := uniqueUsername()
	email := uniqueEmail()
	_, err := svc.CreateUser(t.Context(), userName, email, "password1")
	require.NoError(t, err)

	// Username matching is case-insensitive.
	_, err = svc.CreateUser(t.Context(), strings.ToUpper(userName), "", "password1")
	conflict := pkgerrors.AsError(err)
	require.NotNil(t, conflict)
	require.Equal(t, http.StatusConflict, conflict.Status)
	require.Contains(t, conflict.Details, "username")

	_, err = svc.CreateUser(t.Context(), uniqueUsername(), email, "password1")
	conflict = pkgerrors.AsError(err)
	require.NotNil(t, conflict)
	require.Equal(t, http.StatusConflict, conflict.Status)
	require.Contains(t, conflict.Details, "email")
}

func TestLoginFlowAndLogout(t *testing.T) {
	srv, pool := setupServer(t)
	svc := newIdentityService(t, pool)

	userName := uniqueUsername()
	email := uniqueEmail()
	_, err := svc.CreateUser(t.Context(), userName, email, "password1")
	require.NoError(t, err)

	// Fresh client: no session cookie.
	fresh := newClient(t)
	status, body := fresh.do("GET", srv.URL+"/api/v1/auth/session", nil)
	require.Equal(t, 401, status, "body: %v", body)

	// Email is not a login identifier anymore.
	status, _ = fresh.do("POST", srv.URL+"/api/v1/auth/login", map[string]string{
		"username": email, "password": "password1",
	})
	require.Equal(t, 401, status)

	// Wrong password reveals nothing user-specific.
	status, body = fresh.do("POST", srv.URL+"/api/v1/auth/login", map[string]string{
		"username": userName, "password": "wrongpass1",
	})
	require.Equal(t, 401, status, "body: %v", body)

	// Correct login, with case-insensitive username lookup.
	status, body = fresh.do("POST", srv.URL+"/api/v1/auth/login", map[string]string{
		"username": strings.ToUpper(userName), "password": "password1",
	})
	require.Equal(t, 200, status, "body: %v", body)
	require.Equal(t, userName, body["user"].(map[string]any)["user_name"])

	// Session is now valid.
	status, _ = fresh.do("GET", srv.URL+"/api/v1/auth/session", nil)
	require.Equal(t, 200, status)

	// Logout kills the session.
	status, _ = fresh.do("POST", srv.URL+"/api/v1/auth/logout", nil)
	require.Equal(t, 200, status)
	status, _ = fresh.do("GET", srv.URL+"/api/v1/auth/session", nil)
	require.Equal(t, 401, status)
}

func TestCSRFHeaderRequiredOnWrites(t *testing.T) {
	srv, _ := setupServer(t)

	// A state-changing request without X-Requested-With must be rejected
	// by the CSRF check, even before authentication is considered.
	req, err := http.NewRequest("POST", srv.URL+"/api/v1/auth/logout", bytes.NewReader([]byte(`{}`)))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, 403, resp.StatusCode)
}

func TestChangePasswordRevokesSessions(t *testing.T) {
	srv, pool := setupServer(t)
	svc := newIdentityService(t, pool)

	userName := uniqueUsername()
	_, err := svc.CreateUser(t.Context(), userName, uniqueEmail(), "password1")
	require.NoError(t, err)

	c := newClient(t)
	status, _ := c.do("POST", srv.URL+"/api/v1/auth/login", map[string]string{
		"username": userName, "password": "password1",
	})
	require.Equal(t, 200, status)

	// A second client on the same account.
	other := newClient(t)
	status, _ = other.do("POST", srv.URL+"/api/v1/auth/login", map[string]string{
		"username": userName, "password": "password1",
	})
	require.Equal(t, 200, status)

	// Change the password from the first client.
	status, body := c.do("POST", srv.URL+"/api/v1/auth/change-password", map[string]string{
		"current_password": "password1",
		"new_password":     "newpassword1",
	})
	require.Equal(t, 200, status, "body: %v", body)

	// The other (potentially stolen) session is dead.
	status, _ = other.do("GET", srv.URL+"/api/v1/auth/session", nil)
	require.Equal(t, 401, status)

	// The changing client keeps its fresh session.
	status, _ = c.do("GET", srv.URL+"/api/v1/auth/session", nil)
	require.Equal(t, 200, status)

	// Old password no longer logs in; the new one does.
	status, _ = other.do("POST", srv.URL+"/api/v1/auth/login", map[string]string{
		"username": userName, "password": "password1",
	})
	require.Equal(t, 401, status)
	status, _ = other.do("POST", srv.URL+"/api/v1/auth/login", map[string]string{
		"username": userName, "password": "newpassword1",
	})
	require.Equal(t, 200, status)
}

func TestCreateUserValidationErrors(t *testing.T) {
	_, pool := setupServer(t)
	svc := newIdentityService(t, pool)

	_, err := svc.CreateUser(t.Context(), "", "", "password1")
	vo := pkgerrors.AsError(err)
	require.NotNil(t, vo)
	require.Equal(t, http.StatusBadRequest, vo.Status)
	require.Contains(t, vo.Details, "username")

	_, err = svc.CreateUser(t.Context(), uniqueUsername(), "not-an-email", "password1")
	vo = pkgerrors.AsError(err)
	require.NotNil(t, vo)
	require.Contains(t, vo.Details, "email")

	_, err = svc.CreateUser(t.Context(), uniqueUsername(), "", "short")
	vo = pkgerrors.AsError(err)
	require.NotNil(t, vo)
	require.Contains(t, vo.Details, "password")
}

func TestLoginRateLimited(t *testing.T) {
	srv, pool := setupServerWithRate(t, security.NewRateLimiter(2, time.Minute))
	svc := newIdentityService(t, pool)

	userName := uniqueUsername()
	_, err := svc.CreateUser(t.Context(), userName, "", "password1")
	require.NoError(t, err)

	c := newClient(t)
	for i := 0; i < 2; i++ {
		status, _ := c.do("POST", srv.URL+"/api/v1/auth/login", map[string]string{
			"username": userName, "password": "wrongpass1",
		})
		require.Equal(t, 401, status)
	}

	// Even the correct password is blocked until the window expires.
	status, _ := c.do("POST", srv.URL+"/api/v1/auth/login", map[string]string{
		"username": userName, "password": "password1",
	})
	require.Equal(t, 429, status)
}
