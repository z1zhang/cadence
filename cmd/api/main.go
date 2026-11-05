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

	"subtrack/internal/analytics"
	"subtrack/internal/category"
	"subtrack/internal/currency"
	"subtrack/internal/identity"
	"subtrack/internal/importexport"
	"subtrack/internal/payment"
	"subtrack/internal/paymentmethod"
	"subtrack/internal/platform/config"
	"subtrack/internal/platform/database"
	"subtrack/internal/platform/httpserver"
	"subtrack/internal/platform/logger"
	"subtrack/internal/platform/security"
	"subtrack/internal/subscription"
	"subtrack/internal/workspace"
)

// spaHandler serves static files from dist with index.html fallback
// (client-side routing).
func spaHandler(dist string) http.Handler {
	fs := http.FileServer(http.Dir(dist))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := dist + r.URL.Path
		if r.URL.Path != "/" && !strings.Contains(r.URL.Path, ".") {
			// SPA route: serve index.html.
			r.URL.Path = "/"
		} else if _, err := os.Stat(path); err != nil {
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

	// Identity domain.
	repo := identity.NewRepository(pool)
	identitySvc := identity.NewService(repo)
	auth := identity.NewMiddleware(identitySvc, cfg.Session.CookieName, log)
	loginRate := security.NewRateLimiter(10, 5*time.Minute)
	identityHandler := identity.NewHandler(identitySvc, identity.HandlerConfig{
		CookieName: cfg.Session.CookieName,
		Secure:     cfg.Session.Secure,
		LoginRate:  loginRate,
	}, log)
	identityHandler.SetMiddleware(auth)

	// Workspace scope + business domains.
	wsMiddleware := workspace.NewMiddleware(workspace.NewRepository(pool), log)
	wsHandler := workspace.NewHandler(workspace.NewService(workspace.NewRepository(pool)), log)
	categoryHandler := category.NewHandler(category.NewService(pool), log)
	currencyHandler := currency.NewHandler(currency.NewService(pool), log)
	paymentMethodHandler := paymentmethod.NewHandler(paymentmethod.NewService(pool), log)
	subscriptionHandler := subscription.NewHandler(subscription.NewService(subscription.NewRepository(pool)), log)
	paymentHandler := payment.NewHandler(payment.NewService(pool), log)
	analyticsHandler := analytics.NewHandler(analytics.NewService(pool), log)
	importExportHandler := importexport.NewHandler(pool, log)

	srv := httpserver.New(cfg.HTTP, log, database.Health(pool), func(r chi.Router) {
		r.Route("/api/v1", func(r chi.Router) {
			identityHandler.Routes(r)

			// Authenticated + workspace-scoped business routes.
			r.Group(func(r chi.Router) {
				r.Use(auth.RequireLogin)
				r.Use(wsMiddleware.RequireWorkspace)
				wsHandler.Routes(r)
				categoryHandler.Routes(r)
				currencyHandler.Routes(r)
				paymentMethodHandler.Routes(r)
				subscriptionHandler.Routes(r)
				paymentHandler.Routes(r)
				analyticsHandler.Routes(r)
				importExportHandler.Routes(r)
			})
		})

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
