package webauthn

import (
	"context"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestValidateRPID(t *testing.T) {
	valid := []string{
		"localhost",
		"example.com",
		"sparkve.prod.example.com",
		"Example.COM",
		"node-01.cluster.internal",
		"xn--bcher-kva.example",
		"1.example.com",
	}
	for _, rp := range valid {
		if err := ValidateRPID(rp); err != nil {
			t.Errorf("ValidateRPID(%q) unexpected error: %v", rp, err)
		}
	}

	invalid := []string{
		"",
		"   ",
		" example.com",
		"example.com ",
		"https://example.com",
		"http://localhost",
		"example.com:8443",
		"example.com/login",
		"example.com?a=1",
		"example.com#top",
		"user@example.com",
		"*.example.com",
		".example.com",
		"example.com.",
		"a..example.com",
		"-bad.example.com",
		"bad-.example.com",
		"bad_host.example.com",
		"example.com\\path",
		"127.0.0.1",
		"10.0.0.1",
		"169.254.169.254",
		"::1",
		"[::1]",
		"2001:db8::1",
		"127.1",
		"0177.0.0.1",
		"2130706433",
		"0x7f000001",
		"exämple.com",
		strings.Repeat("a", 64) + ".example.com",
		strings.Repeat("a.", 127) + "com",
	}
	for _, rp := range invalid {
		if err := ValidateRPID(rp); !errors.Is(err, ErrInvalidRPID) {
			t.Errorf("ValidateRPID(%q) = %v, want ErrInvalidRPID", rp, err)
		}
	}
}

func TestValidateOriginMatchesRPID(t *testing.T) {
	valid := []struct {
		origin string
		rpid   string
	}{
		{"https://example.com", "example.com"},
		{"https://sparkve.example.com", "example.com"},
		{"https://sparkve.example.com:8443", "example.com"},
		{"https://APP.EXAMPLE.COM:443", "example.com"},
		{"http://localhost", "localhost"},
		{"http://localhost:5173", "localhost"},
		{"https://localhost:8443", "localhost"},
	}
	for _, tc := range valid {
		if err := ValidateOriginMatchesRPID(tc.origin, tc.rpid); err != nil {
			t.Errorf("ValidateOriginMatchesRPID(%q, %q) unexpected error: %v", tc.origin, tc.rpid, err)
		}
	}

	invalid := []struct {
		origin  string
		rpid    string
		wantErr error
	}{
		{"http://example.com", "example.com", ErrInvalidOrigin},
		{"http://app.localhost:5173", "localhost", ErrInvalidOrigin},
		{"http://127.0.0.1:5173", "localhost", ErrInvalidOrigin},
		{"https://example.com/", "example.com", ErrInvalidOrigin},
		{"https://example.com/login", "example.com", ErrInvalidOrigin},
		{"https://example.com?x=1", "example.com", ErrInvalidOrigin},
		{"https://example.com#frag", "example.com", ErrInvalidOrigin},
		{"https://" + "user" + ":" + "pass" + "@example.com", "example.com", ErrInvalidOrigin},
		{"https://example.com:", "example.com", ErrInvalidOrigin},
		{"https://example.com:99999", "example.com", ErrInvalidOrigin},
		{"https://example.com:0", "example.com", ErrInvalidOrigin},
		{"ftp://example.com", "example.com", ErrInvalidOrigin},
		{"https://*.example.com", "example.com", ErrInvalidOrigin},
		{"https://example.com.", "example.com", ErrInvalidOrigin},
		{"https://notexample.com", "example.com", ErrOriginRPIDMismatch},
		{"https://example.com", "app.example.com", ErrOriginRPIDMismatch},
		{"https://other.org", "example.com", ErrOriginRPIDMismatch},
		{"https://example.com", "https://example.com", ErrInvalidRPID},
	}
	for _, tc := range invalid {
		if err := ValidateOriginMatchesRPID(tc.origin, tc.rpid); !errors.Is(err, tc.wantErr) {
			t.Errorf("ValidateOriginMatchesRPID(%q, %q) = %v, want %v", tc.origin, tc.rpid, err, tc.wantErr)
		}
	}
}

func TestChallengeLifecycleAndValidation(t *testing.T) {
	now := time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)
	ch, err := NewChallenge(CeremonyRegistration, "usr-1", "Example.COM", now, 2*time.Minute)
	if err != nil {
		t.Fatalf("NewChallenge failed: %v", err)
	}
	if ch.RPID != "example.com" {
		t.Fatalf("expected lowercased rpid, got %q", ch.RPID)
	}
	if err := ValidateChallenge(ch, ch.Challenge, "https://app.example.com", now.Add(time.Minute)); err != nil {
		t.Fatalf("ValidateChallenge valid case failed: %v", err)
	}
	if err := ValidateChallenge(ch, ch.Challenge, "https://app.example.com", now.Add(2*time.Minute)); !errors.Is(err, ErrChallengeExpired) {
		t.Fatalf("expected ErrChallengeExpired at boundary, got %v", err)
	}
	wrong := base64.RawURLEncoding.EncodeToString(make([]byte, DefaultChallengeBytes))
	if err := ValidateChallenge(ch, wrong, "https://app.example.com", now.Add(time.Second)); !errors.Is(err, ErrChallengeMismatch) {
		t.Fatalf("expected ErrChallengeMismatch, got %v", err)
	}
	short := base64.RawURLEncoding.EncodeToString(make([]byte, 8))
	if err := ValidateChallenge(ch, short, "https://app.example.com", now.Add(time.Second)); !errors.Is(err, ErrInvalidChallenge) {
		t.Fatalf("expected ErrInvalidChallenge for short challenge, got %v", err)
	}
	if err := ValidateChallenge(ch, ch.Challenge, "https://evil.org", now.Add(time.Second)); !errors.Is(err, ErrOriginRPIDMismatch) {
		t.Fatalf("expected ErrOriginRPIDMismatch, got %v", err)
	}
	capped, err := NewChallenge(CeremonyAuthentication, "usr-1", "example.com", now, 2*time.Hour)
	if err != nil {
		t.Fatalf("NewChallenge cap failed: %v", err)
	}
	if got := capped.ExpiresAt.Sub(capped.CreatedAt); got != MaxCeremonyTimeout {
		t.Fatalf("expected capped TTL %s, got %s", MaxCeremonyTimeout, got)
	}
}

func TestBuildRegistrationOptionsAndUnconfiguredProvider(t *testing.T) {
	now := time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)
	cfg := RelyingPartyConfig{
		ID:          "sparkve.example.com",
		DisplayName: "SparkVE HyperVisor",
		Origins:     []string{"https://sparkve.example.com"},
	}
	ch, err := NewChallenge(CeremonyRegistration, "usr-42", cfg.ID, now, 3*time.Minute)
	if err != nil {
		t.Fatalf("NewChallenge failed: %v", err)
	}
	excl := base64.RawURLEncoding.EncodeToString([]byte("cred-0123456789abcdef"))
	opts, err := BuildRegistrationOptions(cfg, PublicKeyCredentialUserEntity{
		ID:   "usr-42",
		Name: "admin@sparkve.example.com",
	}, ch, []string{excl})
	if err != nil {
		t.Fatalf("BuildRegistrationOptions failed: %v", err)
	}
	if opts.RP.ID != cfg.ID || opts.TimeoutMs != 180000 || len(opts.ExcludeCredentials) != 1 {
		t.Fatalf("unexpected registration options: %+v", opts)
	}
	if opts.User.DisplayName != "admin@sparkve.example.com" {
		t.Fatalf("expected displayName fallback to name, got %q", opts.User.DisplayName)
	}
	if err := CheckSignCount(10, 11); err != nil {
		t.Fatalf("expected advancing sign count allowed, got %v", err)
	}
	if err := CheckSignCount(10, 10); !errors.Is(err, ErrSignCountRegression) {
		t.Fatalf("expected ErrSignCountRegression, got %v", err)
	}
	if err := CheckSignCount(0, 0); err != nil {
		t.Fatalf("expected 0->0 counter allowed for non-counting authenticators, got %v", err)
	}

	var p Provider = UnconfiguredProvider{}
	if _, _, err := p.BeginRegistration(context.Background(), opts.User, nil); !errors.Is(err, ErrAdapterNotConfigured) {
		t.Fatalf("expected ErrAdapterNotConfigured, got %v", err)
	}
	if _, err := p.FinishRegistration(context.Background(), ch, cfg.Origins[0], nil); !errors.Is(err, ErrAdapterNotConfigured) {
		t.Fatalf("expected ErrAdapterNotConfigured, got %v", err)
	}
	if _, _, err := p.BeginAuthentication(context.Background(), "usr-42", nil); !errors.Is(err, ErrAdapterNotConfigured) {
		t.Fatalf("expected ErrAdapterNotConfigured, got %v", err)
	}
	if _, err := p.FinishAuthentication(context.Background(), ch, cfg.Origins[0], nil, CredentialRecord{}); !errors.Is(err, ErrAdapterNotConfigured) {
		t.Fatalf("expected ErrAdapterNotConfigured, got %v", err)
	}
}
