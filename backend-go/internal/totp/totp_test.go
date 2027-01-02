package totp

import (
	"encoding/base32"
	"strings"
	"testing"
	"time"
)

func TestGenerateAndVerifyRFC6238Vector(t *testing.T) {
	// RFC 6238 Appendix B SHA-1 test key: ASCII "12345678901234567890"
	secret := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString([]byte("12345678901234567890"))

	// T = 59s -> 8-digit RFC vector is 94287082 -> 6-digit mod 10^6 is 287082.
	ts := time.Unix(59, 0).UTC()
	code, err := GenerateCode(secret, ts)
	if err != nil {
		t.Fatalf("GenerateCode failed: %v", err)
	}
	if code != "287082" {
		t.Fatalf("expected RFC 6238 code 287082, got %s", code)
	}
	if !Verify(secret, "287082", ts, 1) {
		t.Fatal("expected valid TOTP code verification")
	}
	if !Verify(secret, "287082", ts.Add(30*time.Second), 1) {
		t.Fatal("expected skew +/-1 step to succeed")
	}
	if Verify(secret, "287082", ts.Add(120*time.Second), 1) {
		t.Fatal("expected stale TOTP code beyond skew window to fail")
	}
	if Verify(secret, "000000", ts, 1) {
		t.Fatal("expected wrong TOTP code to fail")
	}
}

func TestGenerateSecretAndURI(t *testing.T) {
	sec, err := GenerateSecret()
	if err != nil {
		t.Fatalf("GenerateSecret failed: %v", err)
	}
	if len(sec) != 32 {
		t.Fatalf("expected 32 base32 chars for 20-byte secret, got %d", len(sec))
	}
	uri := KeyURI("SparkVE", "admin@sparkve.local", sec)
	if !strings.HasPrefix(uri, "otpauth://totp/SparkVE:admin@sparkve.local?") || !strings.Contains(uri, "secret="+sec) {
		t.Fatalf("unexpected otpauth URI: %s", uri)
	}
}
