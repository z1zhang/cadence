// Package config loads SubTrack configuration from an optional .env
// file plus environment variables with the SUBTRACK_ prefix, falling
// back to built-in defaults. Environment variables override .env.
package config

import (
	"fmt"
	"strings"
	"time"

	"github.com/knadh/koanf/providers/env"
	"github.com/knadh/koanf/providers/structs"
	"github.com/knadh/koanf/v2"
)

// Config is the full application configuration.
type Config struct {
	HTTP     HTTP     `koanf:"http"`
	Database Database `koanf:"database"`
	Log      Log      `koanf:"log"`
	Session  Session  `koanf:"session"`
}

type HTTP struct {
	Addr string `koanf:"addr"`
	// TrustedOrigins is a comma-separated list of origins allowed to
	// make credentialed requests.
	TrustedOrigins string `koanf:"trusted_origins"`
}

// OriginList returns the parsed, whitespace-trimmed trusted origins.
func (h HTTP) OriginList() []string {
	if strings.TrimSpace(h.TrustedOrigins) == "" {
		return nil
	}
	parts := strings.Split(h.TrustedOrigins, ",")
	origins := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			origins = append(origins, trimmed)
		}
	}
	return origins
}

type Database struct {
	URL      string `koanf:"url"`
	MaxConns int32  `koanf:"max_conns"`
}

type Log struct {
	Level  string `koanf:"level"`
	Format string `koanf:"format"`
}

type Session struct {
	Secret     string        `koanf:"secret"`
	TTL        time.Duration `koanf:"ttl"`
	CookieName string        `koanf:"cookie_name"`
	Secure     bool          `koanf:"secure"`
}

// Load reads configuration with precedence (highest first):
// environment variables SUBTRACK_<SECTION>_<KEY>, then .env, then
// built-in defaults.
func Load() (Config, error) {
	loadDotEnv()

	k := koanf.New(".")

	if err := k.Load(structs.Provider(defaults(), "koanf"), nil); err != nil {
		return Config{}, fmt.Errorf("loading defaults: %w", err)
	}

	// Env mapping: SUBTRACK_SECTION_KEY_WITH_UNDERSCORES maps to
	// section.key_with_underscores — only the FIRST underscore becomes
	// the key-path separator, later ones are part of the field name.
	if err := k.Load(env.Provider("SUBTRACK_", ".", func(s string) string {
		key := strings.ToLower(strings.TrimPrefix(s, "SUBTRACK_"))
		if idx := strings.Index(key, "_"); idx >= 0 {
			return key[:idx] + "." + key[idx+1:]
		}
		return key
	}), nil); err != nil {
		return Config{}, fmt.Errorf("loading env: %w", err)
	}

	var cfg Config
	if err := k.Unmarshal("", &cfg); err != nil {
		return Config{}, fmt.Errorf("unmarshalling config: %w", err)
	}

	if err := cfg.validate(); err != nil {
		return Config{}, fmt.Errorf("invalid config: %w", err)
	}
	return cfg, nil
}

func defaults() Config {
	return Config{
		HTTP: HTTP{
			Addr:           ":8080",
			TrustedOrigins: "",
		},
		Database: Database{
			URL:      "postgres://dev:dev@localhost:5432/subtrack?sslmode=disable",
			MaxConns: 10,
		},
		Log: Log{
			Level:  "info",
			Format: "dev",
		},
		Session: Session{
			Secret:     "",
			TTL:        720 * time.Hour,
			CookieName: "subtrack_session",
			Secure:     true,
		},
	}
}

func (c Config) validate() error {
	if c.Database.URL == "" {
		return fmt.Errorf("database.url is required")
	}
	switch c.Log.Level {
	case "debug", "info", "warn", "error":
	default:
		return fmt.Errorf("log.level must be one of debug|info|warn|error, got %q", c.Log.Level)
	}
	switch c.Log.Format {
	case "dev", "prod":
	default:
		return fmt.Errorf("log.format must be dev or prod, got %q", c.Log.Format)
	}
	if c.Session.TTL <= 0 {
		return fmt.Errorf("session.ttl must be positive")
	}
	return nil
}
