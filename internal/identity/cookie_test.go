package identity

import (
	"crypto/tls"
	"net/http"
	"testing"
)

func TestRequestIsHTTPS(t *testing.T) {
	cases := []struct {
		name   string
		tls    bool
		proto  string
		expect bool
	}{
		{name: "direct tls", tls: true, expect: true},
		{name: "forwarded https", proto: "https", expect: true},
		{name: "forwarded https first", proto: "https, http", expect: true},
		{name: "forwarded http", proto: "http", expect: false},
		{name: "plain http", expect: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, err := http.NewRequest(http.MethodGet, "http://example.test/", nil)
			if err != nil {
				t.Fatal(err)
			}
			if tc.tls {
				r.TLS = &tls.ConnectionState{}
			}
			if tc.proto != "" {
				r.Header.Set("X-Forwarded-Proto", tc.proto)
			}
			if got := requestIsHTTPS(r); got != tc.expect {
				t.Fatalf("requestIsHTTPS() = %v, want %v", got, tc.expect)
			}
		})
	}
}
