// Package main is the SubTrack API server entrypoint.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"

	"subtrack/internal/identity"
	"subtrack/internal/platform/config"
	"subtrack/internal/platform/database"
	"subtrack/internal/platform/httpserver"
	"subtrack/internal/platform/logger"
	"subtrack/internal/platform/security"
)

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

	srv := httpserver.New(cfg.HTTP, log, database.Health(pool), func(r chi.Router) {
		r.Route("/api/v1", identityHandler.Routes)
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
