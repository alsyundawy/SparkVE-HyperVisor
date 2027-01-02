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

// stubCodec is a deterministic test-only framing codec verifying SPKVBKP2 ChunkCodec wiring
// and decompression maxLen enforcement without external dependencies.
type stubCodec struct {
	name Compression
}

func (s stubCodec) Name() Compression { return s.name }

func (s stubCodec) Compress(src []byte) ([]byte, error) {
	out := make([]byte, 0, len(src)+1)
	out = append(out, 0x5A)
	out = append(out, src...)
	return out, nil
}

func (s stubCodec) Decompress(src []byte, maxLen int) ([]byte, error) {
	if len(src) < 1 || src[0] != 0x5A {
		return nil, errors.New("bad stub codec frame")
	}
	out := src[1:]
	if len(out) > maxLen {
		return nil, errors.New("decompressed chunk exceeds maxLen")
	}
	return append([]byte(nil), out...), nil
}

func TestEnvelopeV2MultiChunkAndCompatibility(t *testing.T) {
	key := make([]byte, keySize)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	plain := bytes.Repeat([]byte("sparkve-chunk-data-"), 700) // ~13.3 KiB -> 4 chunks at 4 KiB
	aad := []byte("vm-202:full")
	ts := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)

	env, res, err := EncryptEnvelopeV2(key, plain, aad, EnvelopeV2Options{
		Compression: CompressionNone,
		ChunkSize:   MinChunkSize,
		CreatedAt:   ts,
		SourceID:    "bkp-202",
		VMID:        202,
		Protected:   true,
	})
	if err != nil {
		t.Fatalf("EncryptEnvelopeV2 failed: %v", err)
	}
	if res.Header.Magic != MagicV2 || res.Header.Version != FormatVersionV2 || res.Header.Compression != CompressionNone {
		t.Fatalf("unexpected v2 header: %+v", res.Header)
	}
	if res.ChunkCount != 4 || res.PlainBytes != int64(len(plain)) {
		t.Fatalf("unexpected chunk/byte counts: %+v", res)
	}
	wantPlain := sha256.Sum256(plain)
	wantCipher := sha256.Sum256(env)
	if res.PlaintextSHA256 != hex.EncodeToString(wantPlain[:]) || res.CiphertextSHA256 != hex.EncodeToString(wantCipher[:]) {
		t.Fatalf("digest mismatch: %+v", res)
	}

	hdr, err := ReadEnvelopeV2Header(bytes.NewReader(env))
	if err != nil || hdr.VMID != 202 || !hdr.Protected || hdr.SourceID != "bkp-202" {
		t.Fatalf("ReadEnvelopeV2Header failed: err=%v hdr=%+v", err, hdr)
	}

	got, decRes, err := DecryptEnvelopeV2(key, env, aad, nil)
	if err != nil || !bytes.Equal(got, plain) || decRes.PlaintextSHA256 != res.PlaintextSHA256 || decRes.CiphertextSHA256 != res.CiphertextSHA256 {
		t.Fatalf("DecryptEnvelopeV2 failed: err=%v decRes=%+v", err, decRes)
	}

	// OpenEnvelopeAny must accept both SPKVBKP2 and legacy SPKVBKP1 envelopes.
	anyV2, magic2, err := OpenEnvelopeAny(key, env, aad, nil)
	if err != nil || magic2 != MagicV2 || !bytes.Equal(anyV2, plain) {
		t.Fatalf("OpenEnvelopeAny v2 failed: err=%v magic=%q", err, magic2)
	}
	envV1, _, err := EncryptEnvelope(key, plain, aad)
	if err != nil {
		t.Fatalf("EncryptEnvelope v1 failed: %v", err)
	}
	anyV1, magic1, err := OpenEnvelopeAny(key, envV1, aad, nil)
	if err != nil || magic1 != MagicV1 || !bytes.Equal(anyV1, plain) {
		t.Fatalf("OpenEnvelopeAny v1 failed: err=%v magic=%q", err, magic1)
	}
}

func TestEnvelopeV2EmptyTamperTruncationAndTrailingBytes(t *testing.T) {
	key := make([]byte, keySize)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	aad := []byte("vm-empty")
	env, res, err := EncryptEnvelopeV2(key, nil, aad, EnvelopeV2Options{ChunkSize: MinChunkSize})
	if err != nil || res.ChunkCount != 0 || res.PlainBytes != 0 {
		t.Fatalf("empty v2 encode failed: err=%v res=%+v", err, res)
	}
	got, _, err := DecryptEnvelopeV2(key, env, aad, nil)
	if err != nil || len(got) != 0 {
		t.Fatalf("empty v2 decode failed: err=%v len=%d", err, len(got))
	}

	// Wrong AAD must fail closed.
	if _, _, err := DecryptEnvelopeV2(key, env, []byte("wrong-aad"), nil); !errors.Is(err, ErrCorruptArchive) {
		t.Fatalf("expected ErrCorruptArchive for wrong AAD, got %v", err)
	}
	// Truncation must fail closed.
	if _, _, err := DecryptEnvelopeV2(key, env[:len(env)-3], aad, nil); !errors.Is(err, ErrChunkSequence) {
		t.Fatalf("expected ErrChunkSequence for truncated stream, got %v", err)
	}
	// Trailing garbage must fail closed.
	withGarbage := append(append([]byte(nil), env...), 0x00)
	if _, _, err := DecryptEnvelopeV2(key, withGarbage, aad, nil); !errors.Is(err, ErrCorruptArchive) {
		t.Fatalf("expected ErrCorruptArchive for trailing garbage, got %v", err)
	}
	// Tampered byte must fail closed.
	tampered := append([]byte(nil), env...)
	tampered[len(tampered)-1] ^= 0xFF
	if _, _, err := DecryptEnvelopeV2(key, tampered, aad, nil); !errors.Is(err, ErrCorruptArchive) {
		t.Fatalf("expected ErrCorruptArchive for tampered stream, got %v", err)
	}
}

func TestEnvelopeV2CompressionCodecs(t *testing.T) {
	key := make([]byte, keySize)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	plain := []byte("zstd-and-lz4-metadata-roundtrip")
	aad := []byte("vm-303")

	for _, comp := range []Compression{CompressionZstd, CompressionLZ4} {
		// Encoding without codec must fail closed.
		if _, _, err := EncryptEnvelopeV2(key, plain, aad, EnvelopeV2Options{
			Compression: comp,
			ChunkSize:   MinChunkSize,
		}); !errors.Is(err, ErrCodecUnavailable) {
			t.Fatalf("expected ErrCodecUnavailable for %s without codec, got %v", comp, err)
		}
		env, res, err := EncryptEnvelopeV2(key, plain, aad, EnvelopeV2Options{
			Compression: comp,
			ChunkSize:   MinChunkSize,
			Codec:       stubCodec{name: comp},
		})
		if err != nil || res.Header.Compression != comp {
			t.Fatalf("encode %s failed: err=%v hdr=%+v", comp, err, res.Header)
		}
		// Header inspection succeeds without codec or key.
		hdr, err := ReadEnvelopeV2Header(bytes.NewReader(env))
		if err != nil || hdr.Compression != comp {
			t.Fatalf("header read %s failed: err=%v hdr=%+v", comp, err, hdr)
		}
		// Decoding without codec must fail closed.
		if _, _, err := DecryptEnvelopeV2(key, env, aad, nil); !errors.Is(err, ErrCodecUnavailable) {
			t.Fatalf("expected ErrCodecUnavailable decoding %s without codec, got %v", comp, err)
		}
		got, _, err := DecryptEnvelopeV2(key, env, aad, stubCodec{name: comp})
		if err != nil || !bytes.Equal(got, plain) {
			t.Fatalf("decode %s failed: err=%v got=%q", comp, err, got)
		}
	}

	if _, _, err := EncryptEnvelopeV2(key, plain, aad, EnvelopeV2Options{
		Compression: Compression("gzip"),
		ChunkSize:   MinChunkSize,
	}); !errors.Is(err, ErrUnsupportedCompression) {
		t.Fatalf("expected ErrUnsupportedCompression for gzip, got %v", err)
	}
	if _, _, err := EncryptEnvelopeV2(key, plain, aad, EnvelopeV2Options{
		Compression: CompressionNone,
		ChunkSize:   512,
	}); !errors.Is(err, ErrInvalidChunkSize) {
		t.Fatalf("expected ErrInvalidChunkSize for 512B chunk, got %v", err)
	}
}
