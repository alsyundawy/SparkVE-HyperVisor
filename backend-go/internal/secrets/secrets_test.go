package secrets

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"testing"
)

func testKey(seed byte) []byte {
	k := make([]byte, keySizeBytes)
	for i := range k {
		k[i] = seed + byte(i)
	}
	return k
}

func TestEncryptDecryptAndRotation(t *testing.T) {
	k1 := testKey(1)
	k2 := testKey(41)

	kr, err := NewKeyring("v1", k1, "different-state-hmac-key")
	if err != nil {
		t.Fatalf("NewKeyring failed: %v", err)
	}
	plain := []byte("JBSWY3DPEHPK3PXP")
	env1, err := kr.Encrypt(plain)
	if err != nil {
		t.Fatalf("Encrypt failed: %v", err)
	}
	if env1.KeyID != "v1" || env1.Algorithm != Algorithm {
		t.Fatalf("unexpected envelope header: %+v", env1)
	}
	if bytes.Contains(env1.Ciphertext, plain) {
		t.Fatal("ciphertext leaked plaintext")
	}

	got, err := kr.Decrypt(env1)
	if err != nil || !bytes.Equal(got, plain) {
		t.Fatalf("Decrypt failed: got=%q err=%v", got, err)
	}

	// Rotate to v2; old v1 envelope must still decrypt.
	if err := kr.AddKey("v2", k2); err != nil {
		t.Fatalf("AddKey failed: %v", err)
	}
	if err := kr.SetActive("v2"); err != nil {
		t.Fatalf("SetActive failed: %v", err)
	}
	if kr.ActiveKeyID() != "v2" {
		t.Fatalf("expected active key v2, got %s", kr.ActiveKeyID())
	}
	env2, err := kr.Encrypt(plain)
	if err != nil || env2.KeyID != "v2" {
		t.Fatalf("Encrypt with v2 failed: keyID=%s err=%v", env2.KeyID, err)
	}
	if gotOld, err := kr.Decrypt(env1); err != nil || !bytes.Equal(gotOld, plain) {
		t.Fatalf("Decrypt old v1 envelope failed: %v", err)
	}
	if gotNew, err := kr.Decrypt(env2); err != nil || !bytes.Equal(gotNew, plain) {
		t.Fatalf("Decrypt v2 envelope failed: %v", err)
	}

	// Tampered key_id must fail authentication.
	tampered := env1
	tampered.KeyID = "v2"
	if _, err := kr.Decrypt(tampered); err == nil {
		t.Fatal("expected authentication error for tampered key_id")
	}

	// Tampered ciphertext must fail authentication.
	badCT := env1
	badCT.Ciphertext = append([]byte(nil), env1.Ciphertext...)
	badCT.Ciphertext[0] ^= 0xff
	if _, err := kr.Decrypt(badCT); err == nil {
		t.Fatal("expected authentication error for tampered ciphertext")
	}
}

func TestEncryptWithAADBindsContext(t *testing.T) {
	kr, err := NewKeyring("v1", testKey(7), "")
	if err != nil {
		t.Fatalf("NewKeyring failed: %v", err)
	}
	env, err := kr.EncryptWithAAD([]byte("secret-value"), []byte("user:usr-1"))
	if err != nil {
		t.Fatalf("EncryptWithAAD failed: %v", err)
	}
	if _, err := kr.DecryptWithAAD(env, []byte("user:usr-2")); err == nil {
		t.Fatal("expected AAD mismatch failure")
	}
	got, err := kr.DecryptWithAAD(env, []byte("user:usr-1"))
	if err != nil || string(got) != "secret-value" {
		t.Fatalf("DecryptWithAAD failed: %q %v", got, err)
	}
}

func TestNewKeyringFromEnvRejectsHMACKeyReuse(t *testing.T) {
	k := testKey(9)
	hexKey := hex.EncodeToString(k)
	b64Key := base64.StdEncoding.EncodeToString(k)

	t.Setenv(EnvSecretsKey, hexKey)
	t.Setenv(EnvSecretsKeyID, "kek-2027-01")
	t.Setenv(EnvStateHMACKey, hexKey)
	if _, err := NewKeyringFromEnv(); !errors.Is(err, ErrKeyReuse) {
		t.Fatalf("expected ErrKeyReuse for identical hex key, got %v", err)
	}

	// Cross-encoding reuse (base64 vs hex of identical bytes) must also be rejected.
	t.Setenv(EnvSecretsKey, b64Key)
	t.Setenv(EnvStateHMACKey, hexKey)
	if _, err := NewKeyringFromEnv(); !errors.Is(err, ErrKeyReuse) {
		t.Fatalf("expected ErrKeyReuse for cross-encoded reuse, got %v", err)
	}

	// Distinct key succeeds.
	t.Setenv(EnvStateHMACKey, hex.EncodeToString(testKey(99)))
	kr, err := NewKeyringFromEnv()
	if err != nil {
		t.Fatalf("expected success with distinct keys, got %v", err)
	}
	if kr.ActiveKeyID() != "kek-2027-01" {
		t.Fatalf("unexpected key_id: %s", kr.ActiveKeyID())
	}
}

func TestParseKeyRejectsInvalidLengths(t *testing.T) {
	if _, err := ParseKey(""); !errors.Is(err, ErrKeyMissing) {
		t.Fatalf("expected ErrKeyMissing, got %v", err)
	}
	if _, err := ParseKey("short-key"); !errors.Is(err, ErrInvalidKey) {
		t.Fatalf("expected ErrInvalidKey, got %v", err)
	}
	if _, err := ParseKey(base64.StdEncoding.EncodeToString([]byte("only-16-bytes!!!"))); !errors.Is(err, ErrInvalidKey) {
		t.Fatalf("expected ErrInvalidKey for 16-byte key, got %v", err)
	}
}
