package iommu

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCheckIsolation(t *testing.T) {
	tmp := t.TempDir()
	devDir := filepath.Join(tmp, "bus", "pci", "devices", "0000:01:00.0")
	grpDir := filepath.Join(tmp, "kernel", "iommu_groups", "12", "devices")
	if err := os.MkdirAll(devDir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(grpDir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(tmp, "kernel", "iommu_groups", "12"), filepath.Join(devDir, "iommu_group")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(grpDir, "0000:01:00.0"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	rep, err := CheckIsolation(tmp, "0000:01:00.0")
	if err != nil || !rep.Isolated || rep.Group != "12" {
		t.Fatalf("expected isolated group 12: %v %+v", err, rep)
	}
	if err := os.WriteFile(filepath.Join(grpDir, "0000:01:00.1"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	rep2, err := CheckIsolation(tmp, "0000:01:00.0")
	if err != nil || rep2.Isolated || len(rep2.Members) != 2 {
		t.Fatalf("expected shared group warning: %v %+v", err, rep2)
	}
	if _, err := ValidateBDF("../etc/passwd"); err == nil {
		t.Fatal("expected invalid BDF rejection")
	}
}
