// Package vma — native Go Proxmox .vma archive header & config blob reader (MIG-04).
// Allows inspecting VMA archives without requiring the external pve-qemu-kvm `vma` binary.
package vma

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strings"
)

const maxConfigBlobSize = 1024 * 1024

// DeviceInfo summarizes a validated device entry from VmaDeviceInfoHeader.
type DeviceInfo struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	SizeBytes uint64 `json:"sizeBytes"`
}

// ArchiveInfo combines parsed VMA header metadata with extracted embedded config and device metadata.
type ArchiveInfo struct {
	Header      Header       `json:"header"`
	ConfigNames []string     `json:"configNames"`
	ConfigText  string       `json:"configText,omitempty"`
	Devices     []DeviceInfo `json:"devices,omitempty"`
}

// InspectArchive validates a Proxmox VMA header (including MD5 checksum) and extracts
// config and device entries strictly within blob_buffer bounds.
func InspectArchive(r io.Reader) (ArchiveInfo, error) {
	hdr, raw, err := parseHeaderAndRaw(r)
	if err != nil {
		return ArchiveInfo{}, err
	}
	info := ArchiveInfo{
		Header:      hdr,
		ConfigNames: make([]string, 0),
	}
	if hdr.BlobBufferSize == 0 {
		return info, nil
	}
	blobBuf := raw[hdr.BlobBufferOffset : hdr.BlobBufferOffset+hdr.BlobBufferSize]

	var texts []string
	for i := range vmaConfigSlots {
		nameOff := binary.BigEndian.Uint32(raw[vmaConfigNamesOff+i*4 : vmaConfigNamesOff+(i+1)*4])
		dataOff := binary.BigEndian.Uint32(raw[vmaConfigDataOff+i*4 : vmaConfigDataOff+(i+1)*4])
		if nameOff == 0 {
			continue
		}
		name, nameErr := readSafeBlobName(blobBuf, nameOff)
		if nameErr != nil {
			return ArchiveInfo{}, nameErr
		}
		info.ConfigNames = append(info.ConfigNames, name)
		if dataOff == 0 {
			continue
		}
		data, dataErr := readBlob(blobBuf, dataOff)
		if dataErr != nil {
			return ArchiveInfo{}, dataErr
		}
		if len(data) > maxConfigBlobSize {
			return ArchiveInfo{}, fmt.Errorf("%w: config blob exceeds limit", ErrInvalidVMA)
		}
		text := strings.TrimSpace(string(bytes.TrimSuffix(data, []byte{0})))
		if text != "" && isPrintableASCII(text) && len(texts) < 64 {
			texts = append(texts, text)
		}
	}
	info.ConfigText = strings.Join(texts, "\n")

	for i := range vmaDevInfoSlots {
		entryOff := vmaDevInfoOff + i*vmaDevInfoSize
		nameOff := binary.BigEndian.Uint32(raw[entryOff : entryOff+4])
		if nameOff == 0 {
			continue
		}
		name, nameErr := readSafeBlobName(blobBuf, nameOff)
		if nameErr != nil {
			return ArchiveInfo{}, nameErr
		}
		devSize := binary.BigEndian.Uint64(raw[entryOff+8 : entryOff+16])
		info.Devices = append(info.Devices, DeviceInfo{
			ID:        i,
			Name:      name,
			SizeBytes: devSize,
		})
	}
	return info, nil
}

func readBlob(blobBuf []byte, off uint32) ([]byte, error) {
	if off == 0 {
		return nil, nil
	}
	bufLen := uint64(len(blobBuf))
	off64 := uint64(off)
	if off64 >= bufLen || bufLen-off64 < 2 {
		return nil, fmt.Errorf("%w: blob offset %d out of bounds", ErrInvalidVMA, off)
	}
	// Proxmox VMA stores each blob's 2-byte length prefix in little-endian order.
	size := uint64(binary.LittleEndian.Uint16(blobBuf[off64 : off64+2]))
	if size > bufLen-off64-2 {
		return nil, fmt.Errorf("%w: blob length %d exceeds buffer bounds", ErrInvalidVMA, size)
	}
	return blobBuf[off64+2 : off64+2+size], nil
}

func readSafeBlobName(blobBuf []byte, off uint32) (string, error) {
	data, err := readBlob(blobBuf, off)
	if err != nil {
		return "", err
	}
	// Reject zero-length blob names (pve/0047-0049 u32 underflow hardening).
	if len(data) == 0 {
		return "", fmt.Errorf("%w: zero-length blob member name", ErrInvalidVMA)
	}
	trimmed := bytes.TrimSuffix(data, []byte{0})
	if len(trimmed) == 0 {
		return "", fmt.Errorf("%w: empty blob member name", ErrInvalidVMA)
	}
	name := string(trimmed)
	if !isSafeMemberName(name) {
		return "", fmt.Errorf("%w: unsafe blob member name %q", ErrInvalidVMA, name)
	}
	return name, nil
}

func isSafeMemberName(name string) bool {
	if name == "" || name == "." || strings.Contains(name, "..") || strings.ContainsAny(name, `/\`) {
		return false
	}
	for i := range len(name) {
		b := name[i]
		if b < 0x20 || b > 0x7e {
			return false
		}
	}
	return true
}

func isPrintableASCII(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if (r < 32 && r != '\n' && r != '\t') || r > 126 {
			return false
		}
	}
	return true
}

// ValidateMagic reports an error if r does not start with VMA\0.
func ValidateMagic(r io.Reader) error {
	var magic [4]byte
	if _, err := io.ReadFull(r, magic[:]); err != nil {
		return ErrInvalidVMA
	}
	if !bytes.Equal(magic[:], []byte(vmaMagic)) {
		return errors.New("not a Proxmox VMA archive")
	}
	return nil
}
