// Command bootstrap creates the dedicated cadence role and database on
// the development PostgreSQL server. Run once:
//
//	ADMIN_DATABASE_URL=postgres://postgres:<pw>@192.168.1.202:5432/postgres \
//	SUBTRACK_DB_PASSWORD=<random> go run ./scripts/bootstrap
//
// It is idempotent: the role and database are created only when missing,
// and the role password is reset to SUBTRACK_DB_PASSWORD on every run so
// .env stays authoritative.
package main

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/jackc/pgx/v5"

	"cadence/internal/platform/config"
)

func main() {
	adminURL := os.Getenv("ADMIN_DATABASE_URL")
	dbPassword := config.Env("DB_PASSWORD")
	if adminURL == "" || dbPassword == "" {
		fmt.Fprintln(os.Stderr, "ADMIN_DATABASE_URL and CADENCE_DB_PASSWORD are required")
		os.Exit(1)
	}

	ctx := context.Background()
	conn, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		fmt.Fprintf(os.Stderr, "connect: %v\n", err)
		os.Exit(1)
	}
	defer func() {
		// A close failure after a successful setup is not fatal.
		_ = conn.Close(ctx)
	}()

	roleExists, err := queryBool(ctx, conn, `SELECT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'cadence')`)
	if err != nil {
		fail(fmt.Errorf("check role: %w", err))
	}
	if !roleExists {
		if err := run(ctx, conn, "create role", "CREATE ROLE cadence LOGIN PASSWORD "+quoteLiteral(dbPassword)); err != nil {
			fail(err)
		}
	} else {
		// Keep .env authoritative on repeated runs.
		// ALTER ROLE cannot take bind parameters for the password.
		if err := run(ctx, conn, "reset role password", "ALTER ROLE cadence LOGIN PASSWORD "+quoteLiteral(dbPassword)); err != nil {
			fail(err)
		}
	}

	dbExists, err := queryBool(ctx, conn, `SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = 'cadence')`)
	if err != nil {
		fail(fmt.Errorf("check database: %w", err))
	}
	if !dbExists {
		if err := run(ctx, conn, "create database", "CREATE DATABASE cadence OWNER subtrack"); err != nil {
			fail(err)
		}
	}
	if err := run(ctx, conn, "grant privileges", "GRANT ALL PRIVILEGES ON DATABASE cadence TO subtrack"); err != nil {
		fail(err)
	}
	// CREATEDB lets the integration tests create ephemeral scratch
	// databases next to the dev database.
	if err := run(ctx, conn, "allow test databases", "ALTER ROLE cadence CREATEDB"); err != nil {
		fail(err)
	}
}

func run(ctx context.Context, conn *pgx.Conn, name, sql string) error {
	if _, err := conn.Exec(ctx, sql); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	fmt.Printf("ok: %s\n", name)
	return nil
}

func queryBool(ctx context.Context, conn *pgx.Conn, sql string) (bool, error) {
	var v bool
	if err := conn.QueryRow(ctx, sql).Scan(&v); err != nil {
		return false, err
	}
	return v, nil
}

// quoteLiteral renders s as a safely escaped SQL string literal.
func quoteLiteral(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

func fail(err error) {
	fmt.Fprintf(os.Stderr, "%v\n", err)
	os.Exit(1)
}
