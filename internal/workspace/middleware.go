package workspace

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/google/uuid"

	"subtrack/internal/identity"
	"subtrack/internal/platform/httpserver"
	pkgerrors "subtrack/pkg/errors"
)

// HeaderWorkspaceID optionally pins the workspace for a request. The
// server always verifies membership before honoring it.
const HeaderWorkspaceID = "X-Workspace-ID"

// Middleware resolves the authorized workspace scope. Must run after
// identity.RequireLogin.
type Middleware struct {
	repo Repository
	log  *slog.Logger
}

// NewMiddleware builds the workspace middleware.
func NewMiddleware(repo Repository, log *slog.Logger) *Middleware {
	return &Middleware{repo: repo, log: log}
}

// RequireWorkspace resolves the workspace scope and stores it in the
// request context. Run behind RequireLogin.
func (m *Middleware) RequireWorkspace(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		login, ok := identity.LoginFromContext(r.Context())
		if !ok {
			// Misconfigured route wiring, not a client error.
			m.log.Error("workspace middleware ran without an authenticated principal",
				"path", r.URL.Path)
			httpserver.RespondError(w, r, m.log, pkgerrors.ErrUnauthorized)
			return
		}

		var auth Authorized
		var err error

		if raw := r.Header.Get(HeaderWorkspaceID); raw != "" {
			auth, err = m.resolveExplicit(r.Context(), login.User.ID, raw)
		} else {
			auth, err = m.resolvePersonal(r.Context(), login.User.ID)
		}
		if err != nil {
			httpserver.RespondError(w, r, m.log, err)
			return
		}

		next.ServeHTTP(w, r.WithContext(WithContext(r.Context(), auth)))
	})
}

func (m *Middleware) resolvePersonal(ctx context.Context, userID uuid.UUID) (Authorized, error) {
	ws, err := m.repo.PersonalForUser(ctx, userID)
	if err != nil {
		return Authorized{}, err
	}
	return Authorized{Workspace: ws, Role: RoleOwner}, nil
}

func (m *Middleware) resolveExplicit(ctx context.Context, userID uuid.UUID, raw string) (Authorized, error) {
	id, err := uuid.Parse(raw)
	if err != nil {
		return Authorized{}, pkgerrors.ErrValidation.WithDetails(
			pkgerrors.Field(HeaderWorkspaceID, "must be a UUID"))
	}
	// Membership check — never trust the client's workspace ID.
	role, err := m.repo.RoleFor(ctx, id, userID)
	if err != nil {
		// A missing membership is a permission problem, not "not found":
		// the caller must not learn that this workspace exists.
		return Authorized{}, pkgerrors.ErrForbidden
	}
	ws, err := m.repo.GetByID(ctx, id)
	if err != nil {
		return Authorized{}, err
	}
	return Authorized{Workspace: ws, Role: role}, nil
}
