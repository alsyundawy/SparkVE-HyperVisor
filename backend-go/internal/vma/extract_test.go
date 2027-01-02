package vma

import (
	"bytes"
	"encoding/binary"
	"errors"
	"testing"
)

func appendTestBlob(blobBuf []byte, cursor int, data []byte) (off uint32, nextCursor int) {
	binary.LittleEndian.PutUint16(blobBuf[cursor:cursor+2], uint16(len(data)))
	copy(blobBuf[cursor+2:], data)
	return uint32(cursor), cursor + 2 + len(data)
}

func TestInspectArchiveNative(t *testing.T) {
	buf := newTestVMAHeader(12800, 12288, 512)
	blobBuf := buf[12288:12800]

	cursor := 1 // offset 0 is reserved empty sentinel in Proxmox VMA.
	nameOff, cursor := appendTestBlob(blobBuf, cursor, []byte("qemu-server.conf\x00"))
	dataOff, cursor := appendTestBlob(blobBuf, cursor, []byte("cores: 4\nmemory: 4096\n\x00"))
	devNameOff, _ := appendTestBlob(blobBuf, cursor, []byte("drive-scsi0\x00"))

	binary.BigEndian.PutUint32(buf[vmaConfigNamesOff:vmaConfigNamesOff+4], nameOff)
	binary.BigEndian.PutUint32(buf[vmaConfigDataOff:vmaConfigDataOff+4], dataOff)
	binary.BigEndian.PutUint32(buf[vmaDevInfoOff:vmaDevInfoOff+4], devNameOff)
	binary.BigEndian.PutUint64(buf[vmaDevInfoOff+8:vmaDevInfoOff+16], 10<<30)
	sealTestVMAMD5(buf)

	info, err := InspectArchive(bytes.NewReader(buf))
	if err != nil {
		t.Fatal(err)
	}
	if info.Header.Version != 1 || len(info.ConfigNames) != 1 || info.ConfigNames[0] != "qemu-server.conf" {
		t.Fatalf("unexpected vma info: %+v", info)
	}
	if info.ConfigText != "cores: 4\nmemory: 4096" {
		t.Fatalf("unexpected config text: %q", info.ConfigText)
	}
	if len(info.Devices) != 1 || info.Devices[0].ID != 0 || info.Devices[0].Name != "drive-scsi0" || info.Devices[0].SizeBytes != 10<<30 {
		t.Fatalf("unexpected devices: %+v", info.Devices)
	}
}

func TestInspectArchiveHardening(t *testing.T) {
	badNames := [][]byte{
		{},
		{0},
		[]byte("../evil.conf\x00"),
		[]byte("sub/evil.conf\x00"),
		[]byte("bad\x01name.conf\x00"),
		[]byte(".\x00"),
	}
	for _, rawName := range badNames {
		buf := newTestVMAHeader(12800, 12288, 512)
		off, _ := appendTestBlob(buf[12288:12800], 1, rawName)
		binary.BigEndian.PutUint32(buf[vmaConfigNamesOff:vmaConfigNamesOff+4], off)
		sealTestVMAMD5(buf)
		if _, err := InspectArchive(bytes.NewReader(buf)); !errors.Is(err, ErrInvalidVMA) {
			t.Fatalf("expected ErrInvalidVMA for config name %q, got %v", rawName, err)
		}
	}

	// Reject unsafe device name in dev_info table.
	badDev := newTestVMAHeader(12800, 12288, 512)
	devOff, _ := appendTestBlob(badDev[12288:12800], 1, []byte("../disk0\x00"))
	binary.BigEndian.PutUint32(badDev[vmaDevInfoOff:vmaDevInfoOff+4], devOff)
	sealTestVMAMD5(badDev)
	if _, err := InspectArchive(bytes.NewReader(badDev)); !errors.Is(err, ErrInvalidVMA) {
		t.Fatalf("expected ErrInvalidVMA for unsafe device name, got %v", err)
	}

	// Reject out-of-bounds blob offset.
	oob := newTestVMAHeader(12800, 12288, 512)
	binary.BigEndian.PutUint32(oob[vmaConfigNamesOff:vmaConfigNamesOff+4], 511)
	sealTestVMAMD5(oob)
	if _, err := InspectArchive(bytes.NewReader(oob)); !errors.Is(err, ErrInvalidVMA) {
		t.Fatalf("expected ErrInvalidVMA for out-of-bounds blob offset, got %v", err)
	}
}
