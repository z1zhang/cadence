// Package config loads Cadence configuration from an optional .env
// file plus environment variables with the CADENCE_ prefix, falling
// back to built-in defaults. Environment variables override .env. The
// pre-rename SUBTRACK_ prefix still works, so old .env files keep
// loading.
package config

import (
	"encoding/base64"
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
	Secret   Secret   `koanf:"secret"`
	Exchange Exchange `koanf:"exchange"`
	Icon     Icon     `koanf:"icon"`
	Login    Login    `koanf:"login"`
	Worker   Worker   `koanf:"worker"`
}

// Worker controls whether the API process also runs the periodic jobs.
type Worker struct {
	// Embedded runs the scheduler inside cmd/api (default). Set false when
	// cmd/worker is deployed as a separate process; the PostgreSQL
	// advisory lock keeps exactly one of them active either way.
	Embedded bool `koanf:"embedded"`
}

type HTTP struct {
	Addr string `koanf:"addr"`
}

type Database struct {
	URL      string `koanf:"url"`
	Host     string `koanf:"host"`
	Port     int    `koanf:"port"`
	User     string `koanf:"user"`
	Password string `koanf:"password"`
	Name     string `koanf:"name"`
	SSLMode  string `koanf:"sslmode"`
	MaxConns int32  `koanf:"max_conns"`
}

type Log struct {
	Level  string `koanf:"level"`
	Format string `koanf:"format"`
}

// Secret holds the master key used to encrypt data-source credentials.
type Secret struct {
	// Key is a base64-encoded 32-byte AES-256 key. Empty disables
	// saving provider secrets (sources without secrets still work).
	Key string `koanf:"key"`
}

// Exchange controls the daily rate-sync schedule.
type Exchange struct {
	// SyncAt is "HH:MM" in UTC. Defaults to midnight.
	SyncAt string `koanf:"sync_at"`
}

// Icon controls icon search behaviour.
type Icon struct {
	CacheTTL    time.Duration `koanf:"cache_ttl"`
	SearchLimit int           `koanf:"search_limit"`
}

type Session struct {
	TTL        time.Duration `koanf:"ttl"`
	CookieName string        `koanf:"cookie_name"`
	Secure     bool          `koanf:"secure"`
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

// Env reads one prefixed variable, accepting the pre-rename SUBTRACK_
// prefix as a fallback so existing .env files keep working. The .env file
// is applied first (once), so standalone commands like cmd/migrate see it.
func Env(name string) string {
	dotEnvOnce.Do(loadDotEnv)
	if v := os.Getenv("CADENCE_" + name); v != "" {
		return v
	}
	return os.Getenv("SUBTRACK_" + name)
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
	// Legacy SUBTRACK_* is loaded first, CADENCE_* second, so the new
	// prefix wins when both are set.
	for _, prefix := range []string{"SUBTRACK_", "CADENCE_"} {
		if err := k.Load(env.Provider(prefix, ".", func(s string) string {
			key := strings.ToLower(strings.TrimPrefix(s, prefix))
			if before, after, ok := strings.Cut(key, "_"); ok {
				return before + "." + after
			}
			return key
		}), nil); err != nil {
			return Config{}, fmt.Errorf("loading env: %w", err)
		}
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
			Addr: ":8080",
		},
		Database: Database{
			URL:      "postgres://dev:dev@localhost:5432/cadence?sslmode=disable",
			Port:     5432,
			User:     "cadence",
			Name:     "cadence",
			SSLMode:  "disable",
			MaxConns: 10,
		},
		Log: Log{
			Level:  "info",
			Format: "dev",
		},
		Session: Session{
			TTL:        720 * time.Hour,
			CookieName: "cadence_session",
			Secure:     true,
		},
		Exchange: Exchange{SyncAt: "00:00"},
		Icon: Icon{
			CacheTTL:    24 * time.Hour,
			SearchLimit: 12,
		},
		Login:  Login{RateLimit: "10/5m"},
		Worker: Worker{Embedded: true},
	}
}

// resolveURL builds the connection URL from the discrete CADENCE_DATABASE_*
// fields used by 1Panel-style deployments. When HOST is set it takes
// precedence over DATABASE_URL, and the password is escaped safely.
func (d *Database) resolveURL() {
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
	if c.Secret.Key != "" {
		key, err := base64.StdEncoding.DecodeString(c.Secret.Key)
		if err != nil {
			return fmt.Errorf("secret.key must be base64: %w", err)
		}
		if len(key) != 32 {
			return fmt.Errorf("secret.key must decode to 32 bytes, got %d", len(key))
		}
	}
	if _, err := time.Parse("15:04", c.Exchange.SyncAt); err != nil {
		return fmt.Errorf("exchange.sync_at must be HH:MM, got %q", c.Exchange.SyncAt)
	}
	if c.Icon.CacheTTL < 0 {
		return fmt.Errorf("icon.cache_ttl must not be negative")
	}
	if c.Icon.SearchLimit < 1 || c.Icon.SearchLimit > 30 {
		return fmt.Errorf("icon.search_limit must be 1-30, got %d", c.Icon.SearchLimit)
	}
	if _, _, err := c.Login.Parse(); err != nil {
		return err
	}
	return nil
}
