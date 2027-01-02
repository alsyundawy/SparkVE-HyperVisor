// Package secrets provides local KEK envelope encryption (AES-256-GCM + HKDF-SHA256)
// with key_id rotation support using only the Go standard library.
package secrets

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
)

// Environment variable names for local KEK configuration.
const (
	// #nosec G101 -- environment variable name constant, not a secret value.
	EnvSecretsKey = "SPARKVE_SECRETS_KEY"
	// #nosec G101 -- environment variable name constant, not a secret value.
	EnvSecretsKeyID = "SPARKVE_SECRETS_KEY_ID"
	// #nosec G101 -- environment variable name constant, not a secret value.
	EnvStateHMACKey = "SPARKVE_STATE_HMAC_KEY"

	DefaultKeyID = "v1"
	Algorithm    = "AES-256-GCM"
	keySizeBytes = 32
	nonceBytes   = 12
	hkdfInfoBase = "sparkve-secrets-envelope-v1:"
)

var (
	// ErrKeyMissing is returned when SPARKVE_SECRETS_KEY is empty.
	ErrKeyMissing = errors.New("SPARKVE_SECRETS_KEY is not configured")
	// ErrInvalidKey is returned when a KEK fails length or format validation.
	ErrInvalidKey = errors.New("secrets key must decode to exactly 32 bytes (hex or base64)")
	// ErrKeyReuse is returned when SPARKVE_SECRETS_KEY matches SPARKVE_STATE_HMAC_KEY.
	ErrKeyReuse = errors.New("SPARKVE_SECRETS_KEY must be distinct from SPARKVE_STATE_HMAC_KEY")
	// ErrUnknownKeyID is returned when decrypting an envelope with an unregistered key_id.
	ErrUnknownKeyID = errors.New("unknown encryption key_id")
	// ErrInvalidEnvelope is returned when an envelope is malformed or uses an unsupported algorithm.
	ErrInvalidEnvelope = errors.New("invalid encrypted envelope")
)

// Envelope holds an authenticated AES-256-GCM ciphertext tagged with its KEK key_id.
type Envelope struct {
	KeyID      string `json:"keyId"`
	Algorithm  string `json:"algorithm"`
	Nonce      []byte `json:"nonce"`
	Ciphertext []byte `json:"ciphertext"`
}

// Keyring manages one active KEK and optional retired KEKs for zero-downtime key_id rotation.
type Keyring struct {
	mu          sync.RWMutex
	activeKeyID string
	keys        map[string][keySizeBytes]byte
	hmacGuard   string
}

// ParseKey decodes a 32-byte key from either 64-character hex or standard/raw base64.
func ParseKey(raw string) ([]byte, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, ErrKeyMissing
	}
	if len(trimmed) == keySizeBytes*2 {
		if b, err := hex.DecodeString(trimmed); err == nil && len(b) == keySizeBytes {
			return b, nil
		}
	}
	for _, enc := range []*base64.Encoding{
		base64.StdEncoding,
		base64.RawStdEncoding,
		base64.URLEncoding,
		base64.RawURLEncoding,
	} {
		if b, err := enc.DecodeString(trimmed); err == nil && len(b) == keySizeBytes {
			return b, nil
		}
	}
	return nil, ErrInvalidKey
}

func keyMatchesHMAC(key []byte, rawKey, stateHMACKey string) bool {
	trimmedHMAC := strings.TrimSpace(stateHMACKey)
	if trimmedHMAC == "" {
		return false
	}
	trimmedRaw := strings.TrimSpace(rawKey)
	if trimmedRaw != "" {
		rawSum := sha256.Sum256([]byte(trimmedRaw))
		hmacSum := sha256.Sum256([]byte(trimmedHMAC))
		if subtle.ConstantTimeCompare(rawSum[:], hmacSum[:]) == 1 {
			return true
		}
	}
	// Compare decoded bytes when SPARKVE_STATE_HMAC_KEY is also hex/base64 encoded.
	if decodedHMAC, err := ParseKey(trimmedHMAC); err == nil && subtle.ConstantTimeCompare(key, decodedHMAC) == 1 {
		return true
	}
	// Compare raw key bytes directly against UTF-8 bytes of SPARKVE_STATE_HMAC_KEY.
	if len(trimmedHMAC) == keySizeBytes && subtle.ConstantTimeCompare(key, []byte(trimmedHMAC)) == 1 {
		return true
	}
	return false
}

func validKeyID(keyID string) bool {
	if keyID == "" || len(keyID) > 64 {
		return false
	}
	for _, r := range keyID {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
			continue
		}
		return false
	}
	return true
}

// NewKeyring constructs a Keyring with a validated 32-byte active KEK distinct from stateHMACKey.
func NewKeyring(activeKeyID string, activeKey []byte, stateHMACKey string) (*Keyring, error) {
	keyID := strings.TrimSpace(activeKeyID)
	if keyID == "" {
		keyID = DefaultKeyID
	}
	if !validKeyID(keyID) {
		return nil, fmt.Errorf("invalid key_id %q", keyID)
	}
	if len(activeKey) != keySizeBytes {
		return nil, ErrInvalidKey
	}
	if keyMatchesHMAC(activeKey, "", stateHMACKey) {
		return nil, ErrKeyReuse
	}
	var k [keySizeBytes]byte
	copy(k[:], activeKey)
	return &Keyring{
		activeKeyID: keyID,
		keys:        map[string][keySizeBytes]byte{keyID: k},
		hmacGuard:   strings.TrimSpace(stateHMACKey),
	}, nil
}

// NewKeyringFromEnv loads SPARKVE_SECRETS_KEY and optional SPARKVE_SECRETS_KEY_ID,
// refusing to reuse SPARKVE_STATE_HMAC_KEY.
func NewKeyringFromEnv() (*Keyring, error) {
	rawKey := strings.TrimSpace(os.Getenv(EnvSecretsKey))
	stateHMAC := strings.TrimSpace(os.Getenv(EnvStateHMACKey))
	keyBytes, err := ParseKey(rawKey)
	if err != nil {
		return nil, err
	}
	if keyMatchesHMAC(keyBytes, rawKey, stateHMAC) {
		return nil, ErrKeyReuse
	}
	keyID := strings.TrimSpace(os.Getenv(EnvSecretsKeyID))
	if keyID == "" {
		keyID = DefaultKeyID
	}
	return NewKeyring(keyID, keyBytes, stateHMAC)
}

// AddKey registers an additional 32-byte KEK (for decryption during rotation or promotion).
func (kr *Keyring) AddKey(keyID string, rawKey []byte) error {
	cleanID := strings.TrimSpace(keyID)
	if !validKeyID(cleanID) {
		return fmt.Errorf("invalid key_id %q", cleanID)
	}
	if len(rawKey) != keySizeBytes {
		return ErrInvalidKey
	}
	kr.mu.Lock()
	defer kr.mu.Unlock()
	if keyMatchesHMAC(rawKey, "", kr.hmacGuard) {
		return ErrKeyReuse
	}
	var k [keySizeBytes]byte
	copy(k[:], rawKey)
	kr.keys[cleanID] = k
	return nil
}

// SetActive rotates the encryption key_id to an already-registered key.
func (kr *Keyring) SetActive(keyID string) error {
	cleanID := strings.TrimSpace(keyID)
	kr.mu.Lock()
	defer kr.mu.Unlock()
	if _, ok := kr.keys[cleanID]; !ok {
		return fmt.Errorf("%w: %s", ErrUnknownKeyID, cleanID)
	}
	kr.activeKeyID = cleanID
	return nil
}

// ActiveKeyID returns the currently active encryption key_id.
func (kr *Keyring) ActiveKeyID() string {
	kr.mu.RLock()
	defer kr.mu.RUnlock()
	return kr.activeKeyID
}

// DeriveSubkey derives a domain-separated 32-byte subkey from the active KEK via HKDF-SHA256
// for callers such as backup envelope encryption without exposing the raw master KEK.
func (kr *Keyring) DeriveSubkey(purpose string) ([]byte, string, error) {
	if kr == nil {
		return nil, "", ErrKeyMissing
	}
	cleanPurpose := strings.TrimSpace(purpose)
	if !validKeyID(cleanPurpose) || strings.Contains(cleanPurpose, "..") {
		return nil, "", fmt.Errorf("invalid subkey purpose %q", purpose)
	}
	kr.mu.RLock()
	keyID := kr.activeKeyID
	master, ok := kr.keys[keyID]
	kr.mu.RUnlock()
	if !ok {
		return nil, "", fmt.Errorf("%w: %s", ErrUnknownKeyID, keyID)
	}
	info := "sparkve-subkey-v1:" + cleanPurpose + ":" + keyID
	subkey, err := hkdf.Key(sha256.New, master[:], nil, info, keySizeBytes)
	if err != nil {
		return nil, "", err
	}
	return subkey, keyID, nil
}

func deriveSubkey(master [keySizeBytes]byte, keyID string) ([]byte, error) {
	info := hkdfInfoBase + keyID
	return hkdf.Key(sha256.New, master[:], nil, info, keySizeBytes)
}

func buildAAD(keyID string, extraAAD []byte) []byte {
	prefix := []byte(Algorithm + "|" + keyID + "|")
	out := make([]byte, 0, len(prefix)+len(extraAAD))
	out = append(out, prefix...)
	out = append(out, extraAAD...)
	return out
}

// Encrypt seals plaintext using the active KEK via HKDF-derived AES-256-GCM.
func (kr *Keyring) Encrypt(plaintext []byte) (Envelope, error) {
	return kr.EncryptWithAAD(plaintext, nil)
}

// EncryptWithAAD seals plaintext binding key_id, algorithm, and caller AAD into the GCM tag.
func (kr *Keyring) EncryptWithAAD(plaintext, extraAAD []byte) (Envelope, error) {
	if kr == nil {
		return Envelope{}, ErrKeyMissing
	}
	kr.mu.RLock()
	keyID := kr.activeKeyID
	master, ok := kr.keys[keyID]
	kr.mu.RUnlock()
	if !ok {
		return Envelope{}, fmt.Errorf("%w: %s", ErrUnknownKeyID, keyID)
	}
	subkey, err := deriveSubkey(master, keyID)
	if err != nil {
		return Envelope{}, err
	}
	defer clear(subkey)

	block, err := aes.NewCipher(subkey)
	if err != nil {
		return Envelope{}, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return Envelope{}, err
	}
	nonce := make([]byte, nonceBytes)
	if _, err := rand.Read(nonce); err != nil {
		return Envelope{}, err
	}
	ciphertext := aead.Seal(nil, nonce, plaintext, buildAAD(keyID, extraAAD))
	return Envelope{
		KeyID:      keyID,
		Algorithm:  Algorithm,
		Nonce:      nonce,
		Ciphertext: ciphertext,
	}, nil
}

// Decrypt authenticates and decrypts env using the KEK identified by env.KeyID.
func (kr *Keyring) Decrypt(env Envelope) ([]byte, error) {
	return kr.DecryptWithAAD(env, nil)
}

// DecryptWithAAD authenticates and decrypts env with caller-supplied AAD matching EncryptWithAAD.
func (kr *Keyring) DecryptWithAAD(env Envelope, extraAAD []byte) ([]byte, error) {
	if kr == nil {
		return nil, ErrKeyMissing
	}
	if env.Algorithm != Algorithm || !validKeyID(env.KeyID) || len(env.Nonce) != nonceBytes || len(env.Ciphertext) < 16 {
		return nil, ErrInvalidEnvelope
	}
	kr.mu.RLock()
	master, ok := kr.keys[env.KeyID]
	kr.mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrUnknownKeyID, env.KeyID)
	}
	subkey, err := deriveSubkey(master, env.KeyID)
	if err != nil {
		return nil, err
	}
	defer clear(subkey)

	block, err := aes.NewCipher(subkey)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return aead.Open(nil, env.Nonce, env.Ciphertext, buildAAD(env.KeyID, extraAAD))
}
