// Command worker runs the SubTrack background reminder worker: it
// advances due billing cycles, expires ended subscriptions and creates
// in-app renewal reminders (plan §4.8, Task 14). Run it alongside the
// API server; both share the database and are independently killable.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"log/slog"

	"subtrack/internal/platform/config"
	"subtrack/internal/platform/database"
	"subtrack/internal/platform/logger"
	"subtrack/internal/reminder"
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

	return reminder.Run(ctx, pool, log, reminder.Options{ExchangeSource: cfg.Exchange.Source})
}
