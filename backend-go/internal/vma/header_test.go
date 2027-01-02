package vma

import (
	"bytes"
	// #nosec G501 -- Format-mandated VMA header integrity checksum (Proxmox vma_spec.txt) test fixture.
	"crypto/md5"
	"encoding/binary"
	"errors"
	"testing"
)

func sealTestVMAMD5(buf []byte) {
	clear(buf[vmaMD5Offset:vmaMD5End])
	// #nosec G401 -- Format-mandated VMA header integrity checksum (Proxmox vma_spec.txt) test fixture.
	sum := md5.Sum(buf)
	copy(buf[vmaMD5Offset:vmaMD5End], sum[:])
}

func newTestVMAHeader(headerSize, blobOff, blobSize uint32) []byte {
	total := headerSize
	if total < minHeaderSize {
		total = minHeaderSize
	}
	buf := make([]byte, total)
	copy(buf[0:4], "VMA\x00")
	binary.BigEndian.PutUint32(buf[4:8], 1)
	copy(buf[8:24], []byte{0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x0e, 0x0f, 0x10})
	binary.BigEndian.PutUint64(buf[24:32], 1798780000)
	binary.BigEndian.PutUint32(buf[vmaBlobOffOffset:vmaBlobOffOffset+4], blobOff)
	binary.BigEndian.PutUint32(buf[vmaBlobSizeOffset:vmaBlobSizeOffset+4], blobSize)
	binary.BigEndian.PutUint32(buf[vmaHeaderSizeOff:vmaHeaderSizeOff+4], headerSize)
	sealTestVMAMD5(buf)
	return buf
}

func TestParseHeaderValidAndInvalid(t *testing.T) {
	raw := newTestVMAHeader(12800, 12288, 512)

	h, err := ParseHeader(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("ParseHeader failed: %v", err)
	}
	if h.Version != 1 || h.HeaderSize != 12800 || h.BlobBufferOffset != 12288 || h.BlobBufferSize != 512 ||
		h.UUID != "01020304-0506-0708-090a-0b0c0d0e0f10" {
		t.Fatalf("unexpected header: %+v", h)
	}

	// Corrupt a byte after MD5 sealing.
	badMD5 := bytes.Clone(raw)
	badMD5[100] ^= 0xff
	if _, err := ParseHeader(bytes.NewReader(badMD5)); !errors.Is(err, ErrInvalidVMA) {
		t.Fatalf("expected ErrInvalidVMA for bad MD5, got %v", err)
	}

	// Reject header_size below minimum (12288) and above maximum (4 MiB).
	tooSmall := newTestVMAHeader(minHeaderSize, 0, 0)
	binary.BigEndian.PutUint32(tooSmall[vmaHeaderSizeOff:vmaHeaderSizeOff+4], 512)
	sealTestVMAMD5(tooSmall)
	if _, err := ParseHeader(bytes.NewReader(tooSmall)); !errors.Is(err, ErrInvalidVMA) {
		t.Fatalf("expected ErrInvalidVMA for small header_size, got %v", err)
	}

	tooLarge := newTestVMAHeader(minHeaderSize, 0, 0)
	binary.BigEndian.PutUint32(tooLarge[vmaHeaderSizeOff:vmaHeaderSizeOff+4], maxHeaderSize+512)
	sealTestVMAMD5(tooLarge)
	if _, err := ParseHeader(bytes.NewReader(tooLarge)); !errors.Is(err, ErrInvalidVMA) {
		t.Fatalf("expected ErrInvalidVMA for oversized header_size, got %v", err)
	}

	// Reject blob_buffer_offset + blob_buffer_size wrap-around and overflow.
	wrapBuf := newTestVMAHeader(12800, 0, 0)
	binary.BigEndian.PutUint32(wrapBuf[vmaBlobOffOffset:vmaBlobOffOffset+4], 0xfffffe00)
	binary.BigEndian.PutUint32(wrapBuf[vmaBlobSizeOffset:vmaBlobSizeOffset+4], 512)
	sealTestVMAMD5(wrapBuf)
	if _, err := ParseHeader(bytes.NewReader(wrapBuf)); !errors.Is(err, ErrInvalidVMA) {
		t.Fatalf("expected ErrInvalidVMA for u32 wrap-around blob bounds, got %v", err)
	}

	overflowBuf := newTestVMAHeader(12800, 12288, 512)
	binary.BigEndian.PutUint32(overflowBuf[vmaBlobSizeOffset:vmaBlobSizeOffset+4], 1024)
	sealTestVMAMD5(overflowBuf)
	if _, err := ParseHeader(bytes.NewReader(overflowBuf)); !errors.Is(err, ErrInvalidVMA) {
		t.Fatalf("expected ErrInvalidVMA for overflowing blob_buffer_size, got %v", err)
	}

	if _, err := ParseHeader(bytes.NewReader([]byte("NOT_A_VMA_FILE_AT_ALL"))); !errors.Is(err, ErrInvalidVMA) {
		t.Fatalf("expected ErrInvalidVMA, got %v", err)
	}
}
