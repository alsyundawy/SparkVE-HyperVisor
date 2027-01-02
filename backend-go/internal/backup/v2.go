// Package backup — SPKVBKP2 streaming chunked AES-256-GCM archive envelope with
// compression metadata (zstd | lz4 | none) and full SPKVBKP1 read compatibility.
package backup

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"math"
	"strings"
	"time"
)

const (
	// MagicV1 identifies the legacy single-frame SPKVBKP1 archive envelope.
	MagicV1 = magicHeader
	// MagicV2 identifies the streaming chunked SPKVBKP2 archive envelope.
	MagicV2 = "SPKVBKP2"
	// FormatVersionV2 is the wire format version embedded in SPKVBKP2 headers.
	FormatVersionV2 uint16 = 2

	// DefaultChunkSize is the default plaintext chunk size (4 MiB) for SPKVBKP2 streams.
	DefaultChunkSize = 4 * 1024 * 1024
	// MinChunkSize is the smallest permitted SPKVBKP2 plaintext chunk size (4 KiB).
	MinChunkSize = 4 * 1024
	// MaxChunkSize is the largest permitted SPKVBKP2 plaintext chunk size (64 MiB).
	MaxChunkSize = 64 * 1024 * 1024

	// MaxV2HeaderBytes bounds the JSON header and trailer size to prevent unbounded allocation.
	MaxV2HeaderBytes = 64 * 1024
	// MaxV2Chunks bounds the number of data chunks permitted in a single SPKVBKP2 stream.
	MaxV2Chunks uint32 = 1 << 20

	v2BaseNonceSize      = 8
	v2FrameData     byte = 0x01
	v2FrameTrailer  byte = 0x02
)

// Compression identifies the chunk compression algorithm declared in an SPKVBKP2 header.
type Compression string

// Supported SPKVBKP2 compression codecs.
const (
	CompressionNone Compression = "none"
	CompressionZstd Compression = "zstd"
	CompressionLZ4  Compression = "lz4"
)

var (
	// ErrUnsupportedCompression is returned when a codec outside zstd|lz4|none is requested.
	ErrUnsupportedCompression = errors.New("unsupported backup compression codec; allowed: zstd, lz4, none")
	// ErrInvalidChunkSize is returned when ChunkSize is outside [MinChunkSize, MaxChunkSize].
	ErrInvalidChunkSize = errors.New("backup chunk size out of bounds")
	// ErrChunkSequence is returned on out-of-order, missing, duplicate, or truncated SPKVBKP2 frames.
	ErrChunkSequence = errors.New("backup chunk sequence or truncation check failed")
	// ErrCodecUnavailable is returned when zstd/lz4 stream encoding or decoding is requested without a ChunkCodec.
	ErrCodecUnavailable = errors.New("compression codec handler required for zstd/lz4 stream data")
)

// ChunkCodec provides optional per-chunk compression/decompression for zstd or lz4
// without introducing external module or cgo dependencies into internal/backup.
type ChunkCodec interface {
	Name() Compression
	Compress(src []byte) ([]byte, error)
	Decompress(src []byte, maxLen int) ([]byte, error)
}

// EnvelopeV2Header stores authenticated stream metadata preceding SPKVBKP2 chunks.
type EnvelopeV2Header struct {
	Magic       string      `json:"magic"`
	Version     uint16      `json:"version"`
	Compression Compression `json:"compression"`
	ChunkSize   int         `json:"chunkSize"`
	PlainSize   int64       `json:"plainSize,omitempty"`
	CreatedAt   time.Time   `json:"createdAt"`
	SourceID    string      `json:"sourceId,omitempty"`
	VMID        int         `json:"vmid,omitempty"`
	Protected   bool        `json:"protected,omitempty"`
}

// EnvelopeV2Trailer stores the authenticated end-of-stream integrity manifest.
type EnvelopeV2Trailer struct {
	ChunkCount      uint32 `json:"chunkCount"`
	PlainBytes      int64  `json:"plainBytes"`
	CompressedBytes int64  `json:"compressedBytes"`
	PlaintextSHA256 string `json:"plaintextSha256"`
}

// EnvelopeV2Options configures SPKVBKP2 envelope encoding.
type EnvelopeV2Options struct {
	Compression Compression
	ChunkSize   int
	PlainSize   int64
	CreatedAt   time.Time
	SourceID    string
	VMID        int
	Protected   bool
	Codec       ChunkCodec
}

// EnvelopeV2Result reports stream header metadata, byte counts, and distinct SHA-256 digests.
type EnvelopeV2Result struct {
	Header           EnvelopeV2Header `json:"header"`
	ChunkCount       uint32           `json:"chunkCount"`
	PlainBytes       int64            `json:"plainBytes"`
	CompressedBytes  int64            `json:"compressedBytes"`
	EnvelopeBytes    int64            `json:"envelopeBytes"`
	PlaintextSHA256  string           `json:"plaintextSha256"`
	CiphertextSHA256 string           `json:"ciphertextSha256"`
}

// ParseCompression validates and normalizes an SPKVBKP2 compression codec name.
func ParseCompression(raw string) (Compression, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case string(CompressionNone):
		return CompressionNone, nil
	case string(CompressionZstd):
		return CompressionZstd, nil
	case string(CompressionLZ4):
		return CompressionLZ4, nil
	default:
		return "", ErrUnsupportedCompression
	}
}

func validateV2Header(hdr EnvelopeV2Header) (EnvelopeV2Header, error) {
	if hdr.Magic != MagicV2 || hdr.Version != FormatVersionV2 {
		return EnvelopeV2Header{}, ErrCorruptArchive
	}
	comp, err := ParseCompression(string(hdr.Compression))
	if err != nil {
		return EnvelopeV2Header{}, err
	}
	hdr.Compression = comp
	if hdr.ChunkSize < MinChunkSize || hdr.ChunkSize > MaxChunkSize {
		return EnvelopeV2Header{}, ErrInvalidChunkSize
	}
	if hdr.PlainSize < 0 {
		return EnvelopeV2Header{}, ErrCorruptArchive
	}
	return hdr, nil
}

func v2MaxPayloadLen(chunkSize int, comp Compression) int {
	if comp == CompressionNone {
		return chunkSize
	}
	// Allow bounded incompressible framing overhead for real zstd/lz4 codecs.
	return chunkSize + chunkSize/16 + 1024
}

func v2ChunkNonce(baseNonce []byte, seq uint32) []byte {
	nonce := make([]byte, nonceSize)
	copy(nonce[:v2BaseNonceSize], baseNonce[:v2BaseNonceSize])
	binary.BigEndian.PutUint32(nonce[v2BaseNonceSize:], seq)
	return nonce
}

func v2StreamBindDigest(headerPrefix, aad []byte) []byte {
	h := sha256.New()
	_, _ = h.Write(headerPrefix)
	var lenBuf [8]byte
	binary.BigEndian.PutUint64(lenBuf[:], uint64(len(aad)))
	_, _ = h.Write(lenBuf[:])
	_, _ = h.Write(aad)
	return h.Sum(nil)
}

func v2FrameAAD(streamBind []byte, frameType byte, seq uint32, isFinal byte) []byte {
	out := make([]byte, 0, len(streamBind)+6)
	out = append(out, streamBind...)
	out = append(out, frameType)
	var seqBuf [4]byte
	binary.BigEndian.PutUint32(seqBuf[:], seq)
	out = append(out, seqBuf[:]...)
	out = append(out, isFinal)
	return out
}

type hashingCountingWriter struct {
	w io.Writer
	h hash.Hash
	n int64
}

func (cw *hashingCountingWriter) Write(p []byte) (int, error) {
	n, err := cw.w.Write(p)
	if n > 0 {
		cw.n += int64(n)
		_, _ = cw.h.Write(p[:n])
	}
	return n, err
}

type hashingCountingReader struct {
	r io.Reader
	h hash.Hash
	n int64
}

func (cr *hashingCountingReader) Read(p []byte) (int, error) {
	n, err := cr.r.Read(p)
	if n > 0 {
		cr.n += int64(n)
		_, _ = cr.h.Write(p[:n])
	}
	return n, err
}

func writeV2Frame(w io.Writer, gcm cipher.AEAD, baseNonce, streamBind []byte, frameType byte, seq uint32, isFinal byte, payload []byte) error {
	nonce := v2ChunkNonce(baseNonce, seq)
	frameAAD := v2FrameAAD(streamBind, frameType, seq, isFinal)
	ciphertext := gcm.Seal(nil, nonce, payload, frameAAD)

	if len(ciphertext) > math.MaxUint32 {
		return errors.New("backup v2 frame exceeds uint32 length limit")
	}
	var hdr [9]byte
	hdr[0] = frameType
	binary.BigEndian.PutUint32(hdr[1:5], seq)
	binary.BigEndian.PutUint32(hdr[5:9], uint32(len(ciphertext))) // #nosec G115 -- guarded by math.MaxUint32 check above
	if _, err := w.Write(hdr[:]); err != nil {
		return err
	}
	_, err := w.Write(ciphertext)
	return err
}

func newV2GCM(key []byte) (cipher.AEAD, error) {
	if len(key) != keySize {
		return nil, ErrInvalidKey
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func readV2HeaderAndNonce(r io.Reader) (EnvelopeV2Header, []byte, []byte, error) {
	var magic [8]byte
	if _, err := io.ReadFull(r, magic[:]); err != nil {
		return EnvelopeV2Header{}, nil, nil, ErrCorruptArchive
	}
	if string(magic[:]) != MagicV2 {
		return EnvelopeV2Header{}, nil, nil, ErrCorruptArchive
	}
	var lenBuf [4]byte
	if _, err := io.ReadFull(r, lenBuf[:]); err != nil {
		return EnvelopeV2Header{}, nil, nil, ErrCorruptArchive
	}
	hdrLen := binary.BigEndian.Uint32(lenBuf[:])
	if hdrLen == 0 || hdrLen > MaxV2HeaderBytes {
		return EnvelopeV2Header{}, nil, nil, ErrCorruptArchive
	}
	hdrJSON := make([]byte, hdrLen)
	if _, err := io.ReadFull(r, hdrJSON); err != nil {
		return EnvelopeV2Header{}, nil, nil, ErrCorruptArchive
	}
	var hdr EnvelopeV2Header
	if err := json.Unmarshal(hdrJSON, &hdr); err != nil {
		return EnvelopeV2Header{}, nil, nil, ErrCorruptArchive
	}
	hdr, err := validateV2Header(hdr)
	if err != nil {
		return EnvelopeV2Header{}, nil, nil, err
	}
	baseNonce := make([]byte, v2BaseNonceSize)
	if _, err := io.ReadFull(r, baseNonce); err != nil {
		return EnvelopeV2Header{}, nil, nil, ErrCorruptArchive
	}
	prefix := make([]byte, 0, len(magic)+len(lenBuf)+len(hdrJSON)+len(baseNonce))
	prefix = append(prefix, magic[:]...)
	prefix = append(prefix, lenBuf[:]...)
	prefix = append(prefix, hdrJSON...)
	prefix = append(prefix, baseNonce...)
	return hdr, baseNonce, prefix, nil
}

// ReadEnvelopeV2Header reads and validates SPKVBKP2 header metadata without requiring
// the encryption key or a compression codec.
func ReadEnvelopeV2Header(src io.Reader) (EnvelopeV2Header, error) {
	hdr, _, _, err := readV2HeaderAndNonce(src)
	return hdr, err
}

// EncodeStreamV2 writes a streaming chunked SPKVBKP2 envelope to dst from plaintext src.
// Each chunk is encrypted with AES-256-GCM using a unique monotonic nonce and sequence-bound AAD.
func EncodeStreamV2(dst io.Writer, src io.Reader, key, aad []byte, opts EnvelopeV2Options) (EnvelopeV2Result, error) {
	if dst == nil || src == nil {
		return EnvelopeV2Result{}, errors.New("backup stream reader and writer are required")
	}
	gcm, err := newV2GCM(key)
	if err != nil {
		return EnvelopeV2Result{}, err
	}
	comp := opts.Compression
	if strings.TrimSpace(string(comp)) == "" {
		comp = CompressionNone
	} else {
		comp, err = ParseCompression(string(comp))
		if err != nil {
			return EnvelopeV2Result{}, err
		}
	}
	if comp != CompressionNone {
		if opts.Codec == nil {
			return EnvelopeV2Result{}, ErrCodecUnavailable
		}
		if opts.Codec.Name() != comp {
			return EnvelopeV2Result{}, fmt.Errorf("backup codec mismatch: header=%s codec=%s", comp, opts.Codec.Name())
		}
	}
	chunkSize := opts.ChunkSize
	if chunkSize == 0 {
		chunkSize = DefaultChunkSize
	}
	if chunkSize < MinChunkSize || chunkSize > MaxChunkSize {
		return EnvelopeV2Result{}, ErrInvalidChunkSize
	}
	if opts.PlainSize < 0 {
		return EnvelopeV2Result{}, ErrCorruptArchive
	}
	createdAt := opts.CreatedAt.UTC()
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}

	hdr := EnvelopeV2Header{
		Magic:       MagicV2,
		Version:     FormatVersionV2,
		Compression: comp,
		ChunkSize:   chunkSize,
		PlainSize:   opts.PlainSize,
		CreatedAt:   createdAt,
		SourceID:    opts.SourceID,
		VMID:        opts.VMID,
		Protected:   opts.Protected,
	}
	hdrJSON, err := json.Marshal(hdr)
	if err != nil {
		return EnvelopeV2Result{}, err
	}
	if len(hdrJSON) > MaxV2HeaderBytes {
		return EnvelopeV2Result{}, errors.New("backup v2 header exceeds maximum permitted size")
	}
	baseNonce := make([]byte, v2BaseNonceSize)
	if _, err := io.ReadFull(rand.Reader, baseNonce); err != nil {
		return EnvelopeV2Result{}, err
	}

	var lenBuf [4]byte
	binary.BigEndian.PutUint32(lenBuf[:], uint32(len(hdrJSON))) // #nosec G115 -- bounded by MaxV2HeaderBytes check above
	prefix := make([]byte, 0, len(MagicV2)+len(lenBuf)+len(hdrJSON)+len(baseNonce))
	prefix = append(prefix, MagicV2...)
	prefix = append(prefix, lenBuf[:]...)
	prefix = append(prefix, hdrJSON...)
	prefix = append(prefix, baseNonce...)

	cw := &hashingCountingWriter{w: dst, h: sha256.New()}
	if _, err := cw.Write(prefix); err != nil {
		return EnvelopeV2Result{}, err
	}
	streamBind := v2StreamBindDigest(prefix, aad)

	plainHasher := sha256.New()
	buf := make([]byte, chunkSize)
	var seq uint32
	var plainBytes int64
	var compressedBytes int64
	maxPayload := v2MaxPayloadLen(chunkSize, comp)

	for {
		n, rerr := io.ReadFull(src, buf)
		if rerr == io.EOF {
			break
		}
		if rerr != nil && !errors.Is(rerr, io.ErrUnexpectedEOF) {
			return EnvelopeV2Result{}, rerr
		}
		if seq >= MaxV2Chunks {
			return EnvelopeV2Result{}, ErrChunkSequence
		}
		plainChunk := buf[:n]
		_, _ = plainHasher.Write(plainChunk)
		plainBytes += int64(n)

		payload := plainChunk
		if comp != CompressionNone {
			payload, err = opts.Codec.Compress(plainChunk)
			if err != nil {
				return EnvelopeV2Result{}, err
			}
			if len(payload) > maxPayload {
				return EnvelopeV2Result{}, fmt.Errorf("compressed chunk exceeds maximum frame size (%d > %d)", len(payload), maxPayload)
			}
		}
		compressedBytes += int64(len(payload))
		if err := writeV2Frame(cw, gcm, baseNonce, streamBind, v2FrameData, seq, 0x00, payload); err != nil {
			return EnvelopeV2Result{}, err
		}
		seq++
		if errors.Is(rerr, io.ErrUnexpectedEOF) {
			break
		}
	}

	plainHex := hex.EncodeToString(plainHasher.Sum(nil))
	trailer := EnvelopeV2Trailer{
		ChunkCount:      seq,
		PlainBytes:      plainBytes,
		CompressedBytes: compressedBytes,
		PlaintextSHA256: plainHex,
	}
	trailerJSON, err := json.Marshal(trailer)
	if err != nil {
		return EnvelopeV2Result{}, err
	}
	if len(trailerJSON) > MaxV2HeaderBytes {
		return EnvelopeV2Result{}, ErrCorruptArchive
	}
	if err := writeV2Frame(cw, gcm, baseNonce, streamBind, v2FrameTrailer, seq, 0x01, trailerJSON); err != nil {
		return EnvelopeV2Result{}, err
	}

	return EnvelopeV2Result{
		Header:           hdr,
		ChunkCount:       seq,
		PlainBytes:       plainBytes,
		CompressedBytes:  compressedBytes,
		EnvelopeBytes:    cw.n,
		PlaintextSHA256:  plainHex,
		CiphertextSHA256: hex.EncodeToString(cw.h.Sum(nil)),
	}, nil
}

// DecodeStreamV2 decrypts, validates sequence integrity and trailing EOF, optionally decompresses,
// and verifies the authenticated trailer SHA-256 of an SPKVBKP2 stream.
func DecodeStreamV2(dst io.Writer, src io.Reader, key, aad []byte, codec ChunkCodec) (EnvelopeV2Result, error) {
	if dst == nil || src == nil {
		return EnvelopeV2Result{}, errors.New("backup stream reader and writer are required")
	}
	gcm, err := newV2GCM(key)
	if err != nil {
		return EnvelopeV2Result{}, err
	}
	cr := &hashingCountingReader{r: src, h: sha256.New()}
	hdr, baseNonce, prefix, err := readV2HeaderAndNonce(cr)
	if err != nil {
		return EnvelopeV2Result{}, err
	}
	if hdr.Compression != CompressionNone {
		if codec == nil {
			return EnvelopeV2Result{}, ErrCodecUnavailable
		}
		if codec.Name() != hdr.Compression {
			return EnvelopeV2Result{}, fmt.Errorf("backup codec mismatch: header=%s codec=%s", hdr.Compression, codec.Name())
		}
	}

	streamBind := v2StreamBindDigest(prefix, aad)
	plainHasher := sha256.New()
	overhead := gcm.Overhead()
	if overhead < 0 || overhead > math.MaxUint32 {
		return EnvelopeV2Result{}, ErrCorruptArchive
	}
	overheadU32 := uint32(overhead)
	maxCipherSum := v2MaxPayloadLen(hdr.ChunkSize, hdr.Compression) + overhead
	maxTrailerSum := MaxV2HeaderBytes + overhead
	if maxCipherSum < 0 || maxCipherSum > math.MaxUint32 || maxTrailerSum < 0 || maxTrailerSum > math.MaxUint32 {
		return EnvelopeV2Result{}, ErrCorruptArchive
	}
	maxCipher := uint32(maxCipherSum)
	maxTrailerCipher := uint32(maxTrailerSum)

	var expectedSeq uint32
	var plainBytes int64
	var compressedBytes int64
	var frameHdr [9]byte

	for {
		if _, err := io.ReadFull(cr, frameHdr[:]); err != nil {
			return EnvelopeV2Result{}, ErrChunkSequence
		}
		frameType := frameHdr[0]
		seq := binary.BigEndian.Uint32(frameHdr[1:5])
		cipherLen := binary.BigEndian.Uint32(frameHdr[5:9])
		if seq != expectedSeq {
			return EnvelopeV2Result{}, ErrChunkSequence
		}
		switch frameType {
		case v2FrameData:
			if expectedSeq >= MaxV2Chunks || cipherLen < overheadU32 || cipherLen > maxCipher {
				return EnvelopeV2Result{}, ErrCorruptArchive
			}
			ciphertext := make([]byte, cipherLen)
			if _, err := io.ReadFull(cr, ciphertext); err != nil {
				return EnvelopeV2Result{}, ErrChunkSequence
			}
			payload, err := gcm.Open(nil, v2ChunkNonce(baseNonce, seq), ciphertext, v2FrameAAD(streamBind, v2FrameData, seq, 0x00))
			if err != nil {
				return EnvelopeV2Result{}, ErrCorruptArchive
			}
			compressedBytes += int64(len(payload))
			plainChunk := payload
			if hdr.Compression != CompressionNone {
				plainChunk, err = codec.Decompress(payload, hdr.ChunkSize)
				if err != nil {
					return EnvelopeV2Result{}, ErrCorruptArchive
				}
			}
			if len(plainChunk) > hdr.ChunkSize {
				return EnvelopeV2Result{}, ErrCorruptArchive
			}
			if len(plainChunk) > 0 {
				if _, err := dst.Write(plainChunk); err != nil {
					return EnvelopeV2Result{}, err
				}
				_, _ = plainHasher.Write(plainChunk)
				plainBytes += int64(len(plainChunk))
			}
			expectedSeq++

		case v2FrameTrailer:
			if cipherLen < overheadU32 || cipherLen > maxTrailerCipher {
				return EnvelopeV2Result{}, ErrCorruptArchive
			}
			ciphertext := make([]byte, cipherLen)
			if _, err := io.ReadFull(cr, ciphertext); err != nil {
				return EnvelopeV2Result{}, ErrChunkSequence
			}
			trailerJSON, err := gcm.Open(nil, v2ChunkNonce(baseNonce, seq), ciphertext, v2FrameAAD(streamBind, v2FrameTrailer, seq, 0x01))
			if err != nil {
				return EnvelopeV2Result{}, ErrCorruptArchive
			}
			var trailer EnvelopeV2Trailer
			if err := json.Unmarshal(trailerJSON, &trailer); err != nil {
				return EnvelopeV2Result{}, ErrCorruptArchive
			}
			plainHex := hex.EncodeToString(plainHasher.Sum(nil))
			if trailer.ChunkCount != expectedSeq || trailer.PlainBytes != plainBytes || trailer.CompressedBytes != compressedBytes {
				return EnvelopeV2Result{}, ErrChunkSequence
			}
			if subtle.ConstantTimeCompare([]byte(strings.ToLower(trailer.PlaintextSHA256)), []byte(plainHex)) != 1 {
				return EnvelopeV2Result{}, ErrCorruptArchive
			}
			// Reject trailing bytes appended after the authenticated trailer.
			var extra [1]byte
			if n, eerr := cr.Read(extra[:]); n != 0 || !errors.Is(eerr, io.EOF) {
				return EnvelopeV2Result{}, ErrCorruptArchive
			}
			return EnvelopeV2Result{
				Header:           hdr,
				ChunkCount:       expectedSeq,
				PlainBytes:       plainBytes,
				CompressedBytes:  compressedBytes,
				EnvelopeBytes:    cr.n,
				PlaintextSHA256:  plainHex,
				CiphertextSHA256: hex.EncodeToString(cr.h.Sum(nil)),
			}, nil

		default:
			return EnvelopeV2Result{}, ErrCorruptArchive
		}
	}
}

// EncryptEnvelopeV2 is an in-memory convenience wrapper around EncodeStreamV2.
func EncryptEnvelopeV2(key, plaintext, aad []byte, opts EnvelopeV2Options) ([]byte, EnvelopeV2Result, error) {
	if opts.PlainSize == 0 {
		opts.PlainSize = int64(len(plaintext))
	}
	var buf bytes.Buffer
	res, err := EncodeStreamV2(&buf, bytes.NewReader(plaintext), key, aad, opts)
	if err != nil {
		return nil, EnvelopeV2Result{}, err
	}
	return buf.Bytes(), res, nil
}

// DecryptEnvelopeV2 is an in-memory convenience wrapper around DecodeStreamV2.
func DecryptEnvelopeV2(key, envelope, aad []byte, codec ChunkCodec) ([]byte, EnvelopeV2Result, error) {
	var buf bytes.Buffer
	res, err := DecodeStreamV2(&buf, bytes.NewReader(envelope), key, aad, codec)
	if err != nil {
		return nil, EnvelopeV2Result{}, err
	}
	return buf.Bytes(), res, nil
}

// OpenEnvelopeAny decrypts either an SPKVBKP1 or SPKVBKP2 archive envelope, returning
// the plaintext and detected format magic (MagicV1 or MagicV2).
func OpenEnvelopeAny(key, envelope, aad []byte, codec ChunkCodec) ([]byte, string, error) {
	if len(envelope) >= len(MagicV2) && string(envelope[:len(MagicV2)]) == MagicV2 {
		plain, _, err := DecryptEnvelopeV2(key, envelope, aad, codec)
		if err != nil {
			return nil, "", err
		}
		return plain, MagicV2, nil
	}
	if len(envelope) >= len(MagicV1) && string(envelope[:len(MagicV1)]) == MagicV1 {
		plain, err := DecryptEnvelope(key, envelope, aad)
		if err != nil {
			return nil, "", err
		}
		return plain, MagicV1, nil
	}
	return nil, "", ErrCorruptArchive
}
