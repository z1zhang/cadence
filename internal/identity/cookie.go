package identity

import (
	"net/http"
	"strings"
)

// requestIsHTTPS reports whether the browser reached this request over
// HTTPS. A reverse proxy is expected to terminate TLS and forward
// X-Forwarded-Proto.
func requestIsHTTPS(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	proto := r.Header.Get("X-Forwarded-Proto")
	if proto == "" {
		return false
	}
	first, _, _ := strings.Cut(proto, ",")
	return strings.EqualFold(strings.TrimSpace(first), "https")
}
