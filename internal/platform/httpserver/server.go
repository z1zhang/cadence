// Package httpserver builds the chi HTTP server with shared middleware,
// the /healthz endpoint and the unified JSON response envelope.
package httpserver

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"subtrack/internal/platform/config"
	pkgerrors "subtrack/pkg/errors"
)

// HealthChecker reports downstream dependency health.
// Set by main once the database pool exists.
type HealthChecker func() error

// MountFunc receives the root router and mounts domain routes (e.g.
// /api/v1/...). main passes it here so this package stays domain-free.
type MountFunc func(chi.Router)

// New builds the HTTP server with platform middleware, /healthz and the
// domain routes from mount.
func New(cfg config.HTTP, log *slog.Logger, health HealthChecker, mount MountFunc) *http.Server {
	return &http.Server{
		Addr:              cfg.Addr,
		Handler:           Router(cfg, log, health, mount),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
}

// Router returns the fully-wired root router.
func Router(cfg config.HTTP, log *slog.Logger, health HealthChecker, mount MountFunc) http.Handler {
	r := chi.NewRouter()

	r.Use(middleware.RequestID)
	// No RealIP: chi's RealIP unconditionally trusts X-Forwarded-For,
	// which would let clients spoof their IP and dilute rate-limit keys
	// (security.ClientIP reads RemoteAddr). Behind a trusted reverse
	// proxy, terminate and forward at the proxy instead.
	r.Use(secureHeaders)
	r.Use(requestLogger(log))
	r.Use(middleware.Recoverer)
	r.Use(middleware.Timeout(30 * time.Second))

	r.Get("/healthz", healthz(health))

	if mount != nil {
		mount(r)
	}

	return r
}

func healthz(check HealthChecker) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		if check != nil {
			if err := check(); err != nil {
				WriteJSON(w, http.StatusServiceUnavailable, errorBody{
					Error: pkgerrors.New(http.StatusServiceUnavailable, "unhealthy", "dependency check failed"),
				})
				return
			}
		}
		WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	}
}

// secureHeaders sets baseline browser security headers.
func secureHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		next.ServeHTTP(w, r)
	})
}

// requestLogger logs method, path, status, duration and request id.
func requestLogger(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)

			defer func() {
				log.Info("http_request",
					"method", r.Method,
					"path", r.URL.Path,
					"status", ww.Status(),
					"bytes", ww.BytesWritten(),
					"duration_ms", time.Since(start).Milliseconds(),
					"request_id", middleware.GetReqID(r.Context()),
				)
			}()

			next.ServeHTTP(ww, r)
		})
	}
}

type errorBody struct {
	Error *pkgerrors.Error `json:"error"`
}

// WriteJSON writes a JSON body with the given status.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	// Encoding errors after the status is sent cannot be reported to the
	// client; there is nothing actionable to do with them.
	_ = json.NewEncoder(w).Encode(v)
}

// RespondError maps err to the unified JSON error envelope.
// *pkgerrors.Error keeps its status; anything else becomes a 500 with a
// generic message (details go to logs, never to the response).
func RespondError(w http.ResponseWriter, r *http.Request, log *slog.Logger, err error) {
	if e := pkgerrors.AsError(err); e != nil {
		WriteJSON(w, e.Status, errorBody{Error: e})
		return
	}

	log.Error("internal_error", "err", err, "request_id", middleware.GetReqID(r.Context()))
	WriteJSON(w, http.StatusInternalServerError, errorBody{
		Error: pkgerrors.New(http.StatusInternalServerError, "internal", "internal server error"),
	})
}

// DecodeJSON reads a bounded, strictly-typed JSON body into v. Bodies
// over 64 KiB and unknown fields are rejected.
func DecodeJSON(w http.ResponseWriter, r *http.Request, v any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 64*1024)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		var syntax *json.SyntaxError
		if errors.As(err, &syntax) {
			return pkgerrors.ErrValidation.WithDetails(pkgerrors.Field("body", "invalid JSON"))
		}
		return pkgerrors.ErrValidation.WithDetails(pkgerrors.Field("body", "unreadable request body"))
	}
	return nil
}
