// Package vmops — QMP hotplug command builders and production disk format guards.
package vmops

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
)

const (
	// MinHotplugMemMB is the smallest permitted live PC-DIMM memory slot (256 MiB).
	MinHotplugMemMB = 256
	// MaxHotplugMemMB is the largest permitted live PC-DIMM memory slot (2 TiB).
	MaxHotplugMemMB = 2048 * 1024
	// HotplugMemAlignMB is the required PC-DIMM slot size alignment (128 MiB).
	HotplugMemAlignMB = 128

	// MinHotplugDiskGB is the smallest permitted hotplugged disk volume (1 GiB).
	MinHotplugDiskGB = 1
	// MaxHotplugDiskGB is the largest permitted hotplugged disk volume (64 TiB).
	MaxHotplugDiskGB = 65536
)

var (
	validQMPDeviceID = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_-]{1,31}$`)
	validTapIfname   = regexp.MustCompile(`^[a-zA-Z0-9._-]{1,15}$`)
	validQMPMAC      = regexp.MustCompile(`^[0-9a-fA-F]{2}(:[0-9a-fA-F]{2}){5}$`)
	validRBDRef      = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,62}/[a-zA-Z0-9][a-zA-Z0-9._-]{0,62}$`)
)

// QMPCommand models a structured QEMU Monitor Protocol command payload (no shell strings).
type QMPCommand struct {
	Execute   string         `json:"execute"`
	Arguments map[string]any `json:"arguments,omitempty"`
}

// DiskHotplugSpec describes a live block device attach request.
type DiskHotplugSpec struct {
	NodeName     string `json:"nodeName"`
	DeviceID     string `json:"deviceId"`
	SourcePath   string `json:"sourcePath"`
	Format       string `json:"format"`
	SizeGB       int    `json:"sizeGb"`
	Bus          string `json:"bus,omitempty"` // virtio-blk-pci | virtio-scsi
	ReadOnly     bool   `json:"readOnly,omitempty"`
	DiscardUnmap bool   `json:"discardUnmap,omitempty"`
}

// NICHotplugSpec describes a live network interface attach request.
type NICHotplugSpec struct {
	NetdevID  string `json:"netdevId"`
	DeviceID  string `json:"deviceId"`
	TapIfname string `json:"tapIfname"`
	MAC       string `json:"mac"`
	Model     string `json:"model,omitempty"` // virtio-net-pci | e1000e
}

// ValidateProductionDiskFormat permits qcow2, raw, and rbd for live production volumes and
// explicitly rejects vmdk as import-only.
func ValidateProductionDiskFormat(format string) error {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "qcow2", "raw", "rbd":
		return nil
	case "vmdk":
		return errors.New("vmdk is import-only and cannot be used for live production volumes; convert to qcow2, raw, or rbd")
	default:
		return fmt.Errorf("unsupported production disk format %q; allowed: qcow2, raw, rbd", format)
	}
}

// BuildQMPCPUHotplug constructs a safe device_add command for a single hotplugged vCPU.
func BuildQMPCPUHotplug(deviceID string, socketID, coreID, threadID int) (QMPCommand, error) {
	if !validQMPDeviceID.MatchString(deviceID) {
		return QMPCommand{}, errors.New("invalid CPU deviceId")
	}
	if socketID < 0 || socketID > 64 || coreID < 0 || coreID > 255 || threadID < 0 || threadID > 7 {
		return QMPCommand{}, errors.New("CPU topology coordinates out of bounds")
	}
	return QMPCommand{
		Execute: "device_add",
		Arguments: map[string]any{
			"driver":    "host-x86_64-cpu",
			"id":        deviceID,
			"socket-id": socketID,
			"core-id":   coreID,
			"thread-id": threadID,
		},
	}, nil
}

// BuildQMPMemoryHotplug constructs object-add + device_add (pc-dimm) commands with 128 MiB alignment.
func BuildQMPMemoryHotplug(memdevID, dimmID string, sizeMB, numaNode int) ([]QMPCommand, error) {
	if !validQMPDeviceID.MatchString(memdevID) || !validQMPDeviceID.MatchString(dimmID) || memdevID == dimmID {
		return nil, errors.New("invalid or duplicate memory device identifiers")
	}
	if sizeMB < MinHotplugMemMB || sizeMB > MaxHotplugMemMB || sizeMB%HotplugMemAlignMB != 0 {
		return nil, fmt.Errorf("sizeMB must be aligned to %d MiB within %d..%d", HotplugMemAlignMB, MinHotplugMemMB, MaxHotplugMemMB)
	}
	if numaNode < 0 || numaNode > 15 {
		return nil, errors.New("numaNode out of bounds (0..15)")
	}
	return []QMPCommand{
		{
			Execute: "object-add",
			Arguments: map[string]any{
				"qom-type": "memory-backend-ram",
				"id":       memdevID,
				"size":     int64(sizeMB) * 1024 * 1024,
			},
		},
		{
			Execute: "device_add",
			Arguments: map[string]any{
				"driver": "pc-dimm",
				"id":     dimmID,
				"memdev": memdevID,
				"node":   numaNode,
			},
		},
	}, nil
}

// BuildQMPDiskHotplug constructs blockdev-add + device_add commands after enforcing the
// production disk format guard (qcow2/raw/rbd only; vmdk rejected as import-only).
func BuildQMPDiskHotplug(spec DiskHotplugSpec) ([]QMPCommand, error) {
	if err := ValidateProductionDiskFormat(spec.Format); err != nil {
		return nil, err
	}
	if !validQMPDeviceID.MatchString(spec.NodeName) || !validQMPDeviceID.MatchString(spec.DeviceID) || spec.NodeName == spec.DeviceID {
		return nil, errors.New("invalid or duplicate disk nodeName/deviceId")
	}
	if spec.SizeGB < MinHotplugDiskGB || spec.SizeGB > MaxHotplugDiskGB {
		return nil, fmt.Errorf("sizeGb out of bounds (%d..%d)", MinHotplugDiskGB, MaxHotplugDiskGB)
	}
	bus := strings.TrimSpace(spec.Bus)
	if bus == "" {
		bus = "virtio-blk-pci"
	}
	if bus != "virtio-blk-pci" && bus != "virtio-scsi" {
		return nil, errors.New("unsupported disk bus; allowed: virtio-blk-pci, virtio-scsi")
	}

	normFmt := strings.ToLower(strings.TrimSpace(spec.Format))
	src := strings.TrimSpace(spec.SourcePath)
	blockArgs := map[string]any{
		"node-name": spec.NodeName,
		"read-only": spec.ReadOnly,
	}
	if spec.DiscardUnmap {
		blockArgs["discard"] = "unmap"
	}

	if normFmt == "rbd" {
		if !validRBDRef.MatchString(src) || strings.Contains(src, "..") {
			return nil, errors.New("rbd sourcePath must be a valid pool/image reference")
		}
		parts := strings.SplitN(src, "/", 2)
		blockArgs["driver"] = "rbd"
		blockArgs["pool"] = parts[0]
		blockArgs["image"] = parts[1]
	} else {
		if src == "" || strings.Contains(src, "..") || strings.ContainsAny(src, "\r\n\x00") || !filepath.IsAbs(src) {
			return nil, errors.New("sourcePath must be an absolute path without traversal or control characters")
		}
		blockArgs["driver"] = normFmt
		blockArgs["file"] = map[string]any{
			"driver":   "file",
			"filename": src,
		}
	}

	devDriver := bus
	if bus == "virtio-scsi" {
		devDriver = "scsi-hd"
	}
	return []QMPCommand{
		{Execute: "blockdev-add", Arguments: blockArgs},
		{
			Execute: "device_add",
			Arguments: map[string]any{
				"driver": devDriver,
				"id":     spec.DeviceID,
				"drive":  spec.NodeName,
			},
		},
	}, nil
}

// BuildQMPNICHotplug constructs netdev_add + device_add commands for live NIC attach.
func BuildQMPNICHotplug(spec NICHotplugSpec) ([]QMPCommand, error) {
	if !validQMPDeviceID.MatchString(spec.NetdevID) || !validQMPDeviceID.MatchString(spec.DeviceID) || spec.NetdevID == spec.DeviceID {
		return nil, errors.New("invalid or duplicate netdevId/deviceId")
	}
	if !validTapIfname.MatchString(spec.TapIfname) || strings.Contains(spec.TapIfname, "..") {
		return nil, errors.New("invalid tap interface name")
	}
	if !validQMPMAC.MatchString(spec.MAC) {
		return nil, errors.New("invalid MAC address")
	}
	model := strings.TrimSpace(spec.Model)
	if model == "" {
		model = "virtio-net-pci"
	}
	if model != "virtio-net-pci" && model != "e1000e" {
		return nil, errors.New("unsupported NIC model; allowed: virtio-net-pci, e1000e")
	}
	return []QMPCommand{
		{
			Execute: "netdev_add",
			Arguments: map[string]any{
				"type":       "tap",
				"id":         spec.NetdevID,
				"ifname":     spec.TapIfname,
				"script":     "no",
				"downscript": "no",
			},
		},
		{
			Execute: "device_add",
			Arguments: map[string]any{
				"driver": model,
				"id":     spec.DeviceID,
				"netdev": spec.NetdevID,
				"mac":    strings.ToLower(spec.MAC),
			},
		},
	}, nil
}

// BuildQMPDeviceDel constructs a validated device_del command for safe hot-unplug.
func BuildQMPDeviceDel(deviceID string) (QMPCommand, error) {
	if !validQMPDeviceID.MatchString(deviceID) {
		return QMPCommand{}, errors.New("invalid deviceId")
	}
	return QMPCommand{
		Execute:   "device_del",
		Arguments: map[string]any{"id": deviceID},
	}, nil
}
