// Command migrate runs versioned SQL migrations from db/migrations.
//
// Usage:
//
//	migrate -url postgres://... up        # apply all pending
//	migrate -url postgres://... down N    # roll back N versions
//	migrate -url postgres://... version   # show current version
//
// The database URL defaults to CADENCE_DATABASE_URL (SUBTRACK_ still works),
// or is assembled from CADENCE_DATABASE_HOST/PORT/USER/PASSWORD/NAME/SSLMODE.
package main

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/postgres"
	"github.com/golang-migrate/migrate/v4/source/iofs"

	"cadence/internal/platform/config"
)

func main() {
	explicitURL := ""
	command := "up"

	args := os.Args[1:]
	for i := 0; i < len(args); i++ {
		if args[i] == "-url" {
			if i+1 >= len(args) {
				fatal(errors.New("-url requires a value"))
			}
			explicitURL = args[i+1]
			i++
			continue
		}
		// Numeric args are force-version values, not commands.
		if !strings.HasPrefix(args[i], "-") {
			if _, err := strconv.Atoi(args[i]); err != nil {
				command = args[i]
			}
		}
	}

	url := explicitURL
	if url == "" {
		cfg, err := config.Load()
		if err != nil {
			fatal(fmt.Errorf("load config: %w", err))
		}
		url = cfg.Database.URL
	}

	source, err := iofs.New(os.DirFS("db/migrations"), ".")
	if err != nil {
		fatal(fmt.Errorf("open migrations: %w", err))
	}

	m, err := migrate.NewWithSourceInstance("iofs", source, url)
	if err != nil {
		fatal(fmt.Errorf("connect migrate: %w", err))
	}
	defer func() {
		// Close returns (sourceErr, databaseErr); neither is fatal here.
		_, _ = m.Close()
	}()

	switch command {
	case "up":
		if err := m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
			fatal(fmt.Errorf("migrate up: %w", err))
		}
		v, dirty, _ := m.Version()
		fmt.Printf("up done: version=%d dirty=%v\n", v, dirty)
	case "down":
		if err := m.Steps(-1); err != nil && !errors.Is(err, migrate.ErrNoChange) {
			fatal(fmt.Errorf("migrate down: %w", err))
		}
		v, _, _ := m.Version()
		fmt.Printf("down done: version=%d\n", v)
	case "version":
		v, dirty, err := m.Version()
		if err != nil {
			fatal(fmt.Errorf("migrate version: %w", err))
		}
		fmt.Printf("version=%d dirty=%v\n", v, dirty)
	case "force":
		// Accept the version as a bare number or after -v.
		version, found := 0, false
		for _, arg := range args {
			if arg == "-v" {
				continue
			}
			if v, err := strconv.Atoi(strings.TrimPrefix(arg, "-v")); err == nil {
				version = v
				found = true
			}
		}
		if !found {
			fatal(errors.New("force requires a version number, e.g. `migrate force 2`"))
		}
		if err := m.Force(version); err != nil {
			fatal(fmt.Errorf("migrate force %d: %w", version, err))
		}
		fmt.Printf("forced version=%d\n", version)
	default:
		fatal(fmt.Errorf("unknown command %q (want up|down|version|force)", command))
	}
}

func fatal(err error) {
	fmt.Fprintf(os.Stderr, "migrate: %v\n", err)
	os.Exit(1)
}
