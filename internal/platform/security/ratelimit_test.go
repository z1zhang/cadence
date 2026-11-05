package security

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestRateLimiterFixedWindow(t *testing.T) {
	rl := NewRateLimiter(3, 50*time.Millisecond)

	for i := 1; i <= 3; i++ {
		if !rl.Allow("k") {
			t.Fatalf("event %d rejected, want allowed", i)
		}
	}
	if rl.Allow("k") {
		t.Fatal("4th event within window allowed, want rejected")
	}

	// A different key is unaffected.
	if !rl.Allow("other") {
		t.Fatal("different key rejected in fresh window")
	}

	// After the window elapses, the key is allowed again.
	time.Sleep(60 * time.Millisecond)
	if !rl.Allow("k") {
		t.Fatal("key rejected after window elapsed")
	}
}

func TestClientIP(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/", http.NoBody)
	r.RemoteAddr = "192.0.2.10:12345"
	if got := ClientIP(r); got != "192.0.2.10" {
		t.Errorf("ClientIP = %q, want 192.0.2.10", got)
	}
}

// TestClientIPIgnoresForwardedHeader: a spoofed X-Forwarded-For must
// not change the rate-limit key — otherwise an attacker rotates fake
// IPs and bypasses the limiter entirely.
func TestClientIPIgnoresForwardedHeader(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/", http.NoBody)
	r.RemoteAddr = "192.0.2.10:12345"
	r.Header.Set("X-Forwarded-For", "198.51.100.7")
	if got := ClientIP(r); got != "192.0.2.10" {
		t.Errorf("ClientIP = %q, want the socket address 192.0.2.10", got)
	}
}
