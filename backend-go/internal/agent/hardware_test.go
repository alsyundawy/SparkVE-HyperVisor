package agent

import (
	"os"
	"path/filepath"
	"testing"
)

func TestProbeHardwareInventoryFromSyntheticSysfs(t *testing.T) {
	root := t.TempDir()
	mustMkdir := func(rel string) string {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(p, 0o750); err != nil {
			t.Fatal(err)
		}
		return p
	}
	mustWrite := func(rel, content string) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	mustMkdir("devices/system/node/node0")
	mustMkdir("devices/system/node/node1")
	mustMkdir("kernel/iommu_groups/12")
	mustMkdir("class/tpm/tpm0")
	mustWrite("kernel/mm/hugepages/hugepages-2048kB/nr_hugepages", "1024\n")
	mustWrite("kernel/mm/hugepages/hugepages-2048kB/free_hugepages", "512\n")
	mustWrite("bus/pci/devices/0000:01:00.0/class", "0x030000\n")
	mustWrite("bus/pci/devices/0000:01:00.0/vendor", "0x10de\n")
	mustWrite("bus/pci/devices/0000:01:00.0/device", "0x2684\n")
	if err := os.Symlink("/sys/kernel/iommu_groups/12", filepath.Join(root, "bus/pci/devices/0000:01:00.0/iommu_group")); err != nil {
		t.Fatal(err)
	}
	mustWrite("bus/pci/devices/0000:00:1f.0/class", "0x060100\n")

	inv := probeHardwareInventoryFromRoot(root)
	if inv.NUMANodes != 2 || !inv.IOMMUEnabled || inv.IOMMUGroupCount != 1 {
		t.Fatalf("unexpected NUMA/IOMMU inventory: %+v", inv)
	}
	if inv.HugePagesTotal != 1024 || inv.HugePagesFree != 512 || !inv.TPMPresent {
		t.Fatalf("unexpected hugepages/TPM inventory: %+v", inv)
	}
	if inv.PCIDeviceCount != 2 || len(inv.GPUDevices) != 1 || inv.GPUDevices[0].IOMMUGroup != "12" {
		t.Fatalf("unexpected PCI/GPU inventory: %+v", inv)
	}
}
