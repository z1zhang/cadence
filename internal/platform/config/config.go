// Package config loads Cadence configuration from an optional .env
// file plus environment variables with the CADENCE_ prefix, falling
// back to built-in defaults. Environment variables override .env.
package config

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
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
	Icon     Icon     `koanf:"icon"`
	Login    Login    `koanf:"login"`
}

type HTTP struct {
	Addr string `koanf:"addr"`
}

type Database struct {
	Host     string `koanf:"host"`
	Port     int    `koanf:"port"`
	User     string `koanf:"user"`
	Password string `koanf:"password"`
	Name     string `koanf:"name"`
	SSLMode  string `koanf:"sslmode"`

	// URL is derived from the discrete fields above. It is intentionally
	// excluded from env binding; CADENCE_DATABASE_URL is not supported.
	URL string `koanf:"-"`
}

type Log struct {
	Level  string `koanf:"level"`
	Format string `koanf:"format"`
}

// Icon controls icon search behaviour.
type Icon struct {
	SearchLimit int `koanf:"search_limit"`
}

type Session struct {
	TTL        time.Duration `koanf:"ttl"`
	CookieName string        `koanf:"cookie_name"`
}

// Login controls the login brute-force limiter.
type Login struct {
	// RateLimit is "<attempts>/<window>", e.g. "10/5m".
	RateLimit string `koanf:"rate_limit"`
}

// Parse splits RateLimit into an attempt budget and a window.
func (l Login) Parse() (int, time.Duration, error) {
	attempts, window, ok := strings.Cut(l.RateLimit, "/")
	if !ok {
		return 0, 0, fmt.Errorf("login.rate_limit must look like 10/5m, got %q", l.RateLimit)
	}
	n, err := strconv.Atoi(strings.TrimSpace(attempts))
	if err != nil || n < 1 {
		return 0, 0, fmt.Errorf("login.rate_limit attempts must be a positive integer, got %q", attempts)
	}
	d, err := time.ParseDuration(strings.TrimSpace(window))
	if err != nil || d <= 0 {
		return 0, 0, fmt.Errorf("login.rate_limit window must be a duration like 5m, got %q", window)
	}
	return n, d, nil
}

var dotEnvOnce sync.Once

// Env reads one CADENCE_-prefixed variable. The .env file is applied
// first (once), so standalone commands like cmd/migrate see it.
func Env(name string) string {
	dotEnvOnce.Do(loadDotEnv)
	return os.Getenv("CADENCE_" + name)
}

// DatabaseURLFromEnv returns the connection URL assembled from the discrete
// CADENCE_DATABASE_* settings. An empty string means CADENCE_DATABASE_HOST
// was not set; integration tests use that to skip cleanly.
func DatabaseURLFromEnv() (string, error) {
	dotEnvOnce.Do(loadDotEnv)
	if strings.TrimSpace(os.Getenv("CADENCE_DATABASE_HOST")) == "" {
		return "", nil
	}
	cfg, err := Load()
	if err != nil {
		return "", err
	}
	return cfg.Database.URL, nil
}

// Load reads configuration with precedence (highest first):
// environment variables CADENCE_<SECTION>_<KEY>, then .env, then
// built-in defaults.
func Load() (Config, error) {
	loadDotEnv()

	k := koanf.New(".")

	if err := k.Load(structs.Provider(defaults(), "koanf"), nil); err != nil {
		return Config{}, fmt.Errorf("loading defaults: %w", err)
	}

	// Env mapping: CADENCE_SECTION_KEY_WITH_UNDERSCORES maps to
	// section.key_with_underscores — only the FIRST underscore becomes
	// the key-path separator, later ones are part of the field name.
	if err := k.Load(env.Provider("CADENCE_", ".", func(s string) string {
		key := strings.ToLower(strings.TrimPrefix(s, "CADENCE_"))
		if before, after, ok := strings.Cut(key, "_"); ok {
			return before + "." + after
		}
		return key
	}), nil); err != nil {
		return Config{}, fmt.Errorf("loading env: %w", err)
	}

	var cfg Config
	if err := k.Unmarshal("", &cfg); err != nil {
		return Config{}, fmt.Errorf("unmarshalling config: %w", err)
	}
	cfg.Database.resolveURL()

	if err := cfg.validate(); err != nil {
		return Config{}, fmt.Errorf("invalid config: %w", err)
	}
	return cfg, nil
}

func defaults() Config {
	return Config{
		HTTP: HTTP{
			Addr: ":9004",
		},
		Database: Database{
			Host:    "localhost",
			Port:    5432,
			User:    "cadence",
			Name:    "cadence",
			SSLMode: "disable",
		},
		Log: Log{
			Level:  "info",
			Format: "dev",
		},
		Session: Session{
			TTL:        720 * time.Hour,
			CookieName: "cadence_session",
		},
		Icon: Icon{
			SearchLimit: 12,
		},
		Login: Login{RateLimit: "10/5m"},
	}
}

// resolveURL builds the connection URL from the discrete CADENCE_DATABASE_*
// fields. The password is escaped safely.
func (d *Database) resolveURL() {
	d.URL = ""
	host := strings.TrimSpace(d.Host)
	if host == "" {
		return
	}
	port := d.Port
	if port <= 0 {
		port = 5432
	}
	user := strings.TrimSpace(d.User)
	if user == "" {
		user = "cadence"
	}
	name := strings.TrimSpace(d.Name)
	if name == "" {
		name = "cadence"
	}
	sslMode := strings.TrimSpace(d.SSLMode)
	if sslMode == "" {
		sslMode = "disable"
	}
	query := url.Values{}
	query.Set("sslmode", sslMode)
	d.URL = (&url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(user, d.Password),
		Host:     net.JoinHostPort(host, strconv.Itoa(port)),
		Path:     "/" + name,
		RawQuery: query.Encode(),
	}).String()
}

func (c Config) validate() error {
	if strings.TrimSpace(c.Database.Host) == "" {
		return fmt.Errorf("database.host is required")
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
	if c.Icon.SearchLimit < 1 || c.Icon.SearchLimit > 30 {
		return fmt.Errorf("icon.search_limit must be 1-30, got %d", c.Icon.SearchLimit)
	}
	if _, _, err := c.Login.Parse(); err != nil {
		return err
	}
	return nil
}
