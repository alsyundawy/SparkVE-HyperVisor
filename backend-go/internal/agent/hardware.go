// Package agent — extended Linux sysfs hardware discovery (NUMA, IOMMU, hugepages, PCI/GPU, TPM).
package agent

import (
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// PCIDevice represents a real PCI function discovered from sysfs.
type PCIDevice struct {
	Address    string `json:"address"`
	VendorID   string `json:"vendorId"`
	DeviceID   string `json:"deviceId"`
	ClassCode  string `json:"classCode"`
	Driver     string `json:"driver,omitempty"`
	IOMMUGroup string `json:"iommuGroup,omitempty"`
	IsGPU      bool   `json:"isGpu"`
}

// HardwareInventory captures extended bare-metal topology probed safely from /sys.
type HardwareInventory struct {
	NUMANodes       int         `json:"numaNodes"`
	IOMMUEnabled    bool        `json:"iommuEnabled"`
	IOMMUGroupCount int         `json:"iommuGroupCount"`
	HugePagesTotal  int64       `json:"hugePagesTotal"`
	HugePagesFree   int64       `json:"hugePagesFree"`
	TPMPresent      bool        `json:"tpmPresent"`
	GPUDevices      []PCIDevice `json:"gpuDevices"`
	PCIDeviceCount  int         `json:"pciDeviceCount"`
}

// ProbeHardwareInventory reads extended hardware topology from /sys (zero fabrication).
func ProbeHardwareInventory() HardwareInventory {
	return probeHardwareInventoryFromRoot("/sys")
}

func probeHardwareInventoryFromRoot(sysRoot string) HardwareInventory {
	inv := HardwareInventory{
		GPUDevices: make([]PCIDevice, 0),
	}

	if entries, err := os.ReadDir(filepath.Join(sysRoot, "devices", "system", "node")); err == nil {
		for _, e := range entries {
			if e.IsDir() && strings.HasPrefix(e.Name(), "node") && isDigits(strings.TrimPrefix(e.Name(), "node")) {
				inv.NUMANodes++
			}
		}
	}

	if entries, err := os.ReadDir(filepath.Join(sysRoot, "kernel", "iommu_groups")); err == nil {
		count := 0
		for _, e := range entries {
			if e.IsDir() && isDigits(e.Name()) {
				count++
			}
		}
		inv.IOMMUGroupCount = count
		inv.IOMMUEnabled = count > 0
	}

	inv.HugePagesTotal = readSysInt64(filepath.Join(sysRoot, "kernel", "mm", "hugepages", "hugepages-2048kB", "nr_hugepages"))
	inv.HugePagesFree = readSysInt64(filepath.Join(sysRoot, "kernel", "mm", "hugepages", "hugepages-2048kB", "free_hugepages"))

	if entries, err := os.ReadDir(filepath.Join(sysRoot, "class", "tpm")); err == nil {
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), "tpm") {
				inv.TPMPresent = true
				break
			}
		}
	}

	pciRoot := filepath.Join(sysRoot, "bus", "pci", "devices")
	if entries, err := os.ReadDir(pciRoot); err == nil {
		sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
		inv.PCIDeviceCount = len(entries)
		for _, e := range entries {
			devDir := filepath.Join(pciRoot, e.Name())
			classCode := readSysString(filepath.Join(devDir, "class"))
			isGPU := strings.HasPrefix(classCode, "0x0300") || strings.HasPrefix(classCode, "0x0302")
			if !isGPU {
				continue
			}
			drv := ""
			if target, err := os.Readlink(filepath.Join(devDir, "driver")); err == nil {
				drv = filepath.Base(target)
			}
			grp := ""
			if target, err := os.Readlink(filepath.Join(devDir, "iommu_group")); err == nil {
				grp = filepath.Base(target)
			}
			inv.GPUDevices = append(inv.GPUDevices, PCIDevice{
				Address:    e.Name(),
				VendorID:   readSysString(filepath.Join(devDir, "vendor")),
				DeviceID:   readSysString(filepath.Join(devDir, "device")),
				ClassCode:  classCode,
				Driver:     drv,
				IOMMUGroup: grp,
				IsGPU:      true,
			})
		}
	}
	return inv
}

func readSysString(p string) string {
	raw, err := os.ReadFile(p) // #nosec G304 -- caller passes fixed sysfs root paths.
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(raw))
}

func readSysInt64(p string) int64 {
	s := readSysString(p)
	if s == "" {
		return 0
	}
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0
	}
	return v
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
