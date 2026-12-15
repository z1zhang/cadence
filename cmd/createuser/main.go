// Command createuser creates a Cadence account and its personal workspace.
//
// Usage:
//
//	createuser -username alice -password 'password1' [-email alice@example.com]
//
// The password can also be supplied through CADENCE_CREATEUSER_PASSWORD so it
// does not appear in shell history. Public registration is disabled.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"

	"cadence/internal/identity"
	"cadence/internal/platform/config"
	"cadence/internal/platform/database"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "createuser:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	fs := flag.NewFlagSet("createuser", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	userName := fs.String("username", "", "login username")
	email := fs.String("email", "", "optional email address")
	password := fs.String("password", "", "password (or CADENCE_CREATEUSER_PASSWORD)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("unexpected positional arguments")
	}

	pass := *password
	if pass == "" {
		pass = os.Getenv("CADENCE_CREATEUSER_PASSWORD")
	}
	if pass == "" {
		return errors.New("password is required: pass -password or set CADENCE_CREATEUSER_PASSWORD")
	}

	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	ctx := context.Background()
	pool, err := database.New(ctx, database.Config{
		URL:      cfg.Database.URL,
		MaxConns: cfg.Database.MaxConns,
	})
	if err != nil {
		return fmt.Errorf("connect database: %w", err)
	}
	defer pool.Close()

	db, err := database.NewGORM(pool)
	if err != nil {
		return fmt.Errorf("open gorm: %w", err)
	}

	svc := identity.NewService(identity.NewRepository(db), identity.SessionTTL)
	result, err := svc.CreateUser(ctx, *userName, *email, pass)
	if err != nil {
		return err
	}
	fmt.Printf("created user %q (workspace %s)\n", result.User.UserName, result.WorkspaceID)
	return nil
}
