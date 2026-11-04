package workspace

import (
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"

	"subtrack/internal/platform/httpserver"
	pkgerrors "subtrack/pkg/errors"
)

// Handler exposes /workspaces/current (plan §8.2).
type Handler struct {
	svc *Service
	log *slog.Logger
}

// NewHandler builds the handler.
func NewHandler(svc *Service, log *slog.Logger) *Handler {
	return &Handler{svc: svc, log: log}
}

// Routes mounts workspace endpoints. Requires auth + workspace scope.
func (h *Handler) Routes(r chi.Router) {
	r.Get("/workspaces/current", h.current)
	r.Patch("/workspaces/current", h.update)
}

func workspacePayload(ws Workspace) map[string]any {
	return map[string]any{
		"id":            ws.ID.String(),
		"name":          ws.Name,
		"type":          ws.Type,
		"base_currency": ws.BaseCurrency,
		"timezone":      ws.Timezone,
		"created_at":    ws.CreatedAt.Format("2006-01-02T15:04:05Z07:00"),
		"updated_at":    ws.UpdatedAt.Format("2006-01-02T15:04:05Z07:00"),
	}
}

func (h *Handler) current(w http.ResponseWriter, r *http.Request) {
	auth, ok := FromContext(r.Context())
	if !ok {
		httpserver.RespondError(w, r, h.log, pkgerrors.ErrForbidden)
		return
	}
	httpserver.WriteJSON(w, http.StatusOK, map[string]any{
		"workspace": workspacePayload(auth.Workspace),
		"role":      auth.Role,
	})
}

func (h *Handler) update(w http.ResponseWriter, r *http.Request) {
	auth, ok := FromContext(r.Context())
	if !ok {
		httpserver.RespondError(w, r, h.log, pkgerrors.ErrForbidden)
		return
	}
	if auth.Role != RoleOwner && auth.Role != RoleAdmin {
		httpserver.RespondError(w, r, h.log, pkgerrors.ErrForbidden)
		return
	}

	var req UpdateInput
	if err := httpserver.DecodeJSON(w, r, &req); err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}

	updated, err := h.svc.Update(r.Context(), auth.Workspace, req)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusOK, map[string]any{"workspace": workspacePayload(updated)})
}
