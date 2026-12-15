package identity

import (
	"context"
	"log/slog"
	"net/http"

	"cadence/internal/platform/httpserver"
	pkgerrors "cadence/pkg/errors"
)

type ctxKey int

const loginKey ctxKey = 1

// Middleware authenticates requests via the session cookie and enforces
// the CSRF policy (plan §5.5 v1.1): every state-changing request must
// carry the X-Requested-With header, which cross-site requests cannot
// set without CORS cooperation.
type Middleware struct {
	svc        *Service
	cookieName string
	log        *slog.Logger
}

// NewMiddleware builds the auth middleware.
func NewMiddleware(svc *Service, cookieName string, log *slog.Logger) *Middleware {
	return &Middleware{svc: svc, cookieName: cookieName, log: log}
}

// RequireLogin wraps handlers that need an authenticated user.
func (m *Middleware) RequireLogin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := csrfCheck(r); err != nil {
			m.error(w, r, err)
			return
		}

		cookie, err := r.Cookie(m.cookieName)
		if err != nil || cookie.Value == "" {
			m.error(w, r, pkgerrors.ErrUnauthorized)
			return
		}

		login, err := m.svc.Authenticate(r.Context(), cookie.Value)
		if err != nil {
			// The cookie is stale or revoked — drop it.
			http.SetCookie(w, &http.Cookie{
				Name:     m.cookieName,
				Value:    "",
				Path:     "/",
				MaxAge:   -1,
				HttpOnly: true,
				Secure:   requestIsHTTPS(r),
				SameSite: http.SameSiteLaxMode,
			})
			m.error(w, r, pkgerrors.ErrUnauthorized)
			return
		}

		ctx := context.WithValue(r.Context(), loginKey, login)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// csrfCheck enforces the custom-header rule for state-changing methods.
func csrfCheck(r *http.Request) error {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return nil
	}
	if r.Header.Get("X-Requested-With") != "XMLHttpRequest" {
		return pkgerrors.New(http.StatusForbidden, "csrf_rejected", "missing anti-CSRF header")
	}
	return nil
}

// LoginFromContext returns the authenticated principal, if any.
func LoginFromContext(ctx context.Context) (Login, bool) {
	login, ok := ctx.Value(loginKey).(Login)
	return login, ok
}

func (m *Middleware) error(w http.ResponseWriter, r *http.Request, err error) {
	httpserver.RespondError(w, r, m.log, err)
}
