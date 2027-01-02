// Package vma parses Proxmox VMA backup archive headers safely without shell execution (MIG-04).
package vma

import (
	"bytes"
	// #nosec G501 -- Format-mandated VMA header integrity checksum (Proxmox vma_spec.txt), not cryptographic auth.
	"crypto/md5"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"time"
)

const (
	vmaMagic          = "VMA\x00"
	vmaBlockAlign     = 512
	vmaMD5Offset      = 32
	vmaMD5End         = 48
	vmaBlobOffOffset  = 48
	vmaBlobSizeOffset = 52
	vmaHeaderSizeOff  = 56
	vmaConfigNamesOff = 2044
	vmaConfigDataOff  = 3068
	vmaConfigSlots    = 256
	vmaDevInfoOff     = 4096
	vmaDevInfoSize    = 32
	vmaDevInfoSlots   = 256
	minHeaderSize     = 12288   // 4096 + 256*32 (dev_info[256])
	maxHeaderSize     = 4 << 20 // 4194304 (4 MiB)
)

// ErrInvalidVMA is returned when an archive lacks a valid VMA header, checksum, or bounds.
var ErrInvalidVMA = errors.New("invalid Proxmox VMA archive header")

// Header captures validated metadata parsed from the Proxmox VMA header (big-endian format).
type Header struct {
	Version          uint32    `json:"version"`
	UUID             string    `json:"uuid"`
	CreatedAt        time.Time `json:"createdAt"`
	HeaderSize       uint32    `json:"headerSize"`
	BlobBufferOffset uint32    `json:"blobBufferOffset"`
	BlobBufferSize   uint32    `json:"blobBufferSize"`
}

// ParseHeader reads and validates the full Proxmox VMA header including its MD5 checksum.
func ParseHeader(r io.Reader) (Header, error) {
	hdr, _, err := parseHeaderAndRaw(r)
	return hdr, err
}

func parseHeaderAndRaw(r io.Reader) (Header, []byte, error) {
	var prefix [minHeaderSize]byte
	if _, err := io.ReadFull(io.LimitReader(r, minHeaderSize), prefix[:]); err != nil {
		return Header{}, nil, ErrInvalidVMA
	}
	if !bytes.Equal(prefix[0:4], []byte(vmaMagic)) {
		return Header{}, nil, ErrInvalidVMA
	}
	version := binary.BigEndian.Uint32(prefix[4:8])
	if version == 0 || version > 10 {
		return Header{}, nil, fmt.Errorf("%w: unsupported version %d", ErrInvalidVMA, version)
	}
	uuidBytes := prefix[8:24]
	uuidStr := fmt.Sprintf("%x-%x-%x-%x-%x",
		uuidBytes[0:4], uuidBytes[4:6], uuidBytes[6:8], uuidBytes[8:10], uuidBytes[10:16])
	ctimeRaw := binary.BigEndian.Uint64(prefix[24:32])
	expectedMD5 := prefix[vmaMD5Offset:vmaMD5End]
	blobOff := binary.BigEndian.Uint32(prefix[vmaBlobOffOffset : vmaBlobOffOffset+4])
	blobSize := binary.BigEndian.Uint32(prefix[vmaBlobSizeOffset : vmaBlobSizeOffset+4])
	headerSize := binary.BigEndian.Uint32(prefix[vmaHeaderSizeOff : vmaHeaderSizeOff+4])
	if headerSize < minHeaderSize || headerSize > maxHeaderSize || headerSize%vmaBlockAlign != 0 {
		return Header{}, nil, fmt.Errorf("%w: header size %d out of bounds", ErrInvalidVMA, headerSize)
	}
	if blobOff != 0 || blobSize != 0 {
		// Validate blob_buffer_offset and blob_buffer_size separately against header_size (no u32 wrap).
		if blobOff < minHeaderSize || blobOff%vmaBlockAlign != 0 || blobSize%vmaBlockAlign != 0 {
			return Header{}, nil, fmt.Errorf("%w: blob buffer alignment/offset %d/%d invalid", ErrInvalidVMA, blobOff, blobSize)
		}
		if uint64(blobOff) > uint64(headerSize) || uint64(blobSize) > uint64(headerSize) || uint64(blobSize) > uint64(headerSize)-uint64(blobOff) {
			return Header{}, nil, fmt.Errorf("%w: blob buffer %d+%d exceeds header size %d", ErrInvalidVMA, blobOff, blobSize, headerSize)
		}
	}

	full := make([]byte, headerSize)
	copy(full[:minHeaderSize], prefix[:])
	if headerSize > minHeaderSize {
		if _, err := io.ReadFull(r, full[minHeaderSize:]); err != nil {
			return Header{}, nil, fmt.Errorf("%w: truncated header body", ErrInvalidVMA)
		}
	}

	// Format-mandated VMA header integrity checksum (Proxmox vma_spec.txt), not cryptographic auth.
	// #nosec G401 -- Proxmox VMA header checksum mandates MD5 per vma_spec.txt.
	h := md5.New()
	_, _ = h.Write(full[:vmaMD5Offset])
	var zeroMD5 [vmaMD5End - vmaMD5Offset]byte
	_, _ = h.Write(zeroMD5[:])
	_, _ = h.Write(full[vmaMD5End:])
	if !bytes.Equal(h.Sum(nil), expectedMD5) {
		return Header{}, nil, fmt.Errorf("%w: header md5 mismatch", ErrInvalidVMA)
	}

	var created time.Time
	if ctimeRaw > 0 && ctimeRaw < 1<<62 {
		created = time.Unix(int64(ctimeRaw), 0).UTC()
	}
	return Header{
		Version:          version,
		UUID:             uuidStr,
		CreatedAt:        created,
		HeaderSize:       headerSize,
		BlobBufferOffset: blobOff,
		BlobBufferSize:   blobSize,
	}, full, nil
}
