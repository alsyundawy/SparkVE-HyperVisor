// Package totp implements RFC 6238 Time-Based One-Time Passwords using the Go standard library.
package totp

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1" // #nosec G505 -- RFC 6238 TOTP default algorithm required for authenticator compatibility.
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
)

const (
	// DefaultPeriodSeconds is the standard RFC 6238 time step.
	DefaultPeriodSeconds = 30
	// DefaultDigits is the standard 6-digit OTP length.
	DefaultDigits = 6
)

var base32NoPad = base32.StdEncoding.WithPadding(base32.NoPadding)

// GenerateSecret returns a cryptographically random 160-bit base32 secret without padding.
func GenerateSecret() (string, error) {
	buf := make([]byte, 20)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base32NoPad.EncodeToString(buf), nil
}

// KeyURI constructs a standard otpauth://totp/ enrollment URI for authenticator apps.
func KeyURI(issuer, account, secret string) string {
	cleanIssuer := strings.TrimSpace(issuer)
	if cleanIssuer == "" {
		cleanIssuer = "SparkVE"
	}
	label := url.PathEscape(cleanIssuer + ":" + strings.TrimSpace(account))
	q := url.Values{}
	q.Set("secret", strings.ToUpper(strings.TrimSpace(secret)))
	q.Set("issuer", cleanIssuer)
	q.Set("algorithm", "SHA1")
	q.Set("digits", "6")
	q.Set("period", "30")
	return "otpauth://totp/" + label + "?" + q.Encode()
}

// GenerateCode computes the 6-digit RFC 6238 TOTP code for secret at timestamp t.
func GenerateCode(secret string, t time.Time) (string, error) {
	norm := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(secret), " ", ""))
	norm = strings.TrimRight(norm, "=")
	key, err := base32NoPad.DecodeString(norm)
	if err != nil {
		return "", fmt.Errorf("invalid base32 TOTP secret: %w", err)
	}
	if len(key) < 10 {
		return "", errors.New("TOTP secret must contain at least 80 bits of entropy")
	}
	unix := t.UTC().Unix()
	if unix < 0 {
		return "", errors.New("timestamp must be non-negative")
	}
	counter := uint64(unix / DefaultPeriodSeconds)
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], counter)

	mac := hmac.New(sha1.New, key)
	mac.Write(msg[:])
	sum := mac.Sum(nil)

	offset := sum[len(sum)-1] & 0x0f
	truncated := (uint32(sum[offset]&0x7f) << 24) |
		(uint32(sum[offset+1]) << 16) |
		(uint32(sum[offset+2]) << 8) |
		uint32(sum[offset+3])
	code := truncated % 1000000
	return fmt.Sprintf("%06d", code), nil
}

// VerifyStep checks a user-supplied 6-digit code against secret allowing +/- skewSteps time steps.
// It scans all candidate steps in constant time and returns the matched RFC 6238 step counter.
func VerifyStep(secret, code string, t time.Time, skewSteps int) (int64, bool) {
	trimmed := strings.TrimSpace(code)
	if len(trimmed) != DefaultDigits {
		return 0, false
	}
	unix := t.UTC().Unix()
	if unix < 0 {
		return 0, false
	}
	if skewSteps < 0 {
		skewSteps = 0
	}
	if skewSteps > 2 {
		skewSteps = 2
	}
	baseStep := unix / DefaultPeriodSeconds
	matched := 0
	var matchedStep int64
	for step := -skewSteps; step <= skewSteps; step++ {
		candidateTime := t.Add(time.Duration(step*DefaultPeriodSeconds) * time.Second)
		candidate, err := GenerateCode(secret, candidateTime)
		if err != nil {
			return 0, false
		}
		eq := subtle.ConstantTimeCompare([]byte(candidate), []byte(trimmed))
		if eq == 1 && matched == 0 {
			matched = 1
			matchedStep = baseStep + int64(step)
		}
	}
	return matchedStep, matched == 1
}

// Verify checks a user-supplied 6-digit code against secret allowing +/- skewSteps time steps.
// Comparison runs in constant time across the candidate code bytes.
func Verify(secret, code string, t time.Time, skewSteps int) bool {
	_, ok := VerifyStep(secret, code, t, skewSteps)
	return ok
}
