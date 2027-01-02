package secrets

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestParseSecretRef(t *testing.T) {
	valid := []struct {
		ref        string
		wantScheme string
		wantKey    string
	}{
		{"env:SPARKVE_BMC_TOKEN", "env", "SPARKVE_BMC_TOKEN"},
		{"ENV:_INTERNAL_2", "env", "_INTERNAL_2"},
		{"vault:secret/data/bmc", "vault", "secret/data/bmc"},
		{"vault:secret/ceph", "vault", "secret/ceph"},
		{"VAULT:sparkve/cluster-01/db.creds", "vault", "sparkve/cluster-01/db.creds"},
	}
	for _, tc := range valid {
		scheme, key, err := ParseSecretRef(tc.ref)
		if err != nil || scheme != tc.wantScheme || key != tc.wantKey {
			t.Errorf("ParseSecretRef(%q) = (%q, %q, %v), want (%q, %q, nil)", tc.ref, scheme, key, err, tc.wantScheme, tc.wantKey)
		}
	}

	invalid := []string{
		"",
		"   ",
		"plaintext-secret",
		"file:/etc/passwd",
		"https://example.com/secret",
		"env:",
		"env:123ABC",
		"env:BAD-NAME",
		"env:FOO BAR",
		"vault:",
		"vault:/secret/data/bmc",
		"vault:secret/data/bmc/",
		"vault:secret//bmc",
		"vault:secret/../admin",
		"vault:secret/./bmc",
		"vault:secret/%2e%2e/admin",
		"vault:secret/bmc?version=2",
		"vault:secret/bmc#field",
		"vault:secret\\bmc",
		"env:GOOD\nINJECT",
	}
	for _, ref := range invalid {
		if _, _, err := ParseSecretRef(ref); !errors.Is(err, ErrInvalidSecretRef) {
			t.Errorf("ParseSecretRef(%q) err = %v, want ErrInvalidSecretRef", ref, err)
		}
	}
}

func TestOpenBaoConfigRejectsInsecureAndSSRF(t *testing.T) {
	badConfigs := []struct {
		name    string
		cfg     OpenBaoConfig
		wantErr error
	}{
		{"http scheme", OpenBaoConfig{Address: "http://vault.example.com", Token: "t"}, ErrOpenBaoConfig},
		{"userinfo", OpenBaoConfig{Address: "https://" + "user" + ":" + "pass" + "@vault.example.com", Token: "t"}, ErrOpenBaoConfig},
		{"query", OpenBaoConfig{Address: "https://vault.example.com?x=1", Token: "t"}, ErrOpenBaoConfig},
		{"fragment", OpenBaoConfig{Address: "https://vault.example.com#x", Token: "t"}, ErrOpenBaoConfig},
		{"insecure tls", OpenBaoConfig{Address: "https://vault.example.com", Token: "t", TLSConfig: &tls.Config{InsecureSkipVerify: true}}, ErrOpenBaoConfig}, // #nosec G402 -- intentionally testing rejection of InsecureSkipVerify.
		{"wildcard allowlist", OpenBaoConfig{Address: "https://vault.example.com", Token: "t", AllowedHosts: []string{"*.internal"}}, ErrOpenBaoConfig},
		{"missing token", OpenBaoConfig{Address: "https://vault.example.com"}, ErrOpenBaoConfig},
		{"loopback ipv4", OpenBaoConfig{Address: "https://127.0.0.1:8200", Token: "t"}, ErrOpenBaoSSRFBlocked},
		{"loopback ipv6", OpenBaoConfig{Address: "https://[::1]:8200", Token: "t"}, ErrOpenBaoSSRFBlocked},
		{"loopback mapped", OpenBaoConfig{Address: "https://[::ffff:127.0.0.1]:8200", Token: "t"}, ErrOpenBaoSSRFBlocked},
		{"loopback with allowPrivate", OpenBaoConfig{Address: "https://localhost:8200", Token: "t", AllowPrivate: true}, ErrOpenBaoSSRFBlocked},
		{"metadata ipv4", OpenBaoConfig{Address: "https://169.254.169.254", Token: "t", AllowPrivate: true, AllowedHosts: []string{"169.254.169.254"}}, ErrOpenBaoSSRFBlocked},
		{"metadata ipv6", OpenBaoConfig{Address: "https://[fd00:ec2::254]", Token: "t", AllowPrivate: true}, ErrOpenBaoSSRFBlocked},
		{"metadata alibaba", OpenBaoConfig{Address: "https://100.100.100.200", Token: "t", AllowPrivate: true}, ErrOpenBaoSSRFBlocked},
		{"metadata google host", OpenBaoConfig{Address: "https://metadata.google.internal", Token: "t", AllowPrivate: true, AllowedHosts: []string{"metadata.google.internal"}}, ErrOpenBaoSSRFBlocked},
		{"private blocked by default", OpenBaoConfig{Address: "https://10.0.0.10:8200", Token: "t"}, ErrOpenBaoSSRFBlocked},
		{"internal host blocked", OpenBaoConfig{Address: "https://bao.internal:8200", Token: "t"}, ErrOpenBaoSSRFBlocked},
		{"bad mount", OpenBaoConfig{Address: "https://vault.example.com", Mount: "../sys", Token: "t"}, ErrOpenBaoConfig},
	}
	for _, tc := range badConfigs {
		if _, err := NewOpenBaoClient(tc.cfg); !errors.Is(err, tc.wantErr) {
			t.Errorf("%s: NewOpenBaoClient err = %v, want %v", tc.name, err, tc.wantErr)
		}
	}

	if err := ValidateOpenBaoConfig(OpenBaoConfig{
		Address:      "https://10.0.0.10:8200",
		AllowPrivate: true,
	}); err != nil {
		t.Fatalf("expected AllowPrivate config valid without token, got %v", err)
	}
	if err := ValidateOpenBaoConfig(OpenBaoConfig{
		Address:      "https://10.0.0.10:8200",
		AllowedHosts: []string{"10.0.0.10:8200"},
	}); err != nil {
		t.Fatalf("expected explicitly allowlisted private host valid, got %v", err)
	}
}

func TestOpenBaoClientReadKVv2SuccessAndTLS(t *testing.T) {
	// #nosec G101 -- synthetic test token, not a real credential.
	const testToken = "s.super-secret-openbao-token-value"
	var gotPath, gotToken, gotNS string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotToken = r.Header.Get("X-Vault-Token")
		gotNS = r.Header.Get("X-Vault-Namespace")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"data":{"username":"bmc-admin","password":"redacted-example-value"}}}`))
	}))
	defer srv.Close()

	client, err := NewOpenBaoClient(OpenBaoConfig{
		Address:                  srv.URL,
		Mount:                    "kv",
		Namespace:                "prod",
		Token:                    testToken,
		allowInsecureHTTPForTest: true,
		allowLoopbackForTest:     true,
	})
	if err != nil {
		t.Fatalf("NewOpenBaoClient failed: %v", err)
	}
	data, err := client.ReadKVv2(context.Background(), "sparkve/bmc")
	if err != nil {
		t.Fatalf("ReadKVv2 failed: %v", err)
	}
	if gotPath != "/v1/kv/data/sparkve/bmc" || gotToken != testToken || gotNS != "prod" {
		t.Fatalf("unexpected request metadata: path=%q tokenSet=%v ns=%q", gotPath, gotToken == testToken, gotNS)
	}
	if data["username"] != "bmc-admin" {
		t.Fatalf("unexpected secret payload: %#v", data)
	}

	tlsSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"data":{"ok":true}}}`))
	}))
	defer tlsSrv.Close()

	pool := x509.NewCertPool()
	pool.AddCert(tlsSrv.Certificate())
	tlsClient, err := NewOpenBaoClient(OpenBaoConfig{
		Address:              tlsSrv.URL,
		Token:                testToken,
		TLSConfig:            &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12},
		allowLoopbackForTest: true,
	})
	if err != nil {
		t.Fatalf("NewOpenBaoClient TLS failed: %v", err)
	}
	tlsData, err := tlsClient.ReadKVv2(context.Background(), "health/check")
	if err != nil || tlsData["ok"] != true {
		t.Fatalf("ReadKVv2 TLS failed: data=%#v err=%v", tlsData, err)
	}
}

func TestOpenBaoClientRefusesRedirectAndNeverLeaksToken(t *testing.T) {
	// #nosec G101 -- synthetic test token, not a real credential.
	const testToken = "s.never-leak-this-token-999"
	var redirectHits atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		redirectHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer target.Close()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/secret/data/redir":
			http.Redirect(w, r, target.URL+"/steal", http.StatusFound)
		case "/v1/secret/data/auth":
			http.Error(w, "denied token "+testToken, http.StatusForbidden)
		case "/v1/secret/data/missing":
			http.Error(w, "not found "+testToken, http.StatusNotFound)
		case "/v1/secret/data/boom":
			http.Error(w, "internal "+testToken, http.StatusInternalServerError)
		case "/v1/secret/data/badjson":
			_, _ = w.Write([]byte("invalid json containing " + testToken))
		case "/v1/secret/data/huge":
			_, _ = w.Write([]byte(strings.Repeat("A", MaxOpenBaoResponseBytes+32)))
		}
	}))
	defer srv.Close()

	client, err := NewOpenBaoClient(OpenBaoConfig{
		Address:                  srv.URL,
		Token:                    testToken,
		allowInsecureHTTPForTest: true,
		allowLoopbackForTest:     true,
	})
	if err != nil {
		t.Fatalf("NewOpenBaoClient failed: %v", err)
	}

	checks := []struct {
		path    string
		wantErr error
	}{
		{"redir", ErrOpenBaoRedirectBlocked},
		{"auth", ErrOpenBaoAuth},
		{"missing", ErrOpenBaoNotFound},
		{"badjson", ErrOpenBaoInvalidResponse},
		{"huge", ErrOpenBaoResponseTooLarge},
	}
	for _, tc := range checks {
		_, err := client.ReadKVv2(context.Background(), tc.path)
		if !errors.Is(err, tc.wantErr) {
			t.Errorf("path %q err = %v, want %v", tc.path, err, tc.wantErr)
		}
		if err != nil && strings.Contains(err.Error(), testToken) {
			t.Errorf("path %q leaked token in error: %v", tc.path, err)
		}
	}
	if _, err := client.ReadKVv2(context.Background(), "boom"); err == nil || strings.Contains(err.Error(), testToken) {
		t.Fatalf("expected token-free HTTP 500 error, got %v", err)
	}
	if redirectHits.Load() != 0 {
		t.Fatalf("redirect target was contacted %d times", redirectHits.Load())
	}

	for _, badPath := range []string{"../sys/raw", "%2e%2e/sys", "/abs", "a//b", "a?b=1", "vault:a/b"} {
		if _, err := client.ReadKVv2(context.Background(), badPath); !errors.Is(err, ErrInvalidSecretRef) {
			t.Errorf("ReadKVv2(%q) err = %v, want ErrInvalidSecretRef", badPath, err)
		}
	}
}

func TestOpenBaoPinnedDialAndTokenJSONOmission(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	// #nosec G101 -- synthetic test token, not a real credential.
	const testToken = "s.json-hidden-token"
	cfg := OpenBaoConfig{
		Address:                  srv.URL,
		Token:                    testToken,
		allowInsecureHTTPForTest: true,
		allowLoopbackForTest:     true,
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}
	if strings.Contains(string(raw), testToken) {
		t.Fatalf("OpenBaoConfig JSON leaked token: %s", string(raw))
	}

	client, err := NewOpenBaoClient(cfg)
	if err != nil {
		t.Fatalf("NewOpenBaoClient failed: %v", err)
	}
	tr := client.client.Transport.(*http.Transport)
	for _, target := range []string{"169.254.169.254:443", "[fd00:ec2::254]:443", "[::ffff:169.254.169.254]:443", "metadata.google.internal:443"} {
		if _, err := tr.DialContext(context.Background(), "tcp", target); !errors.Is(err, ErrOpenBaoSSRFBlocked) {
			t.Errorf("DialContext(%q) err = %v, want ErrOpenBaoSSRFBlocked", target, err)
		}
	}
}
