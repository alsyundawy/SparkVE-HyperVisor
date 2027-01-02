package backup

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"strings"
	"testing"
	"time"
)

func TestVerifyAndUnsealRestoreAndRPO(t *testing.T) {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	payload := []byte("disk-block-image-content")
	aad := []byte("vm-101")
	enc, err := EncryptEnvelopeWithDigests(key, payload, aad)
	if err != nil {
		t.Fatalf("EncryptEnvelopeWithDigests: %v", err)
	}
	if enc.CiphertextSHA256 == enc.PlaintextSHA256 {
		t.Fatal("expected distinct ciphertext and plaintext digests")
	}
	res, err := VerifyAndUnsealRestore(enc.Envelope, key, aad, enc.PlaintextSHA256)
	if err != nil || !bytes.Equal(res.Plaintext, payload) || res.BytesRestored != len(payload) ||
		res.PlaintextSHA256 != enc.PlaintextSHA256 || res.SHA256Hex != enc.PlaintextSHA256 || res.CiphertextSHA256 != enc.CiphertextSHA256 {
		t.Fatalf("VerifyAndUnsealRestore failed: %v %+v", err, res)
	}
	// Plaintext and ciphertext digest domains must not be interchangeable.
	if _, err := VerifyAndUnsealRestore(enc.Envelope, key, aad, enc.CiphertextSHA256); err == nil {
		t.Fatal("expected plaintext verifier to reject ciphertext digest")
	}
	if _, err := VerifyAndUnsealRestore(enc.Envelope, key, aad, hex.EncodeToString(make([]byte, 32))); err == nil {
		t.Fatal("expected checksum mismatch rejection")
	}
	if _, err := VerifyAndUnsealRestore(enc.Envelope, key, aad, strings.Repeat("z", 64)); err == nil {
		t.Fatal("expected non-hex digest rejection")
	}

	envRes, err := VerifyAndUnsealRestoreEnvelope(enc.Envelope, key, aad, enc.CiphertextSHA256)
	if err != nil || !bytes.Equal(envRes.Plaintext, payload) || envRes.CiphertextSHA256 != enc.CiphertextSHA256 || envRes.PlaintextSHA256 != enc.PlaintextSHA256 {
		t.Fatalf("VerifyAndUnsealRestoreEnvelope failed: %v %+v", err, envRes)
	}
	if _, err := VerifyAndUnsealRestoreEnvelope(enc.Envelope, key, aad, enc.PlaintextSHA256); err == nil {
		t.Fatal("expected envelope verifier to reject plaintext digest")
	}

	bothRes, err := VerifyAndUnsealRestoreWithDigests(enc.Envelope, key, aad, enc.CiphertextSHA256, enc.PlaintextSHA256)
	if err != nil || !bytes.Equal(bothRes.Plaintext, payload) || bothRes.CiphertextSHA256 != enc.CiphertextSHA256 || bothRes.PlaintextSHA256 != enc.PlaintextSHA256 {
		t.Fatalf("VerifyAndUnsealRestoreWithDigests failed: %v %+v", err, bothRes)
	}
	if _, err := VerifyAndUnsealRestoreWithDigests(enc.Envelope, key, aad, enc.PlaintextSHA256, enc.CiphertextSHA256); err == nil {
		t.Fatal("expected dual verifier to reject swapped digests")
	}

	tampered := append([]byte(nil), enc.Envelope...)
	tampered[len(tampered)-1] ^= 0xFF
	if _, err := VerifyAndUnsealRestoreEnvelope(tampered, key, aad, enc.CiphertextSHA256); err == nil {
		t.Fatal("expected tampered envelope rejection")
	}

	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	ok, age := RPOCheck(now.Add(-30*time.Minute), now, time.Hour)
	if !ok || age != 1800 {
		t.Fatalf("expected RPO compliant: %v %d", ok, age)
	}
	bad, _ := RPOCheck(now.Add(-2*time.Hour), now, time.Hour)
	if bad {
		t.Fatal("expected RPO violation")
	}
}
