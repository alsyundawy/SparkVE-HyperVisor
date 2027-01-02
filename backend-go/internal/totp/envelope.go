// Package totp — AES-256-GCM envelope encryption for TOTP secrets persisted at rest.
package totp

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"io"
	"strings"
)

const envelopePrefix = "enc:v1:"

// SecretEnvelope seals and opens TOTP base32 secrets for at-rest storage.
type SecretEnvelope interface {
	Seal(plaintext string) (string, error)
	Open(ciphertext string) (string, error)
}

// AESGCMEnvelope implements SecretEnvelope using AES-256-GCM with random 96-bit nonces.
type AESGCMEnvelope struct {
	aead cipher.AEAD
}

// NewAESGCMEnvelope constructs an AES-256-GCM envelope from a 32-byte key.
func NewAESGCMEnvelope(key []byte) (*AESGCMEnvelope, error) {
	if len(key) != 32 {
		return nil, errors.New("TOTP envelope key must be exactly 32 bytes")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &AESGCMEnvelope{aead: aead}, nil
}

// Seal encrypts plaintext into a versioned base64 AES-256-GCM envelope string.
func (e *AESGCMEnvelope) Seal(plaintext string) (string, error) {
	if plaintext == "" {
		return "", nil
	}
	if e == nil || e.aead == nil {
		return "", errors.New("TOTP envelope not initialized")
	}
	nonce := make([]byte, e.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	sealed := e.aead.Seal(nonce, nonce, []byte(plaintext), nil)
	return envelopePrefix + base64.RawStdEncoding.EncodeToString(sealed), nil
}

// Open decrypts a versioned AES-256-GCM envelope string produced by Seal.
func (e *AESGCMEnvelope) Open(ciphertext string) (string, error) {
	if ciphertext == "" {
		return "", nil
	}
	if e == nil || e.aead == nil {
		return "", errors.New("TOTP envelope not initialized")
	}
	rawEnc, ok := strings.CutPrefix(ciphertext, envelopePrefix)
	if !ok {
		return "", errors.New("invalid TOTP envelope prefix")
	}
	raw, err := base64.RawStdEncoding.DecodeString(rawEnc)
	if err != nil {
		return "", errors.New("invalid TOTP envelope encoding")
	}
	nonceSize := e.aead.NonceSize()
	if len(raw) < nonceSize {
		return "", errors.New("truncated TOTP envelope payload")
	}
	plaintext, err := e.aead.Open(nil, raw[:nonceSize], raw[nonceSize:], nil)
	if err != nil {
		return "", errors.New("TOTP envelope authentication failed")
	}
	return string(plaintext), nil
}
