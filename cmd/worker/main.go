// Command worker runs Cadence's background loops standalone: billing
// reminders and the daily exchange-rate sync. cmd/api embeds the same
// scheduler by default; the PostgreSQL advisory lock makes sure only one
// process actually ticks, so this binary is optional (useful when the API
// should stay stateless or when running several API replicas).
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"log/slog"

	"cadence/internal/app"
	"cadence/internal/currency"
	"cadence/internal/datasource"
	"cadence/internal/exchange"
	"cadence/internal/platform/config"
	"cadence/internal/platform/database"
	"cadence/internal/platform/logger"
	"cadence/internal/platform/secret"
	"cadence/internal/provider/builtin"
	"cadence/internal/scheduler"
	"cadence/internal/workspace"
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

	db, err := database.NewGORM(pool)
	if err != nil {
		return err
	}

	secrets, err := secret.New(cfg.Secret.Key)
	if err != nil {
		return err
	}
	dataSourceSvc := datasource.NewService(
		datasource.NewRepository(db), builtin.Registry(), secrets,
		datasource.Options{IconCacheTTL: cfg.Icon.CacheTTL, IconSearchLimit: cfg.Icon.SearchLimit})
	exchangeSvc := exchange.NewService(
		dataSourceSvc, currency.NewService(db), workspace.NewRepository(db), log, cfg.Exchange.SyncAt)

	// Same job definitions as the API's embedded scheduler.
	jobs := scheduler.New(log, scheduler.NewStore(db))
	app.RegisterJobs(jobs, db, exchangeSvc)
	jobs.Start(ctx, pool, true)
	defer jobs.Stop(context.Background())
	log.Info("worker started", "state", jobs.State())

	<-ctx.Done()
	return nil
}
