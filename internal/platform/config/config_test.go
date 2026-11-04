package config

import (
	"testing"
	"time"
)

func TestLoadDefaults(t *testing.T) {
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load(): %v", err)
	}
	if cfg.HTTP.Addr != ":8080" {
		t.Errorf("default http.addr = %q, want :8080", cfg.HTTP.Addr)
	}
	if cfg.Session.TTL != 720*time.Hour {
		t.Errorf("default session.ttl = %v, want 720h", cfg.Session.TTL)
	}
	if cfg.Log.Level != "info" {
		t.Errorf("default log.level = %q, want info", cfg.Log.Level)
	}
}

func TestLoadEnvOverrides(t *testing.T) {
	t.Setenv("SUBTRACK_HTTP_ADDR", ":9090")
	t.Setenv("SUBTRACK_DATABASE_URL", "postgres://u:p@h:5432/db")
	t.Setenv("SUBTRACK_LOG_LEVEL", "debug")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load(): %v", err)
	}
	if cfg.HTTP.Addr != ":9090" {
		t.Errorf("http.addr = %q, want :9090", cfg.HTTP.Addr)
	}
	if cfg.Database.URL != "postgres://u:p@h:5432/db" {
		t.Errorf("database.url = %q, want overridden value", cfg.Database.URL)
	}
	if cfg.Log.Level != "debug" {
		t.Errorf("log.level = %q, want debug", cfg.Log.Level)
	}
}

func TestLoadRejectsBadValues(t *testing.T) {
	t.Setenv("SUBTRACK_LOG_LEVEL", "loud")
	if _, err := Load(); err == nil {
		t.Error("expected error for invalid log.level, got nil")
	}
}

func TestTrustedOriginsParsing(t *testing.T) {
	t.Setenv("SUBTRACK_HTTP_TRUSTED_ORIGINS", "https://a.example, https://b.example,")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load(): %v", err)
	}
	got := cfg.HTTP.OriginList()
	if len(got) != 2 || got[0] != "https://a.example" || got[1] != "https://b.example" {
		t.Errorf("OriginList() = %v, want [https://a.example https://b.example]", got)
	}
}
