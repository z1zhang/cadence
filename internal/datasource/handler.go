package datasource

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"cadence/internal/platform/httpserver"
	"cadence/internal/platform/webutil"
	"cadence/internal/provider"
	"cadence/internal/workspace"
	pkgerrors "cadence/pkg/errors"
)

// SyncTrigger is the narrow slice of the exchange sync service this
// handler needs. Defined here (the consumer) to avoid depending on the
// exchange package.
type SyncTrigger interface {
	SyncSource(ctx context.Context, sourceID uuid.UUID) (SyncResult, error)
}

// Handler exposes /data-sources.
type Handler struct {
	svc  *Service
	sync SyncTrigger
	log  *slog.Logger
}

// NewHandler builds the handler.
func NewHandler(svc *Service, sync SyncTrigger, log *slog.Logger) *Handler {
	return &Handler{svc: svc, sync: sync, log: log}
}

// Routes mounts the endpoints. All require auth + workspace scope.
func (h *Handler) Routes(r chi.Router) {
	// Icon search (subscription logos) uses the workspace's active icon
	// source; the result set is cached per driver+query.
	r.Get("/icons/search", h.searchIcons)

	r.Route("/data-sources", func(r chi.Router) {
		r.Get("/", h.list)
		r.Post("/", h.create)
		r.Get("/providers", h.providers)

		r.Route("/{id}", func(r chi.Router) {
			r.Get("/", h.get)
			r.Patch("/", h.update)
			r.Delete("/", h.remove)
			r.Post("/test", h.test)
			r.Post("/enable", h.enable)
			r.Post("/disable", h.disable)
			r.Post("/sync", h.syncSource)
		})
	})
}

func (h *Handler) scope(r *http.Request) (workspace.Authorized, error) {
	auth, ok := workspace.FromContext(r.Context())
	if !ok {
		return workspace.Authorized{}, pkgerrors.ErrForbidden
	}
	return auth, nil
}

func (h *Handler) scopeWriter(r *http.Request) (workspace.Authorized, error) {
	auth, err := h.scope(r)
	if err != nil {
		return workspace.Authorized{}, err
	}
	if auth.Role != workspace.RoleOwner && auth.Role != workspace.RoleAdmin {
		return workspace.Authorized{}, pkgerrors.ErrForbidden
	}
	return auth, nil
}

func (h *Handler) parseID(r *http.Request) (uuid.UUID, error) {
	return webutil.UUIDParam(r, "id")
}

type listResponse struct {
	DataSources []SourceDTO `json:"data_sources"`
}

type oneResponse struct {
	DataSource SourceDTO `json:"data_source"`
}

type testResponse struct {
	Result TestResult `json:"result"`
}

type syncResponse struct {
	Result SyncResult `json:"result"`
}

type providersResponse struct {
	Providers []providerInfoDTO `json:"providers"`
}

type iconsResponse struct {
	Icons []provider.Icon `json:"icons"`
}

func (h *Handler) searchIcons(w http.ResponseWriter, r *http.Request) {
	auth, err := h.scope(r)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	icons, err := h.svc.SearchIcons(
		r.Context(), auth.Workspace.ID, r.URL.Query().Get("q"), webutil.QueryInt(r, "limit", 0))
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusOK, iconsResponse{Icons: icons})
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	auth, err := h.scope(r)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	kind := r.URL.Query().Get("kind")
	if kind == "" {
		httpserver.RespondError(w, r, h.log, webutil.Field("kind", "is required"))
		return
	}
	items, err := h.svc.List(r.Context(), auth.Workspace.ID, kind)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusOK, listResponse{DataSources: items})
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	auth, err := h.scopeWriter(r)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	var in Input
	if err := httpserver.DecodeJSON(w, r, &in); err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	created, err := h.svc.Create(r.Context(), auth.Workspace.ID, in)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusCreated, oneResponse{DataSource: created})
}

func (h *Handler) providers(w http.ResponseWriter, r *http.Request) {
	if _, err := h.scope(r); err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	kind := r.URL.Query().Get("kind")
	if kind == "" {
		httpserver.RespondError(w, r, h.log, webutil.Field("kind", "is required"))
		return
	}
	infos, err := h.svc.Providers(kind)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	out := make([]providerInfoDTO, len(infos))
	for i, info := range infos {
		out[i] = providerInfoDTO{
			Driver:         info.Driver,
			Kind:           string(info.Kind),
			Name:           info.Name,
			Description:    info.Description,
			ConfigFields:   info.ConfigFields,
			RequiresSecret: info.RequiresSecret,
		}
	}
	httpserver.WriteJSON(w, http.StatusOK, providersResponse{Providers: out})
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	auth, err := h.scope(r)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	id, err := h.parseID(r)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	src, err := h.svc.Get(r.Context(), auth.Workspace.ID, id)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusOK, oneResponse{DataSource: src})
}

func (h *Handler) update(w http.ResponseWriter, r *http.Request) {
	auth, err := h.scopeWriter(r)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	id, err := h.parseID(r)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	var in UpdateInput
	if err := httpserver.DecodeJSON(w, r, &in); err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	updated, err := h.svc.Update(r.Context(), auth.Workspace.ID, id, in)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusOK, oneResponse{DataSource: updated})
}

func (h *Handler) remove(w http.ResponseWriter, r *http.Request) {
	auth, err := h.scopeWriter(r)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	id, err := h.parseID(r)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	if err := h.svc.Delete(r.Context(), auth.Workspace.ID, id); err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (h *Handler) test(w http.ResponseWriter, r *http.Request) {
	auth, err := h.scopeWriter(r)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	id, err := h.parseID(r)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	// The body is optional: absent means "test the saved configuration".
	var in TestInput
	if r.ContentLength != 0 {
		if err := httpserver.DecodeJSON(w, r, &in); err != nil {
			httpserver.RespondError(w, r, h.log, err)
			return
		}
	}
	result, err := h.svc.Test(r.Context(), auth.Workspace.ID, id, in)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusOK, testResponse{Result: result})
}

func (h *Handler) enable(w http.ResponseWriter, r *http.Request) {
	auth, err := h.scopeWriter(r)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	id, err := h.parseID(r)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	if err := h.svc.Enable(r.Context(), auth.Workspace.ID, id); err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusOK, map[string]string{"status": "enabled"})
}

func (h *Handler) disable(w http.ResponseWriter, r *http.Request) {
	auth, err := h.scopeWriter(r)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	id, err := h.parseID(r)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	if err := h.svc.Disable(r.Context(), auth.Workspace.ID, id); err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusOK, map[string]string{"status": "disabled"})
}

func (h *Handler) syncSource(w http.ResponseWriter, r *http.Request) {
	auth, err := h.scopeWriter(r)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	id, err := h.parseID(r)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	// Verify workspace membership before triggering any work.
	if _, err := h.svc.Get(r.Context(), auth.Workspace.ID, id); err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	if h.sync == nil {
		httpserver.RespondError(w, r, h.log, pkgerrors.New(
			http.StatusServiceUnavailable, "sync_unavailable", "exchange sync is not available"))
		return
	}
	result, err := h.sync.SyncSource(r.Context(), id)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	httpserver.WriteJSON(w, http.StatusOK, syncResponse{Result: result})
}

// providerInfoDTO mirrors provider.DriverInfo with JSON tags guaranteed
// at the handler boundary.
type providerInfoDTO struct {
	Driver         string                 `json:"driver"`
	Kind           string                 `json:"kind"`
	Name           string                 `json:"name"`
	Description    string                 `json:"description"`
	ConfigFields   []provider.ConfigField `json:"config_fields"`
	RequiresSecret bool                   `json:"requires_secret"`
}
