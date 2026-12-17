package config

import (
	"net/url"
	"testing"
	"time"
)

func TestLoadDefaults(t *testing.T) {
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load(): %v", err)
	}
	if cfg.HTTP.Addr != ":9004" {
		t.Errorf("default http.addr = %q, want :9004", cfg.HTTP.Addr)
	}
	if cfg.Session.TTL != 720*time.Hour {
		t.Errorf("default session.ttl = %v, want 720h", cfg.Session.TTL)
	}
	if cfg.Log.Level != "info" {
		t.Errorf("default log.level = %q, want info", cfg.Log.Level)
	}
}

func TestLoadEnvOverrides(t *testing.T) {
	t.Setenv("CADENCE_HTTP_ADDR", ":9090")
	t.Setenv("CADENCE_LOG_LEVEL", "debug")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load(): %v", err)
	}
	if cfg.HTTP.Addr != ":9090" {
		t.Errorf("http.addr = %q, want :9090", cfg.HTTP.Addr)
	}
	if cfg.Log.Level != "debug" {
		t.Errorf("log.level = %q, want debug", cfg.Log.Level)
	}
}

func TestLoadIgnoresLegacyPrefix(t *testing.T) {
	t.Setenv("SUBTRACK_HTTP_ADDR", ":9999")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load(): %v", err)
	}
	if cfg.HTTP.Addr != ":9004" {
		t.Errorf("http.addr = %q, want built-in default :9004", cfg.HTTP.Addr)
	}
}

func TestLoadRejectsBadValues(t *testing.T) {
	t.Setenv("CADENCE_LOG_LEVEL", "loud")
	if _, err := Load(); err == nil {
		t.Error("expected error for invalid log.level, got nil")
	}
}

func TestLoadDatabaseFromParts(t *testing.T) {
	// The old connection-string variable is no longer supported; the
	// discrete fields must be used even when it is present.
	t.Setenv("CADENCE_DATABASE_URL", "postgres://legacy:legacy@ignored:5432/ignored?sslmode=disable")
	t.Setenv("CADENCE_DATABASE_HOST", "db.example")
	t.Setenv("CADENCE_DATABASE_PORT", "5433")
	t.Setenv("CADENCE_DATABASE_USER", "cadence_user")
	t.Setenv("CADENCE_DATABASE_PASSWORD", "p@ss:word/!")
	t.Setenv("CADENCE_DATABASE_NAME", "cadence_db")
	t.Setenv("CADENCE_DATABASE_SSLMODE", "require")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load(): %v", err)
	}
	u, err := url.Parse(cfg.Database.URL)
	if err != nil {
		t.Fatalf("parse database.url: %v", err)
	}
	if u.Scheme != "postgres" || u.Host != "db.example:5433" || u.Path != "/cadence_db" {
		t.Fatalf("database.url = %q, want postgres://...@db.example:5433/cadence_db", cfg.Database.URL)
	}
	if u.Query().Get("sslmode") != "require" {
		t.Fatalf("sslmode = %q, want require", u.Query().Get("sslmode"))
	}
	password, ok := u.User.Password()
	if !ok || u.User.Username() != "cadence_user" || password != "p@ss:word/!" {
		t.Fatalf("credentials = %q/%q, want cadence_user/p@ss:word/!", u.User.Username(), password)
	}
}

func TestSessionTTLOverride(t *testing.T) {
	t.Setenv("CADENCE_SESSION_TTL", "48h")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load(): %v", err)
	}
	if cfg.Session.TTL != 48*time.Hour {
		t.Errorf("session.ttl = %v, want 48h (must be honored by identity)", cfg.Session.TTL)
	}
}

// TestLoginRateLimitOverride: the documented CADENCE_LOGIN_RATE_LIMIT used
// to be ignored (the limiter was hard-coded in main).
func TestLoginRateLimitOverride(t *testing.T) {
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load(): %v", err)
	}
	attempts, window, err := cfg.Login.Parse()
	if err != nil {
		t.Fatalf("default Parse(): %v", err)
	}
	if attempts != 10 || window != 5*time.Minute {
		t.Errorf("default login rate = %d/%v, want 10/5m", attempts, window)
	}

	t.Setenv("CADENCE_LOGIN_RATE_LIMIT", "3/1m")
	cfg, err = Load()
	if err != nil {
		t.Fatalf("Load() with override: %v", err)
	}
	attempts, window, err = cfg.Login.Parse()
	if err != nil {
		t.Fatalf("Parse(): %v", err)
	}
	if attempts != 3 || window != time.Minute {
		t.Errorf("login rate = %d/%v, want 3/1m", attempts, window)
	}

	t.Setenv("CADENCE_LOGIN_RATE_LIMIT", "lots/soon")
	if _, err := Load(); err == nil {
		t.Error("expected an error for a malformed login rate limit")
	}
}
