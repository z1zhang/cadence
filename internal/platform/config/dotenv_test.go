package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDotEnvLoadingAndPrecedence(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".env")
	if err := os.WriteFile(path, []byte(
		"# comment\n"+
			"SUBTRACK_HTTP_ADDR=:9999\n"+
			"SUBTRACK_LOG_LEVEL=debug\n"+
			"SUBTRACK_DATABASE_URL=postgres://from-dotenv:pw@host:5432/db\n"+
			"QUOTED='value with spaces'\n"+
			"INLINE=value # trailing comment\n"+
			"NO_EQUALS_LINE\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Any subtest may export variables via applyDotEnvFile; unset them
	// once the whole test (all subtests) is done so later tests in this
	// package stay isolated.
	t.Cleanup(func() {
		for _, k := range []string{
			"SUBTRACK_HTTP_ADDR", "SUBTRACK_LOG_LEVEL",
			"SUBTRACK_DATABASE_URL", "QUOTED", "INLINE",
		} {
			_ = os.Unsetenv(k)
		}
	})

	t.Run("variables are exported", func(t *testing.T) {
		t.Setenv("SUBTRACK_LOG_FORMAT", "prod") // pre-set, must survive

		applyDotEnvFile(path)

		if got := os.Getenv("SUBTRACK_HTTP_ADDR"); got != ":9999" {
			t.Errorf("SUBTRACK_HTTP_ADDR = %q, want :9999", got)
		}
		if got := os.Getenv("QUOTED"); got != "value with spaces" {
			t.Errorf("QUOTED = %q", got)
		}
		if got := os.Getenv("INLINE"); got != "value" {
			t.Errorf("INLINE = %q, want value", got)
		}
	})

	t.Run("real env beats .env", func(t *testing.T) {
		t.Setenv("SUBTRACK_DATABASE_URL", "postgres://from-env@h/db")

		applyDotEnvFile(path)

		if got := os.Getenv("SUBTRACK_DATABASE_URL"); got != "postgres://from-env@h/db" {
			t.Errorf("SUBTRACK_DATABASE_URL = %q, want the env value", got)
		}
	})

	t.Run("missing file is fine", func(t *testing.T) {
		if applyDotEnvFile(filepath.Join(dir, "nope.env")) {
			t.Error("missing file reported as applied")
		}
	})
}

func TestLoadUsesDotEnvFile(t *testing.T) {
	// Load() applies ./.env; tests run in the package dir, so point at
	// the repo root file via the parent lookup.
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte(
		"SUBTRACK_HTTP_ADDR=:7777\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	old, _ := os.Getwd()
	requireNoErr(t, os.Chdir(dir))
	t.Cleanup(func() { _ = os.Chdir(old) })

	cfg, err := Load()
	requireNoErr(t, err)
	if cfg.HTTP.Addr != ":7777" {
		t.Errorf("HTTP.Addr = %q, want :7777 from .env", cfg.HTTP.Addr)
	}
}

func requireNoErr(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
