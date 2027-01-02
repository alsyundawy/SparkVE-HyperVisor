package vma

import (
	"bytes"
	// #nosec G501 -- Format-mandated VMA extent header integrity checksum (Proxmox vma_spec.txt) test fixture.
	"crypto/md5"
	"encoding/binary"
	"errors"
	"testing"
)

func sealTestExtentMD5(hdr *[ExtentHeaderSize]byte) {
	clear(hdr[extentMD5Off:extentMD5End])
	// #nosec G401 -- Format-mandated VMA extent header integrity checksum (Proxmox vma_spec.txt) test fixture.
	sum := md5.Sum(hdr[:])
	copy(hdr[extentMD5Off:extentMD5End], sum[:])
}

func encodeTestExtentHeader(uuidBytes [16]byte, entries []ClusterEntry) [ExtentHeaderSize]byte {
	var hdr [ExtentHeaderSize]byte
	copy(hdr[0:4], extentMagic)
	var blockCount uint16
	for i, e := range entries {
		if i >= BlocksPerExtent {
			break
		}
		off := extentBlockInfoOff + i*clusterEntrySize
		binary.BigEndian.PutUint16(hdr[off:off+2], e.Mask)
		hdr[off+2] = e.Reserved
		hdr[off+3] = e.DevID
		binary.BigEndian.PutUint32(hdr[off+4:off+8], e.ClusterNum)
		blockCount += uint16(e.PresentBlocks()) // #nosec G115 -- PresentBlocks returns 0..16; max sum across 59 slots is 944.
	}
	binary.BigEndian.PutUint16(hdr[extentBlockCountOff:extentBlockCountOff+2], blockCount)
	copy(hdr[extentUUIDOff:extentUUIDOff+16], uuidBytes[:])
	sealTestExtentMD5(&hdr)
	return hdr
}

func testArchiveUUID() [16]byte {
	return [16]byte{0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x0e, 0x0f, 0x10}
}

func TestParseClusterEntryAndExtentHeader(t *testing.T) {
	var raw [clusterEntrySize]byte
	binary.BigEndian.PutUint16(raw[0:2], 0x8021) // bits 0, 5, 15
	raw[2] = 0
	raw[3] = 2
	binary.BigEndian.PutUint32(raw[4:8], 42)

	entry := ParseClusterEntry(raw)
	if entry.Mask != 0x8021 || entry.DevID != 2 || entry.ClusterNum != 42 || entry.PresentBlocks() != 3 || entry.IsSparse() || entry.IsEmpty() {
		t.Fatalf("unexpected cluster entry: %+v", entry)
	}

	uuid := testArchiveUUID()
	const wantUUID = "01020304-0506-0708-090a-0b0c0d0e0f10"
	hdr := encodeTestExtentHeader(uuid, []ClusterEntry{entry, {Mask: 0, DevID: 2, ClusterNum: 43}})
	parsed, err := ParseExtentHeader(hdr, wantUUID)
	if err != nil {
		t.Fatalf("ParseExtentHeader failed: %v", err)
	}
	if parsed.BlockCount != 3 || parsed.UUID != wantUUID || len(parsed.Entries) != 2 {
		t.Fatalf("unexpected parsed extent header: %+v", parsed)
	}

	// Bad magic.
	badMagic := hdr
	copy(badMagic[0:4], "NOPE")
	if _, err := ParseExtentHeader(badMagic, wantUUID); !errors.Is(err, ErrInvalidVMA) {
		t.Fatalf("expected ErrInvalidVMA for bad magic, got %v", err)
	}

	// Bad MD5.
	badMD5 := hdr
	badMD5[extentBlockInfoOff+7] ^= 0xff
	if _, err := ParseExtentHeader(badMD5, wantUUID); !errors.Is(err, ErrInvalidVMA) {
		t.Fatalf("expected ErrInvalidVMA for bad MD5, got %v", err)
	}

	// UUID mismatch.
	if _, err := ParseExtentHeader(hdr, "ffffffff-ffff-ffff-ffff-ffffffffffff"); !errors.Is(err, ErrInvalidVMA) {
		t.Fatalf("expected ErrInvalidVMA for UUID mismatch, got %v", err)
	}

	// Block count mismatch vs bitmap popcount.
	badCount := hdr
	binary.BigEndian.PutUint16(badCount[extentBlockCountOff:extentBlockCountOff+2], 4)
	sealTestExtentMD5(&badCount)
	if _, err := ParseExtentHeader(badCount, wantUUID); !errors.Is(err, ErrInvalidVMA) {
		t.Fatalf("expected ErrInvalidVMA for block count mismatch, got %v", err)
	}

	// Non-zero reserved byte inside ClusterEntry.
	badRes := encodeTestExtentHeader(uuid, []ClusterEntry{{Mask: 1, Reserved: 0x01, DevID: 1, ClusterNum: 0}})
	if _, err := ParseExtentHeader(badRes, wantUUID); !errors.Is(err, ErrInvalidVMA) {
		t.Fatalf("expected ErrInvalidVMA for non-zero reserved byte, got %v", err)
	}
}

func TestDecodeExtentStreamSparsePartialAndGuards(t *testing.T) {
	uuid := testArchiveUUID()
	devices := []DeviceInfo{{ID: 1, Name: "drive-scsi0", SizeBytes: 4 * ClusterSize}}

	var stream bytes.Buffer
	entries := []ClusterEntry{
		{Mask: 0x8001, DevID: 1, ClusterNum: 0}, // sub-blocks 0 and 15 present
		{Mask: 0x0000, DevID: 1, ClusterNum: 1}, // explicit sparse zero cluster
	}
	hdr := encodeTestExtentHeader(uuid, entries)
	stream.Write(hdr[:])

	blk0 := bytes.Repeat([]byte{0xAA}, BlockSize)
	blk15 := bytes.Repeat([]byte{0x55}, BlockSize)
	stream.Write(blk0)
	stream.Write(blk15)

	var got []DecodedCluster
	stats, err := DecodeExtentStream(&stream, devices, DecodeOptions{
		ExpectedUUID:     "01020304-0506-0708-090a-0b0c0d0e0f10",
		MaxClusters:      8,
		RejectDuplicates: true,
	}, func(c DecodedCluster) error {
		got = append(got, c)
		return nil
	})
	if err != nil {
		t.Fatalf("DecodeExtentStream failed: %v", err)
	}
	if stats.Extents != 1 || stats.Clusters != 2 || stats.SparseClusters != 1 || stats.DataBlocks != 2 || stats.DataBytes != 2*BlockSize {
		t.Fatalf("unexpected stats: %+v", stats)
	}
	if len(got) != 2 {
		t.Fatalf("expected 2 decoded clusters, got %d", len(got))
	}
	if got[0].IsZero || got[0].Offset != 0 || !bytes.Equal(got[0].Data[:BlockSize], blk0) ||
		!bytes.Equal(got[0].Data[15*BlockSize:], blk15) ||
		!bytes.Equal(got[0].Data[BlockSize:2*BlockSize], make([]byte, BlockSize)) {
		t.Fatalf("unexpected first cluster payload/offset")
	}
	if !got[1].IsZero || got[1].Data != nil || got[1].Offset != ClusterSize {
		t.Fatalf("expected second cluster sparse nil payload at offset %d, got %+v", ClusterSize, got[1])
	}

	// Reject unknown device ID.
	badDevHdr := encodeTestExtentHeader(uuid, []ClusterEntry{{Mask: 0, DevID: 9, ClusterNum: 0}})
	if _, err := DecodeExtentStream(bytes.NewReader(badDevHdr[:]), devices, DecodeOptions{}, func(DecodedCluster) error { return nil }); !errors.Is(err, ErrInvalidVMA) {
		t.Fatalf("expected ErrInvalidVMA for unknown dev_id, got %v", err)
	}

	// Reject out-of-bounds cluster index.
	oobHdr := encodeTestExtentHeader(uuid, []ClusterEntry{{Mask: 0, DevID: 1, ClusterNum: 4}})
	if _, err := DecodeExtentStream(bytes.NewReader(oobHdr[:]), devices, DecodeOptions{}, func(DecodedCluster) error { return nil }); !errors.Is(err, ErrInvalidVMA) {
		t.Fatalf("expected ErrInvalidVMA for OOB cluster index, got %v", err)
	}

	// Reject zero-sized device.
	zeroDevs := []DeviceInfo{{ID: 1, Name: "empty", SizeBytes: 0}}
	zeroHdr := encodeTestExtentHeader(uuid, []ClusterEntry{{Mask: 0, DevID: 1, ClusterNum: 0}})
	if _, err := DecodeExtentStream(bytes.NewReader(zeroHdr[:]), zeroDevs, DecodeOptions{}, func(DecodedCluster) error { return nil }); !errors.Is(err, ErrInvalidVMA) {
		t.Fatalf("expected ErrInvalidVMA for zero-size device, got %v", err)
	}

	// MaxClusters bomb guard.
	bombHdr := encodeTestExtentHeader(uuid, []ClusterEntry{
		{Mask: 0, DevID: 1, ClusterNum: 0},
		{Mask: 0, DevID: 1, ClusterNum: 1},
		{Mask: 0, DevID: 1, ClusterNum: 2},
	})
	if _, err := DecodeExtentStream(bytes.NewReader(bombHdr[:]), devices, DecodeOptions{MaxClusters: 2}, func(DecodedCluster) error { return nil }); !errors.Is(err, ErrClusterLimitExceeded) {
		t.Fatalf("expected ErrClusterLimitExceeded for MaxClusters guard, got %v", err)
	}

	// Reject duplicate (dev_id, cluster_num) when RejectDuplicates is enabled.
	dupHdr := encodeTestExtentHeader(uuid, []ClusterEntry{
		{Mask: 0, DevID: 1, ClusterNum: 0},
		{Mask: 0, DevID: 1, ClusterNum: 0},
	})
	if _, err := DecodeExtentStream(bytes.NewReader(dupHdr[:]), devices, DecodeOptions{RejectDuplicates: true}, func(DecodedCluster) error { return nil }); !errors.Is(err, ErrInvalidVMA) {
		t.Fatalf("expected ErrInvalidVMA for duplicate cluster entry, got %v", err)
	}

	// Truncated block data.
	truncHdr := encodeTestExtentHeader(uuid, []ClusterEntry{{Mask: 1, DevID: 1, ClusterNum: 0}})
	truncBuf := append(append([]byte(nil), truncHdr[:]...), bytes.Repeat([]byte{0x11}, 128)...)
	if _, err := DecodeExtentStream(bytes.NewReader(truncBuf), devices, DecodeOptions{}, func(DecodedCluster) error { return nil }); !errors.Is(err, ErrInvalidVMA) {
		t.Fatalf("expected ErrInvalidVMA for truncated block data, got %v", err)
	}
}

func TestDecodeArchiveEndToEnd(t *testing.T) {
	buf := newTestVMAHeader(12800, 12288, 512)
	blobBuf := buf[12288:12800]
	cursor := 1
	devNameOff, _ := appendTestBlob(blobBuf, cursor, []byte("drive-scsi0\x00"))
	entryOff := vmaDevInfoOff + 1*vmaDevInfoSize
	binary.BigEndian.PutUint32(buf[entryOff:entryOff+4], devNameOff)
	binary.BigEndian.PutUint64(buf[entryOff+8:entryOff+16], 2*ClusterSize)
	sealTestVMAMD5(buf)

	extHdr := encodeTestExtentHeader(testArchiveUUID(), []ClusterEntry{{Mask: 1, DevID: 1, ClusterNum: 0}})
	var archive bytes.Buffer
	archive.Write(buf)
	archive.Write(extHdr[:])
	archive.Write(bytes.Repeat([]byte{0x7E}, BlockSize))

	var count int
	info, stats, err := DecodeArchive(&archive, DecodeOptions{MaxClusters: 4}, func(c DecodedCluster) error {
		count++
		if c.DevID != 1 || c.ClusterNum != 0 || c.IsZero {
			t.Fatalf("unexpected decoded cluster: %+v", c)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("DecodeArchive failed: %v", err)
	}
	if len(info.Devices) != 1 || info.Devices[0].ID != 1 || stats.Extents != 1 || count != 1 {
		t.Fatalf("unexpected archive decode result: info=%+v stats=%+v count=%d", info, stats, count)
	}
}
