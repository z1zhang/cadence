package identity

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"subtrack/internal/platform/httpserver"
	"subtrack/internal/platform/security"
	pkgerrors "subtrack/pkg/errors"
)

// HandlerConfig carries cookie settings for login/logout responses.
type HandlerConfig struct {
	CookieName string
	Secure     bool
	// LoginRate is the in-memory login limiter (shared instance).
	LoginRate *security.RateLimiter
}

// Handler exposes the /api/v1/auth endpoints.
type Handler struct {
	svc  *Service
	cfg  HandlerConfig
	log  *slog.Logger
	auth *Middleware
}

// NewHandler builds the handler.
func NewHandler(svc *Service, cfg HandlerConfig, log *slog.Logger) *Handler {
	return &Handler{svc: svc, cfg: cfg, log: log}
}

// SetMiddleware wires the auth middleware (constructed by main).
func (h *Handler) SetMiddleware(m *Middleware) {
	h.auth = m
}

type userResponse struct {
	User UserDTO `json:"user"`
}

type registerResponse struct {
	User        UserDTO `json:"user"`
	WorkspaceID string  `json:"workspace_id"`
}

type statusResponse struct {
	Status string `json:"status"`
}

// Routes mounts the auth endpoints on r (already prefixed /api/v1).
func (h *Handler) Routes(r chi.Router) {
	r.Post("/auth/register", h.register)
	r.Post("/auth/login", h.login)

	// Endpoints below need a session (and CSRF header on writes).
	r.Group(func(r chi.Router) {
		if h.auth != nil {
			r.Use(h.auth.RequireLogin)
		}
		r.Post("/auth/logout", h.logout)
		r.Get("/auth/session", h.session)
		r.Post("/auth/change-password", h.changePassword)
	})
}

// UserDTO is the wire representation.
type UserDTO struct {
	ID          string `json:"id"`
	Email       string `json:"email"`
	DisplayName string `json:"display_name"`
	CreatedAt   string `json:"created_at"`
}

func toUserDTO(u User) UserDTO {
	return UserDTO{
		ID:          u.ID.String(),
		Email:       u.Email,
		DisplayName: u.DisplayName,
		CreatedAt:   u.CreatedAt.Format(time.RFC3339),
	}
}

func (h *Handler) register(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email       string `json:"email"`
		Password    string `json:"password"`
		DisplayName string `json:"display_name"`
	}
	if err := httpserver.DecodeJSON(w, r, &req); err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}

	result, err := h.svc.Register(r.Context(), req.Email, req.Password, req.DisplayName)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}

	// Registration logs the user in immediately.
	token, err := h.issueSession(r, result.User.ID.String())
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	h.setSessionCookie(w, token)

	httpserver.WriteJSON(w, http.StatusCreated, registerResponse{
		User:        toUserDTO(result.User),
		WorkspaceID: result.WorkspaceID.String(),
	})
}

func (h *Handler) login(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := httpserver.DecodeJSON(w, r, &req); err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}

	// Rate limit by email + IP so neither a single attacker IP nor a
	// distributed attack on one account gets a free run.
	if h.cfg.LoginRate != nil {
		key := "login:" + req.Email + ":" + security.ClientIP(r)
		if !h.cfg.LoginRate.Allow(key) {
			httpserver.RespondError(w, r, h.log, pkgerrors.New(
				http.StatusTooManyRequests, "rate_limited", "too many attempts, try again later"))
			return
		}
	}

	result, err := h.svc.Login(r.Context(), req.Email, req.Password)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}

	h.setSessionCookie(w, result.Token)
	httpserver.WriteJSON(w, http.StatusOK, userResponse{User: toUserDTO(result.User)})
}

func (h *Handler) logout(w http.ResponseWriter, r *http.Request) {
	// Logout also requires a session and CSRF header (state change).
	login, ok := LoginFromContext(r.Context())
	if !ok {
		httpserver.RespondError(w, r, h.log, pkgerrors.ErrUnauthorized)
		return
	}
	if err := h.svc.Logout(r.Context(), login.SessionID, login.User.ID); err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}
	h.clearSessionCookie(w)
	httpserver.WriteJSON(w, http.StatusOK, statusResponse{Status: "logged_out"})
}

func (h *Handler) session(w http.ResponseWriter, r *http.Request) {
	login, ok := LoginFromContext(r.Context())
	if !ok {
		httpserver.RespondError(w, r, h.log, pkgerrors.ErrUnauthorized)
		return
	}
	httpserver.WriteJSON(w, http.StatusOK, userResponse{User: toUserDTO(login.User)})
}

func (h *Handler) changePassword(w http.ResponseWriter, r *http.Request) {
	login, ok := LoginFromContext(r.Context())
	if !ok {
		httpserver.RespondError(w, r, h.log, pkgerrors.ErrUnauthorized)
		return
	}

	var req struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if err := httpserver.DecodeJSON(w, r, &req); err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}

	result, err := h.svc.ChangePassword(r.Context(), login.User.ID, req.CurrentPassword, req.NewPassword)
	if err != nil {
		httpserver.RespondError(w, r, h.log, err)
		return
	}

	h.setSessionCookie(w, result.Token)
	httpserver.WriteJSON(w, http.StatusOK, statusResponse{Status: "password_changed"})
}

// issueSession creates a fresh session for the user.
func (h *Handler) issueSession(r *http.Request, userID string) (string, error) {
	return h.svc.NewSession(r.Context(), userID)
}

func (h *Handler) setSessionCookie(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     h.cfg.CookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   int(SessionTTL.Seconds()),
		HttpOnly: true,
		Secure:   h.cfg.Secure,
		SameSite: http.SameSiteLaxMode,
	})
}

func (h *Handler) clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     h.cfg.CookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   h.cfg.Secure,
		SameSite: http.SameSiteLaxMode,
	})
}
