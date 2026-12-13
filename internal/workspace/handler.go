package workspace

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"cadence/internal/platform/httpserver"
	pkgerrors "cadence/pkg/errors"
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

type currentResponse struct {
	Workspace WorkspaceDTO `json:"workspace"`
	Role      string       `json:"role"`
}

type updateResponse struct {
	Workspace WorkspaceDTO `json:"workspace"`
}

// Routes mounts workspace endpoints. Requires auth + workspace scope.
func (h *Handler) Routes(r chi.Router) {
	r.Get("/workspaces/current", h.current)
	r.Patch("/workspaces/current", h.update)
}

// WorkspaceDTO is the wire representation.
type WorkspaceDTO struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	Type             string `json:"type"`
	BaseCurrency     string `json:"base_currency"`
	Timezone         string `json:"timezone"`
	DisplayConverted bool   `json:"display_converted"`
	CreatedAt        string `json:"created_at"`
	UpdatedAt        string `json:"updated_at"`
}

func toDTO(ws Workspace) WorkspaceDTO {
	return WorkspaceDTO{
		ID:               ws.ID.String(),
		Name:             ws.Name,
		Type:             ws.Type,
		BaseCurrency:     ws.BaseCurrency,
		Timezone:         ws.Timezone,
		DisplayConverted: ws.DisplayConverted,
		CreatedAt:        ws.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt:        ws.UpdatedAt.UTC().Format(time.RFC3339),
	}
}

func (h *Handler) current(w http.ResponseWriter, r *http.Request) {
	auth, ok := FromContext(r.Context())
	if !ok {
		httpserver.RespondError(w, r, h.log, pkgerrors.ErrForbidden)
		return
	}
	httpserver.WriteJSON(w, http.StatusOK, currentResponse{
		Workspace: toDTO(auth.Workspace),
		Role:      auth.Role,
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
	httpserver.WriteJSON(w, http.StatusOK, updateResponse{Workspace: toDTO(updated)})
}
