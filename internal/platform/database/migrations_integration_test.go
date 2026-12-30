//go:build integration

// Migration integration test: runs against a REAL PostgreSQL instance.
// Configure with:
//
//	CADENCE_DATABASE_HOST=192.168.1.202 CADENCE_DATABASE_PORT=5432 \
//	CADENCE_DATABASE_USER=cadence CADENCE_DATABASE_PASSWORD=<pw> \
//	CADENCE_DATABASE_NAME=cadence CADENCE_DATABASE_SSLMODE=disable
//	go test -tags=integration ./internal/platform/database/
//
// The test creates an ephemeral scratch database, applies all
// migrations, asserts the schema, then rolls everything back and drops
// the scratch database. It never touches the dev database itself.

package database

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/postgres"
	"github.com/golang-migrate/migrate/v4/source/iofs"

	"cadence/internal/platform/config"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
)

// migrationRoot is relative to the package dir — tests run from their
// package directory, so walk up to the repo root.
const migrationRelPath = "../../../db/migrations"

func TestMigrationsUpAndDown(t *testing.T) {
	baseURL, err := config.DatabaseURLFromEnv()
	require.NoError(t, err)
	if baseURL == "" {
		t.Skip("CADENCE_DATABASE_HOST not set; skipping integration test")
	}

	ctx := context.Background()

	// 1. Connect to the maintenance DB with the same credentials.
	maintURL, err := maintenanceURL(baseURL)
	require.NoError(t, err)

	maint, err := pgx.Connect(ctx, maintURL)
	require.NoError(t, err)
	defer maint.Close(ctx)

	// 2. Create a scratch database.
	scratchName := fmt.Sprintf("cadence_test_%d", time.Now().UnixNano())
	_, err = maint.Exec(ctx, "CREATE DATABASE "+scratchName)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = maint.Exec(ctx, "DROP DATABASE IF EXISTS "+scratchName)
	})

	scratchURL, err := withDatabase(baseURL, scratchName)
	require.NoError(t, err)

	// 3. Apply all migrations.
	source, err := iofs.New(os.DirFS(migrationRelPath), ".")
	require.NoError(t, err)

	m, err := migrate.NewWithSourceInstance("iofs", source, scratchURL)
	require.NoError(t, err)
	defer m.Close()

	require.NoError(t, m.Up())

	// 4. Assert the full Phase 1 schema exists.
	conn, err := pgx.Connect(ctx, scratchURL)
	require.NoError(t, err)
	defer conn.Close(ctx)

	wantTables := []string{
		"cadence_user", "cadence_session", "cadence_workspace", "cadence_workspace_member",
		"cadence_dictionary_item", "cadence_subscription", "cadence_subscription_bill",
		"cadence_tag", "schema_migrations",
	}
	assertTablesExist(t, conn, wantTables)
	assertTablesMissing(t, conn, []string{
		"cadence_equipment_tag", "cadence_subscription_tag", "cadence_payment_record",
		"cadence_icon_search_cache",
	})
	assertTimestampsLast(t, conn)

	// 5. Assert the key v1.1 constraints are really in the database —
	// not just in our SQL text.
	assertConstraintExists(t, conn, "cadence_subscription", "subscriptions_billing_unit_check")
	assertConstraintExists(t, conn, "cadence_subscription", "subscriptions_status_check")
	assertConstraintExists(t, conn, "cadence_subscription", "subscriptions_permanent_check")
	assertConstraintExists(t, conn, "cadence_subscription", "subscriptions_period_check")
	assertConstraintExists(t, conn, "cadence_subscription_bill", "payment_records_billing_kind_check")
	assertConstraintExists(t, conn, "cadence_subscription_bill", "payment_records_billing_kind_period_check")
	assertIndexExists(t, conn, "users_email_unique")
	assertIndexExists(t, conn, "users_user_name_unique")
	assertIndexExists(t, conn, "dictionary_workspace_kind_name_unique")
	assertColumnMissing(t, conn, "cadence_subscription", "next_billing_date")
	assertColumnMissing(t, conn, "cadence_subscription", "anchor_date")
	assertColumnMissing(t, conn, "cadence_subscription", "pending_renewals")
	assertColumnNotNull(t, conn, "cadence_subscription", "current_period_start")
	assertColumnMissing(t, conn, "cadence_subscription_bill", "status")
	assertColumnMissing(t, conn, "cadence_subscription_bill", "voided_at")
	assertIndexExists(t, conn, "payments_parent_idx")
	assertIndexExists(t, conn, "payments_workspace_paid_at_idx")
	assertIndexExists(t, conn, "payments_workspace_subscription_idx")
	assertIndexExists(t, conn, "payments_cycle_coverage_idx")

	// 6. Roll back all migrations, then re-apply (tests down.sql too).
	require.NoError(t, m.Down())

	var count int
	err = conn.QueryRow(ctx,
		`SELECT count(*) FROM information_schema.tables
		 WHERE table_schema = 'public' AND table_name != 'schema_migrations'`,
	).Scan(&count)
	require.NoError(t, err)
	require.Zero(t, count, "expected empty schema after full down migration")

	require.NoError(t, m.Up())
	assertTablesExist(t, conn, wantTables)
}

// TestBootstrapSQLCanBeImportedThenMigrated verifies that the base bootstrap
// SQL can be executed directly (e.g. by 1Panel/psql), then the application's
// startup migration applies the remaining versioned migrations.
func TestBootstrapSQLCanBeImportedThenMigrated(t *testing.T) {
	baseURL, err := config.DatabaseURLFromEnv()
	require.NoError(t, err)
	if baseURL == "" {
		t.Skip("CADENCE_DATABASE_HOST not set; skipping integration test")
	}
	ctx := context.Background()

	maintURL, err := maintenanceURL(baseURL)
	require.NoError(t, err)
	maint, err := pgx.Connect(ctx, maintURL)
	require.NoError(t, err)
	defer maint.Close(ctx)

	scratchName := fmt.Sprintf("cadence_init_%d", time.Now().UnixNano())
	_, err = maint.Exec(ctx, "CREATE DATABASE "+scratchName)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, _ = maint.Exec(ctx, "DROP DATABASE IF EXISTS "+scratchName)
	})
	scratchURL, err := withDatabase(baseURL, scratchName)
	require.NoError(t, err)

	initSQL, err := os.ReadFile(migrationRelPath + "/0001_init.up.sql")
	require.NoError(t, err)
	conn, err := pgx.Connect(ctx, scratchURL)
	require.NoError(t, err)
	defer conn.Close(ctx)
	_, err = conn.PgConn().Exec(ctx, string(initSQL)).ReadAll()
	require.NoError(t, err, "apply bootstrap SQL directly")

	source, err := iofs.New(os.DirFS(migrationRelPath), ".")
	require.NoError(t, err)
	m, err := migrate.NewWithSourceInstance("iofs", source, scratchURL)
	require.NoError(t, err)
	defer m.Close()
	err = m.Up()
	if err != nil && !errors.Is(err, migrate.ErrNoChange) {
		t.Fatalf("migrate after bootstrap import: %v", err)
	}
	require.ErrorIs(t, m.Up(), migrate.ErrNoChange, "schema is already current")

	version, dirty, err := m.Version()
	require.NoError(t, err)
	require.Equal(t, uint(9), version)
	require.False(t, dirty)
	assertTablesExist(t, conn, []string{
		"cadence_dictionary_item", "cadence_equipment", "cadence_subscription_bill",
		"cadence_tag", "cadence_user", "schema_migrations",
	})
	assertIndexExists(t, conn, "users_user_name_unique")
	assertTimestampsLast(t, conn)
}

func assertTimestampsLast(t *testing.T, conn *pgx.Conn) {
	t.Helper()
	rows, err := conn.Query(context.Background(), `
		SELECT c.relname, a.attname
		FROM pg_class c
		JOIN pg_namespace n ON n.oid = c.relnamespace
		JOIN pg_attribute a ON a.attrelid = c.oid
		WHERE n.nspname = 'public' AND c.relkind = 'r'
		  AND c.relname <> 'schema_migrations'
		  AND a.attnum > 0 AND NOT a.attisdropped
		ORDER BY c.relname, a.attnum`)
	require.NoError(t, err)
	defer rows.Close()

	columns := map[string][]string{}
	for rows.Next() {
		var table, column string
		require.NoError(t, rows.Scan(&table, &column))
		columns[table] = append(columns[table], column)
	}
	require.NoError(t, rows.Err())

	for table, cols := range columns {
		hasCreated := false
		hasUpdated := false
		for _, column := range cols {
			if column == "created_at" {
				hasCreated = true
			}
			if column == "updated_at" {
				hasUpdated = true
			}
		}
		switch {
		case hasCreated && hasUpdated:
			require.GreaterOrEqual(t, len(cols), 2, "table %q", table)
			require.Equal(t, []string{"created_at", "updated_at"}, cols[len(cols)-2:], "table %q", table)
		case hasCreated:
			require.Equal(t, "created_at", cols[len(cols)-1], "table %q", table)
		case hasUpdated:
			require.Equal(t, "updated_at", cols[len(cols)-1], "table %q", table)
		}
	}
}

func assertTablesExist(t *testing.T, conn *pgx.Conn, tables []string) {
	t.Helper()
	for _, name := range tables {
		var exists bool
		err := conn.QueryRow(context.Background(),
			`SELECT EXISTS (
			     SELECT 1 FROM information_schema.tables
			     WHERE table_schema = 'public' AND table_name = $1)`, name,
		).Scan(&exists)
		require.NoError(t, err)
		require.True(t, exists, "table %q missing after migration", name)
	}
}

func assertTablesMissing(t *testing.T, conn *pgx.Conn, tables []string) {
	t.Helper()
	for _, name := range tables {
		var exists bool
		err := conn.QueryRow(context.Background(),
			`SELECT EXISTS (
			     SELECT 1 FROM information_schema.tables
			     WHERE table_schema = 'public' AND table_name = $1)`, name,
		).Scan(&exists)
		require.NoError(t, err)
		require.False(t, exists, "obsolete table %q should be gone", name)
	}
}

func assertConstraintExists(t *testing.T, conn *pgx.Conn, table, constraint string) {
	t.Helper()
	var exists bool
	err := conn.QueryRow(context.Background(),
		`SELECT EXISTS (
		     SELECT 1 FROM pg_constraint
		     WHERE conrelid = to_regclass($1) AND conname = $2)`,
		"public."+table, constraint,
	).Scan(&exists)
	require.NoError(t, err)
	require.True(t, exists, "constraint %q on %q missing", constraint, table)
}

func assertIndexExists(t *testing.T, conn *pgx.Conn, index string) {
	t.Helper()
	var exists bool
	err := conn.QueryRow(context.Background(),
		`SELECT EXISTS (SELECT 1 FROM pg_indexes WHERE indexname = $1)`, index,
	).Scan(&exists)
	require.NoError(t, err)
	require.True(t, exists, "index %q missing", index)
}

func assertColumnMissing(t *testing.T, conn *pgx.Conn, table, column string) {
	t.Helper()
	var count int
	err := conn.QueryRow(context.Background(),
		`SELECT count(*) FROM information_schema.columns
		 WHERE table_schema = 'public' AND table_name = $1 AND column_name = $2`,
		table, column,
	).Scan(&count)
	require.NoError(t, err)
	require.Zero(t, count, "column %q on %q should be gone", column, table)
}

func assertColumnNotNull(t *testing.T, conn *pgx.Conn, table, column string) {
	t.Helper()
	var nullable string
	err := conn.QueryRow(context.Background(),
		`SELECT is_nullable FROM information_schema.columns
		 WHERE table_schema = 'public' AND table_name = $1 AND column_name = $2`,
		table, column,
	).Scan(&nullable)
	require.NoError(t, err)
	require.Equal(t, "NO", nullable, "column %q on %q should be NOT NULL", column, table)
}

// maintenanceURL rewrites the path of dbURL to the maintenance database
// ("postgres") so we can CREATE/DROP scratch databases.
func maintenanceURL(dbURL string) (string, error) {
	return withDatabase(dbURL, "postgres")
}

func withDatabase(dbURL, name string) (string, error) {
	u, err := url.Parse(dbURL)
	if err != nil {
		return "", err
	}
	u.Path = "/" + name
	return u.String(), nil
}
