//go:build integration

// Auth integration tests run against a REAL PostgreSQL instance.
//
//	CADENCE_DATABASE_URL=postgres://cadence:<pw>@192.168.1.202:5432/cadence?sslmode=disable
//	go test -tags=integration ./internal/identity/
//
// They cover the registration -> login -> session -> logout flow,
// duplicate email, wrong password, CSRF rejection, password change
// session revocation and the personal workspace bootstrap.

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
)

func setupServer(t *testing.T) (*httptest.Server, *pgxpool.Pool) {
	t.Helper()

	dbURL := config.Env("DATABASE_URL")
	if dbURL == "" {
		t.Skip("CADENCE_DATABASE_URL not set; skipping integration test")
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
		Secure:     false,
		// High limit: rate limiting correctness is covered by its own
		// focused test, not by starving these flows.
		LoginRate: security.NewRateLimiter(1000, time.Minute),
	}, testLogger())
	h.SetMiddleware(auth)

	srv := httptest.NewServer(httpserver.Router(config.HTTP{}, testLogger(), nil,
		func(cr chi.Router) { cr.Route("/api/v1", h.Routes) }))
	t.Cleanup(srv.Close)
	return srv, pool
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

func TestRegisterCreatesUserWorkspaceAndDefaults(t *testing.T) {
	srv, pool := setupServer(t)
	c := newClient(t)

	email := uniqueEmail()
	status, body := c.do("POST", srv.URL+"/api/v1/auth/register", map[string]string{
		"email":        email,
		"password":     "password1",
		"display_name": "Integration Tester",
	})
	require.Equal(t, 201, status, "body: %v", body)

	// The registration session works immediately.
	status, body = c.do("GET", srv.URL+"/api/v1/auth/session", nil)
	require.Equal(t, 200, status, "body: %v", body)
	require.Equal(t, email, body["user"].(map[string]any)["email"])
	// The profile carries a real created_at, not Go's zero time: the
	// session lookup must project the column.
	createdAt, _ := body["user"].(map[string]any)["created_at"].(string)
	require.NotEmpty(t, createdAt)
	require.NotContains(t, createdAt, "0001-01-01",
		"created_at must come from the user row, got %q", createdAt)

	// The workspace got the default categories and payment methods.
	var userID uuid.UUID
	require.NoError(t, pool.QueryRow(t.Context(),
		`SELECT id FROM "cadence_user" WHERE email = $1`, email).Scan(&userID))
	wsID := personalWorkspaceID(t, pool, userID)

	var nCat, nChannel int
	require.NoError(t, pool.QueryRow(t.Context(),
		`SELECT count(*) FILTER (WHERE kind IN ('subscription_category', 'equipment_category')),
		        count(*) FILTER (WHERE kind = 'purchase_channel')
		 FROM cadence_dictionary_item WHERE workspace_id = $1`, wsID).Scan(&nCat, &nChannel))
	// 9 subscription categories + 9 equipment categories share the table.
	require.Equal(t, 18, nCat, "default categories (plan §4.5)")
	require.Equal(t, 6, nChannel, "default purchase channels")
}

func TestRegisterDuplicateEmail(t *testing.T) {
	srv, _ := setupServer(t)
	c := newClient(t)

	email := uniqueEmail()
	status, _ := c.do("POST", srv.URL+"/api/v1/auth/register", map[string]string{
		"email": email, "password": "password1", "display_name": "A",
	})
	require.Equal(t, 201, status)

	status, body := c.do("POST", srv.URL+"/api/v1/auth/register", map[string]string{
		"email": email, "password": "password1", "display_name": "B",
	})
	require.Equal(t, 409, status, "body: %v", body)
}

func TestLoginFlowAndLogout(t *testing.T) {
	srv, _ := setupServer(t)
	reg := newClient(t)

	email := uniqueEmail()
	status, _ := reg.do("POST", srv.URL+"/api/v1/auth/register", map[string]string{
		"email": email, "password": "password1", "display_name": "A",
	})
	require.Equal(t, 201, status)

	// Fresh client: no session cookie.
	fresh := newClient(t)
	status, body := fresh.do("GET", srv.URL+"/api/v1/auth/session", nil)
	require.Equal(t, 401, status, "body: %v", body)

	// Wrong password reveals nothing user-specific.
	status, body = fresh.do("POST", srv.URL+"/api/v1/auth/login", map[string]string{
		"email": email, "password": "wrongpass1",
	})
	require.Equal(t, 401, status, "body: %v", body)

	// Correct login.
	status, body = fresh.do("POST", srv.URL+"/api/v1/auth/login", map[string]string{
		"email": email, "password": "password1",
	})
	require.Equal(t, 200, status, "body: %v", body)
	require.Equal(t, email, body["user"].(map[string]any)["email"])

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
	srv, _ := setupServer(t)
	c := newClient(t)

	email := uniqueEmail()
	status, _ := c.do("POST", srv.URL+"/api/v1/auth/register", map[string]string{
		"email": email, "password": "password1", "display_name": "A",
	})
	require.Equal(t, 201, status)

	// A second client on the same account.
	other := newClient(t)
	status, _ = other.do("POST", srv.URL+"/api/v1/auth/login", map[string]string{
		"email": email, "password": "password1",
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
		"email": email, "password": "password1",
	})
	require.Equal(t, 401, status)
	status, _ = other.do("POST", srv.URL+"/api/v1/auth/login", map[string]string{
		"email": email, "password": "newpassword1",
	})
	require.Equal(t, 200, status)
}

func TestRegisterValidationErrors(t *testing.T) {
	srv, _ := setupServer(t)
	c := newClient(t)

	status, body := c.do("POST", srv.URL+"/api/v1/auth/register", map[string]string{
		"email": "not-an-email", "password": "password1",
	})
	require.Equal(t, 400, status, "body: %v", body)

	status, body = c.do("POST", srv.URL+"/api/v1/auth/register", map[string]string{
		"email": uniqueEmail(), "password": "short",
	})
	require.Equal(t, 400, status, "body: %v", body)
}

// personalWorkspaceID resolves the user's personal workspace.
func personalWorkspaceID(t *testing.T, pool *pgxpool.Pool, userID uuid.UUID) uuid.UUID {
	t.Helper()
	var wsID uuid.UUID
	require.NoError(t, pool.QueryRow(t.Context(),
		`SELECT w.id FROM cadence_workspace w
		 JOIN cadence_workspace_member m ON m.workspace_id = w.id
		 WHERE m.user_id = $1 AND w.type = 'personal'`, userID).Scan(&wsID))
	return wsID
}
