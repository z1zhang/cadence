package config

import (
	"bufio"
	"os"
	"strings"
)

// loadDotEnv reads a .env file and exports its variables via
// os.Setenv — but ONLY when the variable is not already set, so real
// environment variables always win (12-factor precedence).
//
// The file is searched in the working directory and up to two parent
// directories, so `go run ./cmd/api` works from the repo root while
// GoLand run configs (whose working dir may be cmd/api) also find it.
func loadDotEnv() {
	//nolint:modernize // ContainsFunc would hide the early exit and the env mutation.
	for _, candidate := range []string{".env", "../.env", "../../.env"} {
		if applyDotEnvFile(candidate) {
			return
		}
	}
}

// applyDotEnvFile applies the file if it exists; reports whether it did.
func applyDotEnvFile(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer func() {
		// A close failure after reading is not actionable.
		_ = f.Close()
	}()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")

		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)

		// Strip one pair of surrounding quotes.
		if len(value) >= 2 &&
			((value[0] == '"' && value[len(value)-1] == '"') ||
				(value[0] == '\'' && value[len(value)-1] == '\'')) {
			value = value[1 : len(value)-1]
		}
		// Inline comments after a space (unquoted values only).
		if !strings.ContainsAny(value, `"'`) {
			if idx := strings.Index(value, " #"); idx >= 0 {
				value = strings.TrimSpace(value[:idx])
			}
		}

		if key == "" {
			continue
		}
		if _, exists := os.LookupEnv(key); !exists {
			_ = os.Setenv(key, value)
		}
	}
	return true
}
