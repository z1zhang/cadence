// Package main is the SubTrack API server entrypoint.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"

	"subtrack/internal/app"
	"subtrack/internal/platform/config"
	"subtrack/internal/platform/database"
	"subtrack/internal/platform/httpserver"
	"subtrack/internal/platform/logger"
	"subtrack/internal/platform/security"
)

// spaHandler serves static files from dist with index.html fallback
// (client-side routing). Paths with traversal segments are rejected
// before any filesystem access.
func spaHandler(dist string) http.Handler {
	fs := http.FileServer(http.Dir(dist))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" && (strings.Contains(r.URL.Path, "..") || !strings.Contains(r.URL.Path, ".")) {
			// SPA route: serve index.html.
			r.URL.Path = "/"
		} else if _, err := os.Stat(dist + r.URL.Path); err != nil {
			r.URL.Path = "/"
		}
		fs.ServeHTTP(w, r)
	})
}

func main() {
	if err := run(); err != nil {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	log := logger.New(logger.Options{Level: cfg.Log.Level, Format: cfg.Log.Format})
	slog.SetDefault(log)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	pool, err := database.New(ctx, database.Config{URL: cfg.Database.URL, MaxConns: cfg.Database.MaxConns})
	if err != nil {
		return err
	}
	defer pool.Close()

	// Login brute-force protection (in-process; single-replica Personal
	// Edition limitation, plan §12.4).
	loginRate := security.NewRateLimiter(10, 5*time.Minute)

	srv := httpserver.New(cfg.HTTP, log, database.Health(pool), func(r chi.Router) {
		app.Mount(r, pool, app.Config{
			CookieName: cfg.Session.CookieName,
			Secure:     cfg.Session.Secure,
			SessionTTL: cfg.Session.TTL,
			LoginRate:  loginRate,
		}, log)

		// Serve the built SPA when present (single-container deploys);
		// API routes are matched first. Dev uses the Vite proxy instead.
		if dist := os.Getenv("SUBTRACK_WEB_DIST"); dist != "" {
			if st, err := os.Stat(dist); err == nil && st.IsDir() {
				r.Handle("/*", spaHandler(dist))
				log.Info("serving frontend", "dist", dist)
			} else {
				log.Warn("SUBTRACK_WEB_DIST set but not a directory; serving API only", "dist", dist)
			}
		}
	})

	errCh := make(chan error, 1)
	go func() {
		log.Info("http server listening", "addr", cfg.HTTP.Addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return err
	}
	log.Info("http server stopped")
	return nil
}
