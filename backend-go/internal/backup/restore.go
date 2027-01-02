// Package backup — checksum-verified restore gate and RPO/RTO evaluator (BKP-03).
package backup

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"time"
)

// VerifiedRestoreResult carries decrypted plaintext bytes only after SHA-256 and GCM authentication succeed.
type VerifiedRestoreResult struct {
	Plaintext        []byte
	SHA256Hex        string // Plaintext SHA-256 hex digest (retained for backward compatibility).
	PlaintextSHA256  string
	CiphertextSHA256 string
	VerifiedAt       time.Time
	BytesRestored    int
}

func decodeSHA256Hex(expectedHex, label string) ([]byte, error) {
	if len(expectedHex) != 64 {
		return nil, errors.New(label + " must be a 64-character hex digest")
	}
	expectedBytes, err := hex.DecodeString(expectedHex)
	if err != nil || len(expectedBytes) != sha256.Size {
		return nil, errors.New(label + " must be valid hexadecimal")
	}
	return expectedBytes, nil
}

func verifySHA256Digest(data []byte, expectedHex, label string) (string, error) {
	expectedBytes, err := decodeSHA256Hex(expectedHex, label)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	if subtle.ConstantTimeCompare(sum[:], expectedBytes) != 1 {
		return "", errors.New("restore " + label + " mismatch; aborting restore")
	}
	return hex.EncodeToString(sum[:]), nil
}

// VerifyAndUnsealRestore decrypts an SPKVBKP1 archive, verifies expectedPlaintextSHA256 against
// SHA-256(plaintext) in constant time, and fails closed on mismatch.
func VerifyAndUnsealRestore(envelope []byte, key []byte, aad []byte, expectedPlaintextSHA256 string) (VerifiedRestoreResult, error) {
	if _, err := decodeSHA256Hex(expectedPlaintextSHA256, "plaintext SHA-256"); err != nil {
		return VerifiedRestoreResult{}, err
	}
	plain, err := DecryptEnvelope(key, envelope, aad)
	if err != nil {
		return VerifiedRestoreResult{}, err
	}
	plainHex, err := verifySHA256Digest(plain, expectedPlaintextSHA256, "plaintext SHA-256")
	if err != nil {
		return VerifiedRestoreResult{}, err
	}
	cipherSum := sha256.Sum256(envelope)
	return VerifiedRestoreResult{
		Plaintext:        plain,
		SHA256Hex:        plainHex,
		PlaintextSHA256:  plainHex,
		CiphertextSHA256: hex.EncodeToString(cipherSum[:]),
		VerifiedAt:       time.Now().UTC(),
		BytesRestored:    len(plain),
	}, nil
}

// VerifyAndUnsealRestoreEnvelope verifies expectedCiphertextSHA256 against SHA-256(envelope)
// before decrypting the SPKVBKP1 archive, failing closed on any digest or GCM mismatch.
func VerifyAndUnsealRestoreEnvelope(envelope []byte, key []byte, aad []byte, expectedCiphertextSHA256 string) (VerifiedRestoreResult, error) {
	cipherHex, err := verifySHA256Digest(envelope, expectedCiphertextSHA256, "ciphertext SHA-256")
	if err != nil {
		return VerifiedRestoreResult{}, err
	}
	plain, err := DecryptEnvelope(key, envelope, aad)
	if err != nil {
		return VerifiedRestoreResult{}, err
	}
	plainSum := sha256.Sum256(plain)
	plainHex := hex.EncodeToString(plainSum[:])
	return VerifiedRestoreResult{
		Plaintext:        plain,
		SHA256Hex:        plainHex,
		PlaintextSHA256:  plainHex,
		CiphertextSHA256: cipherHex,
		VerifiedAt:       time.Now().UTC(),
		BytesRestored:    len(plain),
	}, nil
}

// VerifyAndUnsealRestoreWithDigests verifies both the sealed envelope digest (prior to decryption)
// and the decrypted plaintext digest in constant time, failing closed on any mismatch.
func VerifyAndUnsealRestoreWithDigests(envelope []byte, key []byte, aad []byte, expectedCiphertextSHA256, expectedPlaintextSHA256 string) (VerifiedRestoreResult, error) {
	cipherHex, err := verifySHA256Digest(envelope, expectedCiphertextSHA256, "ciphertext SHA-256")
	if err != nil {
		return VerifiedRestoreResult{}, err
	}
	if _, err := decodeSHA256Hex(expectedPlaintextSHA256, "plaintext SHA-256"); err != nil {
		return VerifiedRestoreResult{}, err
	}
	plain, err := DecryptEnvelope(key, envelope, aad)
	if err != nil {
		return VerifiedRestoreResult{}, err
	}
	plainHex, err := verifySHA256Digest(plain, expectedPlaintextSHA256, "plaintext SHA-256")
	if err != nil {
		return VerifiedRestoreResult{}, err
	}
	return VerifiedRestoreResult{
		Plaintext:        plain,
		SHA256Hex:        plainHex,
		PlaintextSHA256:  plainHex,
		CiphertextSHA256: cipherHex,
		VerifiedAt:       time.Now().UTC(),
		BytesRestored:    len(plain),
	}, nil
}

// RPOCheck evaluates whether the newest verified backup meets a target Recovery Point Objective.
func RPOCheck(lastVerified time.Time, now time.Time, targetRPO time.Duration) (compliant bool, ageSeconds int64) {
	if lastVerified.IsZero() || targetRPO <= 0 {
		return false, -1
	}
	age := now.UTC().Sub(lastVerified.UTC())
	if age < 0 {
		age = 0
	}
	return age <= targetRPO, int64(age.Seconds())
}
