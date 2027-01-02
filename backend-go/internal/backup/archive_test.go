package backup

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"testing"
	"time"
)

func TestEncryptDecryptAndTamperDetection(t *testing.T) {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	plain := []byte("vm-disk-chunk-payload-verified")
	aad := []byte("vm-101:snap-1")

	env, sum, err := EncryptEnvelope(key, plain, aad)
	if err != nil || len(sum) != 64 {
		t.Fatalf("EncryptEnvelope failed: err=%v sum=%q", err, sum)
	}
	wantCipher := sha256.Sum256(env)
	if sum != hex.EncodeToString(wantCipher[:]) {
		t.Fatalf("EncryptEnvelope digest must equal SHA-256(envelope)")
	}
	enc, err := EncryptEnvelopeWithDigests(key, plain, aad)
	if err != nil {
		t.Fatalf("EncryptEnvelopeWithDigests failed: %v", err)
	}
	wantPlain := sha256.Sum256(plain)
	if enc.PlaintextSHA256 != hex.EncodeToString(wantPlain[:]) {
		t.Fatalf("unexpected PlaintextSHA256: %q", enc.PlaintextSHA256)
	}
	wantEncCipher := sha256.Sum256(enc.Envelope)
	if enc.CiphertextSHA256 != hex.EncodeToString(wantEncCipher[:]) {
		t.Fatalf("unexpected CiphertextSHA256: %q", enc.CiphertextSHA256)
	}
	if enc.CiphertextSHA256 == enc.PlaintextSHA256 {
		t.Fatalf("expected distinct ciphertext and plaintext digests")
	}
	got, err := DecryptEnvelope(key, env, aad)
	if err != nil || !bytes.Equal(got, plain) {
		t.Fatalf("DecryptEnvelope mismatch: err=%v got=%q", err, got)
	}
	if _, err := DecryptEnvelope(key, env, []byte("wrong-aad")); !errors.Is(err, ErrCorruptArchive) {
		t.Fatalf("expected ErrCorruptArchive on wrong AAD, got %v", err)
	}
	env[len(env)-1] ^= 0xFF
	if _, err := DecryptEnvelope(key, env, aad); !errors.Is(err, ErrCorruptArchive) {
		t.Fatalf("expected ErrCorruptArchive on tampered byte, got %v", err)
	}
}

func TestSelectGFSRetention(t *testing.T) {
	base := time.Date(2027, 1, 15, 12, 0, 0, 0, time.UTC)
	items := make([]ArchiveMeta, 0, 10)
	for i := range 10 {
		items = append(items, ArchiveMeta{
			ID:        string(rune('a' + i)),
			CreatedAt: base.AddDate(0, 0, -i),
		})
	}
	keep, prune := SelectGFS(items, GFSPolicy{KeepDaily: 3, KeepWeekly: 2, KeepMonthly: 1})
	if len(keep) == 0 || len(prune) == 0 || len(keep)+len(prune) != 10 {
		t.Fatalf("unexpected GFS split: keep=%d prune=%d", len(keep), len(prune))
	}
}

func TestSelectGFSISOWeekBoundary(t *testing.T) {
	// 2024-12-31 (Tue) and 2025-01-01 (Wed) share ISO week 2025-W01; 2024-12-29 (Sun) is 2024-W52.
	items := []ArchiveMeta{
		{ID: "jan1-2025", CreatedAt: time.Date(2025, 1, 1, 12, 0, 0, 0, time.UTC)},
		{ID: "dec31-2024", CreatedAt: time.Date(2024, 12, 31, 12, 0, 0, 0, time.UTC)},
		{ID: "dec29-2024", CreatedAt: time.Date(2024, 12, 29, 12, 0, 0, 0, time.UTC)},
	}
	keep, prune := SelectGFS(items, GFSPolicy{KeepDaily: 0, KeepWeekly: 2, KeepMonthly: 0})
	if len(keep) != 2 || keep[0].ID != "jan1-2025" || keep[1].ID != "dec29-2024" {
		t.Fatalf("expected [jan1-2025 dec29-2024] kept across 2024/2025 ISO-week boundary, got %+v", keep)
	}
	if len(prune) != 1 || prune[0].ID != "dec31-2024" {
		t.Fatalf("expected [dec31-2024] pruned as same ISO week 2025-W01, got %+v", prune)
	}

	// 2026-12-31 (Thu) and 2027-01-01 (Fri) share ISO week 2026-W53; 2026-12-27 (Sun) is 2026-W52.
	items2 := []ArchiveMeta{
		{ID: "jan1-2027", CreatedAt: time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)},
		{ID: "dec31-2026", CreatedAt: time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)},
		{ID: "dec27-2026", CreatedAt: time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)},
	}
	keep2, prune2 := SelectGFS(items2, GFSPolicy{KeepDaily: 0, KeepWeekly: 2, KeepMonthly: 0})
	if len(keep2) != 2 || keep2[0].ID != "jan1-2027" || keep2[1].ID != "dec27-2026" {
		t.Fatalf("expected [jan1-2027 dec27-2026] kept across 2026/2027 ISO-week boundary, got %+v", keep2)
	}
	if len(prune2) != 1 || prune2[0].ID != "dec31-2026" {
		t.Fatalf("expected [dec31-2026] pruned as same ISO week 2026-W53, got %+v", prune2)
	}
}
