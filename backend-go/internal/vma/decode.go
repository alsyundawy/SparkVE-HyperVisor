// Package vma — pure-Go Proxmox VMA extent and cluster decoder (vma_spec.txt, pve/0047-0059).
// Decodes 512-byte VMAE extent headers, 8-byte ClusterEntry descriptors, and 64 KiB clusters
// without requiring the external pve-qemu-kvm `vma` binary.
package vma

import (
	"bytes"
	// #nosec G501 -- Format-mandated VMA extent header integrity checksum (Proxmox vma_spec.txt), not cryptographic auth.
	"crypto/md5"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/bits"
	"strings"
)

const (
	// BlockSize is the size of one Proxmox VMA sub-block (4 KiB).
	BlockSize = 4096
	// BlocksPerCluster is the number of 4 KiB sub-blocks inside one 64 KiB cluster.
	BlocksPerCluster = 16
	// ClusterSize is the size of one Proxmox VMA cluster (64 KiB).
	ClusterSize = BlockSize * BlocksPerCluster
	// ExtentHeaderSize is the fixed size of a VMAE extent header (512 bytes).
	ExtentHeaderSize = 512
	// BlocksPerExtent is the number of 8-byte blockinfo slots in one VMAE header (59).
	BlocksPerExtent = 59
	// MaxBlocksPerExtent is the upper bound on 4 KiB data blocks carried by one extent (59 * 16 = 944).
	MaxBlocksPerExtent = BlocksPerExtent * BlocksPerCluster

	// DefaultMaxClusters caps decoded clusters across an extent stream (64 GiB logical).
	DefaultMaxClusters = 1 << 20
	// DefaultMaxExtents caps VMAE extent headers processed across a stream.
	DefaultMaxExtents = 1 << 20

	extentMagic         = "VMAE"
	extentReservedOff   = 4
	extentBlockCountOff = 6
	extentUUIDOff       = 8
	extentMD5Off        = 24
	extentMD5End        = 40
	extentBlockInfoOff  = 40
	clusterEntrySize    = 8
)

// ErrClusterLimitExceeded is returned when an extent stream exceeds MaxClusters or MaxExtents.
var ErrClusterLimitExceeded = errors.New("vma extent decode limit exceeded")

// ClusterEntry represents one 8-byte big-endian blockinfo record inside a VMAE extent header.
// Layout per Proxmox vma_spec.txt:
//   - bytes 0..1 (bits 63..48): Mask bitmap of present 4 KiB sub-blocks inside the 64 KiB cluster
//   - byte 2     (bits 47..40): Reserved (must be zero)
//   - byte 3     (bits 39..32): DevID index into header dev_info[256]
//   - bytes 4..7 (bits 31..0):  ClusterNum 0-based 64 KiB cluster index for DevID
type ClusterEntry struct {
	Mask       uint16 `json:"mask"`
	Reserved   uint8  `json:"reserved,omitempty"`
	DevID      uint8  `json:"devId"`
	ClusterNum uint32 `json:"clusterNum"`
}

// IsEmpty reports whether all 8 bytes of the blockinfo slot are zero (unused slot).
func (e ClusterEntry) IsEmpty() bool {
	return e.Mask == 0 && e.Reserved == 0 && e.DevID == 0 && e.ClusterNum == 0
}

// IsSparse reports whether the cluster carries zero 4 KiB data blocks in the stream.
func (e ClusterEntry) IsSparse() bool {
	return e.Mask == 0
}

// PresentBlocks returns the number of 4 KiB sub-blocks present for this cluster (0..16).
func (e ClusterEntry) PresentBlocks() int {
	return bits.OnesCount16(e.Mask)
}

// ParseClusterEntry decodes an 8-byte big-endian VMA blockinfo entry.
func ParseClusterEntry(raw [clusterEntrySize]byte) ClusterEntry {
	return ClusterEntry{
		Mask:       binary.BigEndian.Uint16(raw[0:2]),
		Reserved:   raw[2],
		DevID:      raw[3],
		ClusterNum: binary.BigEndian.Uint32(raw[4:8]),
	}
}

// ExtentHeader captures validated metadata parsed from a 512-byte Proxmox VMAE extent header.
type ExtentHeader struct {
	Reserved   uint16         `json:"reserved,omitempty"`
	BlockCount uint16         `json:"blockCount"`
	UUID       string         `json:"uuid"`
	Entries    []ClusterEntry `json:"entries"`
}

// DecodeOptions bounds pure-Go VMA extent stream decoding against decompression bombs.
type DecodeOptions struct {
	// ExpectedUUID, when non-empty, requires every VMAE extent header UUID to match.
	ExpectedUUID string
	// MaxClusters caps total decoded cluster entries across all extents (0 uses DefaultMaxClusters).
	MaxClusters int
	// MaxExtents caps total VMAE extent headers processed (0 uses DefaultMaxExtents).
	MaxExtents int
	// RejectDuplicates fails when the same (DevID, ClusterNum) pair appears more than once.
	RejectDuplicates bool
}

// DecodedCluster holds one validated 64 KiB cluster decoded from a VMA extent.
// When IsZero is true, Data is nil and callers should write or skip 64 KiB of zeros.
type DecodedCluster struct {
	DevID      uint8
	ClusterNum uint32
	Offset     uint64
	Mask       uint16
	IsZero     bool
	Data       []byte
}

// DecodeStats summarizes extents, clusters, and data blocks processed during decoding.
type DecodeStats struct {
	Extents        int   `json:"extents"`
	Clusters       int   `json:"clusters"`
	SparseClusters int   `json:"sparseClusters"`
	DataBlocks     int64 `json:"dataBlocks"`
	DataBytes      int64 `json:"dataBytes"`
}

type clusterKey struct {
	devID      uint8
	clusterNum uint32
}

// ParseExtentHeader validates a 512-byte VMAE extent header including its format-mandated
// MD5 integrity checksum, UUID match, reserved bits, and block_count vs bitmap consistency.
func ParseExtentHeader(raw [ExtentHeaderSize]byte, expectedUUID string) (ExtentHeader, error) {
	if !bytes.Equal(raw[0:4], []byte(extentMagic)) {
		return ExtentHeader{}, fmt.Errorf("%w: invalid extent magic", ErrInvalidVMA)
	}
	reserved := binary.BigEndian.Uint16(raw[extentReservedOff : extentReservedOff+2])
	blockCount := binary.BigEndian.Uint16(raw[extentBlockCountOff : extentBlockCountOff+2])
	if int(blockCount) > MaxBlocksPerExtent {
		return ExtentHeader{}, fmt.Errorf("%w: extent block count %d exceeds %d", ErrInvalidVMA, blockCount, MaxBlocksPerExtent)
	}

	uuidBytes := raw[extentUUIDOff : extentUUIDOff+16]
	uuidStr := formatVMAUUID(uuidBytes)
	if want := strings.ToLower(strings.TrimSpace(expectedUUID)); want != "" && uuidStr != want {
		return ExtentHeader{}, fmt.Errorf("%w: extent uuid %s does not match %s", ErrInvalidVMA, uuidStr, want)
	}

	expectedMD5 := raw[extentMD5Off:extentMD5End]
	// Format-mandated VMA extent header integrity checksum (Proxmox vma_spec.txt), not cryptographic auth.
	// #nosec G401 -- Proxmox VMA extent header checksum mandates MD5 per vma_spec.txt.
	h := md5.New()
	_, _ = h.Write(raw[:extentMD5Off])
	var zeroMD5 [extentMD5End - extentMD5Off]byte
	_, _ = h.Write(zeroMD5[:])
	_, _ = h.Write(raw[extentMD5End:])
	if !bytes.Equal(h.Sum(nil), expectedMD5) {
		return ExtentHeader{}, fmt.Errorf("%w: extent header md5 mismatch", ErrInvalidVMA)
	}

	entries := make([]ClusterEntry, 0, BlocksPerExtent)
	totalBlocks := 0
	for i := range BlocksPerExtent {
		off := extentBlockInfoOff + i*clusterEntrySize
		var slot [clusterEntrySize]byte
		copy(slot[:], raw[off:off+clusterEntrySize])
		entry := ParseClusterEntry(slot)
		if entry.IsEmpty() {
			continue
		}
		if entry.Reserved != 0 {
			return ExtentHeader{}, fmt.Errorf("%w: non-zero reserved byte %#x in extent slot %d", ErrInvalidVMA, entry.Reserved, i)
		}
		totalBlocks += entry.PresentBlocks()
		entries = append(entries, entry)
	}
	if totalBlocks != int(blockCount) {
		return ExtentHeader{}, fmt.Errorf("%w: extent block count %d does not match bitmap sum %d", ErrInvalidVMA, blockCount, totalBlocks)
	}

	return ExtentHeader{
		Reserved:   reserved,
		BlockCount: blockCount,
		UUID:       uuidStr,
		Entries:    entries,
	}, nil
}

// ValidateExtentEntries verifies every cluster entry references a known device ID and
// falls strictly within that device's 64 KiB cluster bounds (pve/0047-0059 hardening).
func ValidateExtentEntries(entries []ClusterEntry, devices []DeviceInfo) error {
	devMap, err := buildDeviceMap(devices)
	if err != nil {
		return err
	}
	return validateEntriesAgainstMap(entries, devMap)
}

func buildDeviceMap(devices []DeviceInfo) (map[uint8]DeviceInfo, error) {
	devMap := make(map[uint8]DeviceInfo, len(devices))
	for _, dev := range devices {
		if dev.ID < 0 || dev.ID >= vmaDevInfoSlots {
			return nil, fmt.Errorf("%w: device id %d out of range", ErrInvalidVMA, dev.ID)
		}
		id := uint8(dev.ID) // #nosec G115 -- bounds checked above (0..255).
		if _, exists := devMap[id]; exists {
			return nil, fmt.Errorf("%w: duplicate device id %d", ErrInvalidVMA, dev.ID)
		}
		devMap[id] = dev
	}
	return devMap, nil
}

func validateEntriesAgainstMap(entries []ClusterEntry, devMap map[uint8]DeviceInfo) error {
	for _, entry := range entries {
		dev, ok := devMap[entry.DevID]
		if !ok {
			return fmt.Errorf("%w: unknown device id %d in extent", ErrInvalidVMA, entry.DevID)
		}
		if dev.SizeBytes == 0 {
			return fmt.Errorf("%w: device id %d has zero size", ErrInvalidVMA, entry.DevID)
		}
		clusterLimit := (dev.SizeBytes-1)/uint64(ClusterSize) + 1
		if uint64(entry.ClusterNum) >= clusterLimit {
			return fmt.Errorf("%w: cluster %d out of bounds for device %d (limit %d)", ErrInvalidVMA, entry.ClusterNum, entry.DevID, clusterLimit)
		}
	}
	return nil
}

// DecodeExtentStream streams and decodes VMAE extents from r (positioned immediately after the
// main VMA header), enforcing strict device/cluster bounds and MaxClusters/MaxExtents limits.
func DecodeExtentStream(r io.Reader, devices []DeviceInfo, opts DecodeOptions, onCluster func(DecodedCluster) error) (DecodeStats, error) {
	if r == nil {
		return DecodeStats{}, fmt.Errorf("%w: extent reader is nil", ErrInvalidVMA)
	}
	if onCluster == nil {
		return DecodeStats{}, fmt.Errorf("%w: cluster callback is nil", ErrInvalidVMA)
	}
	if opts.MaxClusters < 0 {
		return DecodeStats{}, fmt.Errorf("%w: negative MaxClusters %d", ErrInvalidVMA, opts.MaxClusters)
	}
	if opts.MaxExtents < 0 {
		return DecodeStats{}, fmt.Errorf("%w: negative MaxExtents %d", ErrInvalidVMA, opts.MaxExtents)
	}

	maxClusters := opts.MaxClusters
	if maxClusters == 0 {
		maxClusters = DefaultMaxClusters
	}
	maxExtents := opts.MaxExtents
	if maxExtents == 0 {
		maxExtents = DefaultMaxExtents
	}

	devMap, err := buildDeviceMap(devices)
	if err != nil {
		return DecodeStats{}, err
	}

	var (
		stats DecodeStats
		seen  map[clusterKey]struct{}
	)
	if opts.RejectDuplicates {
		seen = make(map[clusterKey]struct{})
	}

	for {
		var rawHdr [ExtentHeaderSize]byte
		_, readErr := io.ReadFull(r, rawHdr[:])
		if errors.Is(readErr, io.EOF) {
			return stats, nil
		}
		if readErr != nil {
			return stats, fmt.Errorf("%w: truncated extent header: %w", ErrInvalidVMA, readErr)
		}
		if stats.Extents >= maxExtents {
			return stats, fmt.Errorf("%w: extent count exceeds MaxExtents (%d)", ErrClusterLimitExceeded, maxExtents)
		}

		hdr, parseErr := ParseExtentHeader(rawHdr, opts.ExpectedUUID)
		if parseErr != nil {
			return stats, parseErr
		}
		if err := validateEntriesAgainstMap(hdr.Entries, devMap); err != nil {
			return stats, err
		}
		if len(hdr.Entries) > maxClusters-stats.Clusters {
			return stats, fmt.Errorf("%w: cluster count exceeds MaxClusters (%d)", ErrClusterLimitExceeded, maxClusters)
		}

		for _, entry := range hdr.Entries {
			if seen != nil {
				key := clusterKey{devID: entry.DevID, clusterNum: entry.ClusterNum}
				if _, dup := seen[key]; dup {
					return stats, fmt.Errorf("%w: duplicate cluster %d for device %d", ErrInvalidVMA, entry.ClusterNum, entry.DevID)
				}
				seen[key] = struct{}{}
			}

			// entry.ClusterNum is uint32, so uint64(entry.ClusterNum)*65536 never overflows uint64.
			offset := uint64(entry.ClusterNum) * uint64(ClusterSize)
			if entry.IsSparse() {
				stats.SparseClusters++
				stats.Clusters++
				if err := onCluster(DecodedCluster{
					DevID:      entry.DevID,
					ClusterNum: entry.ClusterNum,
					Offset:     offset,
					Mask:       0,
					IsZero:     true,
				}); err != nil {
					return stats, err
				}
				continue
			}

			cluster := make([]byte, ClusterSize)
			for bit := range BlocksPerCluster {
				if entry.Mask&(uint16(1)<<bit) == 0 {
					continue
				}
				blkOff := bit * BlockSize
				if _, blkErr := io.ReadFull(r, cluster[blkOff:blkOff+BlockSize]); blkErr != nil {
					return stats, fmt.Errorf("%w: truncated block %d for device %d cluster %d: %w", ErrInvalidVMA, bit, entry.DevID, entry.ClusterNum, blkErr)
				}
				stats.DataBlocks++
				stats.DataBytes += BlockSize
			}
			stats.Clusters++
			if err := onCluster(DecodedCluster{
				DevID:      entry.DevID,
				ClusterNum: entry.ClusterNum,
				Offset:     offset,
				Mask:       entry.Mask,
				IsZero:     false,
				Data:       cluster,
			}); err != nil {
				return stats, err
			}
		}
		stats.Extents++
	}
}

// DecodeArchive inspects the main VMA header and then decodes all following VMAE extents
// from r without requiring an external `vma` binary.
func DecodeArchive(r io.Reader, opts DecodeOptions, onCluster func(DecodedCluster) error) (ArchiveInfo, DecodeStats, error) {
	info, err := InspectArchive(r)
	if err != nil {
		return ArchiveInfo{}, DecodeStats{}, err
	}
	if strings.TrimSpace(opts.ExpectedUUID) == "" {
		opts.ExpectedUUID = info.Header.UUID
	}
	stats, err := DecodeExtentStream(r, info.Devices, opts, onCluster)
	return info, stats, err
}

func formatVMAUUID(uuidBytes []byte) string {
	return fmt.Sprintf("%x-%x-%x-%x-%x",
		uuidBytes[0:4], uuidBytes[4:6], uuidBytes[6:8], uuidBytes[8:10], uuidBytes[10:16])
}
