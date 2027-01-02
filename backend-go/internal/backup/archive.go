// Package backup provides AES-256-GCM authenticated archive envelopes, SHA-256 verification,
// and Grandfather-Father-Son (GFS) retention selection for SparkVE backups.
package backup

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"sort"
	"time"
)

const (
	magicHeader = "SPKVBKP1"
	keySize     = 32
	nonceSize   = 12
)

// ErrInvalidKey is returned when the AES-256 key length is not 32 bytes.
var ErrInvalidKey = errors.New("backup encryption key must be exactly 32 bytes")

// ErrCorruptArchive is returned when magic header, length, or GCM tag verification fails.
var ErrCorruptArchive = errors.New("backup archive integrity verification failed")

// EnvelopeResult carries an authenticated backup envelope together with distinct
// SHA-256 hex digests for the sealed envelope bytes and the original plaintext.
type EnvelopeResult struct {
	Envelope         []byte
	CiphertextSHA256 string
	PlaintextSHA256  string
}

// EncryptEnvelope seals plaintext using AES-256-GCM with header AAD and returns the sealed envelope
// bytes plus the envelope (ciphertext) SHA-256 hex digest. Use EncryptEnvelopeWithDigests when both
// ciphertext and plaintext SHA-256 digests are needed.
func EncryptEnvelope(key, plaintext, aad []byte) ([]byte, string, error) {
	res, err := EncryptEnvelopeWithDigests(key, plaintext, aad)
	if err != nil {
		return nil, "", err
	}
	return res.Envelope, res.CiphertextSHA256, nil
}

// EncryptEnvelopeWithDigests seals plaintext using AES-256-GCM with header AAD and returns
// explicit SHA-256 hex digests for both the sealed envelope (ciphertext) and the plaintext.
func EncryptEnvelopeWithDigests(key, plaintext, aad []byte) (EnvelopeResult, error) {
	if len(key) != keySize {
		return EnvelopeResult{}, ErrInvalidKey
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return EnvelopeResult{}, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return EnvelopeResult{}, err
	}
	nonce := make([]byte, nonceSize)
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return EnvelopeResult{}, err
	}
	out := make([]byte, 0, len(magicHeader)+nonceSize+len(plaintext)+gcm.Overhead())
	out = append(out, magicHeader...)
	out = append(out, nonce...)
	fullAAD := make([]byte, 0, len(magicHeader)+len(aad))
	fullAAD = append(fullAAD, magicHeader...)
	fullAAD = append(fullAAD, aad...)
	out = gcm.Seal(out, nonce, plaintext, fullAAD)

	cipherSum := sha256.Sum256(out)
	plainSum := sha256.Sum256(plaintext)
	return EnvelopeResult{
		Envelope:         out,
		CiphertextSHA256: hex.EncodeToString(cipherSum[:]),
		PlaintextSHA256:  hex.EncodeToString(plainSum[:]),
	}, nil
}

// DecryptEnvelope verifies magic header, GCM authentication tag, and AAD before returning plaintext.
func DecryptEnvelope(key, envelope, aad []byte) ([]byte, error) {
	if len(key) != keySize {
		return nil, ErrInvalidKey
	}
	minLen := len(magicHeader) + nonceSize + 16
	if len(envelope) < minLen || !bytes.Equal(envelope[:len(magicHeader)], []byte(magicHeader)) {
		return nil, ErrCorruptArchive
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := envelope[len(magicHeader) : len(magicHeader)+nonceSize]
	ciphertext := envelope[len(magicHeader)+nonceSize:]
	fullAAD := make([]byte, 0, len(magicHeader)+len(aad))
	fullAAD = append(fullAAD, magicHeader...)
	fullAAD = append(fullAAD, aad...)
	plaintext, err := gcm.Open(nil, nonce, ciphertext, fullAAD)
	if err != nil {
		return nil, ErrCorruptArchive
	}
	return plaintext, nil
}

// ArchiveMeta represents one immutable backup entry evaluated for GFS retention.
type ArchiveMeta struct {
	ID        string
	CreatedAt time.Time
}

// GFSPolicy specifies how many daily, weekly, and monthly restore points to keep.
type GFSPolicy struct {
	KeepDaily   int
	KeepWeekly  int
	KeepMonthly int
}

// SelectGFS splits archives into retained and prunable sets deterministically (newest wins per bucket).
func SelectGFS(items []ArchiveMeta, policy GFSPolicy) (keep, prune []ArchiveMeta) {
	sorted := make([]ArchiveMeta, len(items))
	copy(sorted, items)
	sort.Slice(sorted, func(i, j int) bool {
		return sorted[i].CreatedAt.After(sorted[j].CreatedAt)
	})
	dailySeen := map[string]bool{}
	weeklySeen := map[string]bool{}
	monthlySeen := map[string]bool{}

	for _, a := range sorted {
		t := a.CreatedAt.UTC()
		dKey := t.Format("2006-01-02")
		yr, wk := t.ISOWeek()
		wKey := fmt.Sprintf("%04d-W%02d", yr, wk)
		mKey := t.Format("2006-01")

		retain := false
		if !dailySeen[dKey] && len(dailySeen) < policy.KeepDaily {
			dailySeen[dKey] = true
			retain = true
		}
		if !weeklySeen[wKey] && len(weeklySeen) < policy.KeepWeekly {
			weeklySeen[wKey] = true
			retain = true
		}
		if !monthlySeen[mKey] && len(monthlySeen) < policy.KeepMonthly {
			monthlySeen[mKey] = true
			retain = true
		}
		if retain {
			keep = append(keep, a)
		} else {
			prune = append(prune, a)
		}
	}
	return keep, prune
}
