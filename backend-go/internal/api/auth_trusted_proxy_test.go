package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestClientKeyTrustedProxies(t *testing.T) {
	cases := []struct {
		name    string
		trusted string
		remote  string
		xff     []string
		realIP  string
		want    string
	}{
		{
			name:    "default-empty-ignores-proxy-headers",
			trusted: "",
			remote:  "127.0.0.1:43210",
			xff:     []string{"198.51.100.99"},
			realIP:  "203.0.113.5",
			want:    "127.0.0.1",
		},
		{
			name:    "untrusted-remote-ignores-spoofed-headers",
			trusted: "127.0.0.1/32,10.0.0.0/24",
			remote:  "203.0.113.42:5555",
			xff:     []string{"198.51.100.1"},
			realIP:  "198.51.100.2",
			want:    "203.0.113.42",
		},
		{
			name:    "trusted-proxy-picks-rightmost-untrusted-xff",
			trusted: "127.0.0.1/8",
			remote:  "127.0.0.1:8080",
			xff:     []string{"198.51.100.99, 203.0.113.5"},
			realIP:  "192.0.2.77",
			want:    "203.0.113.5",
		},
		{
			name:    "multi-hop-trusted-chain-skips-internal-proxies",
			trusted: "127.0.0.1, 10.200.0.96/28",
			remote:  "127.0.0.1:8080",
			xff:     []string{"198.51.100.99", "203.0.113.10, 10.200.0.98"},
			want:    "203.0.113.10",
		},
		{
			name:    "trusted-proxy-falls-back-to-x-real-ip",
			trusted: "127.0.0.1",
			remote:  "127.0.0.1:8080",
			realIP:  "203.0.113.20",
			want:    "203.0.113.20",
		},
		{
			name:    "malformed-rightmost-xff-does-not-trust-leftmost",
			trusted: "127.0.0.1",
			remote:  "127.0.0.1:8080",
			xff:     []string{"198.51.100.99, not-an-ip"},
			want:    "127.0.0.1",
		},
		{
			name:    "malformed-rightmost-xff-does-not-fall-through-to-real-ip",
			trusted: "127.0.0.1",
			remote:  "127.0.0.1:8080",
			xff:     []string{"198.51.100.99, garbage"},
			realIP:  "203.0.113.88",
			want:    "127.0.0.1",
		},
		{
			name:    "all-xff-trusted-falls-back-to-remote",
			trusted: "127.0.0.1, 10.0.0.0/24",
			remote:  "127.0.0.1:8080",
			xff:     []string{"10.0.0.5, 10.0.0.6"},
			want:    "127.0.0.1",
		},
		{
			name:    "ipv4-mapped-ipv6-remote-matches-ipv4-cidr",
			trusted: "127.0.0.0/8",
			remote:  "[::ffff:127.0.0.1]:9000",
			xff:     []string{"203.0.113.7"},
			want:    "203.0.113.7",
		},
		{
			name:    "ipv6-trusted-proxy-and-client",
			trusted: "::1/128",
			remote:  "[::1]:8443",
			xff:     []string{"2001:db8::10"},
			want:    "2001:db8::10",
		},
		{
			name:    "invalid-trusted-entries-ignored-fail-closed",
			trusted: "*, invalid, 999.0.0.1, ",
			remote:  "127.0.0.1:8080",
			xff:     []string{"198.51.100.5"},
			realIP:  "198.51.100.6",
			want:    "127.0.0.1",
		},
		{
			name:    "ipv6-zone-rejected-in-proxy-headers",
			trusted: "127.0.0.1",
			remote:  "127.0.0.1:8080",
			xff:     []string{"fe80::1%eth0"},
			realIP:  "fe80::2%lo",
			want:    "127.0.0.1",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("SPARKVE_TRUSTED_PROXIES", tc.trusted)
			req := httptest.NewRequest(http.MethodPost, "/api/auth/login", nil)
			req.RemoteAddr = tc.remote
			for _, v := range tc.xff {
				req.Header.Add("X-Forwarded-For", v)
			}
			if tc.realIP != "" {
				req.Header.Set("X-Real-IP", tc.realIP)
			}
			if got := clientKey(req); got != tc.want {
				t.Fatalf("clientKey() = %q, want %q", got, tc.want)
			}
		})
	}
}
