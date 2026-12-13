// Package logger builds the application-wide slog logger.
package logger

import (
	"log/slog"
	"os"
	"strings"
)

// Options controls logger construction.
type Options struct {
	Level  string // debug|info|warn|error
	Format string // dev (console, no color) | prod (JSON)
}

// New returns a slog.Logger for the given options. Both formats write
// to stdout: dev is human-readable text, prod is JSON. Unknown level
// falls back to info; unknown format falls back to prod.
func New(opts Options) *slog.Logger {
	level := parseLevel(opts.Level)

	if strings.EqualFold(opts.Format, "dev") {
		handler := slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{
			Level: level,
			ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
				// Consistent, short attribute names across both formats.
				if a.Key == slog.TimeKey {
					a.Key = "t"
				}
				return a
			},
		})
		return slog.New(handler)
	}

	return slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: level,
	}))
}

func parseLevel(s string) slog.Level {
	switch strings.ToLower(s) {
	case "debug":
		return slog.LevelDebug
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}
