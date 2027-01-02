package kvm

import (
	"slices"
	"strings"
	"testing"

	"github.com/sparkve/sparkved/internal/models"
)

func TestBuildQEMUArgsValidAndTraversalRejected(t *testing.T) {
	valid := models.VMInstance{
		ID:          "vm-101",
		VMID:        101,
		Name:        "deb13-api-01",
		OSType:      "Debian 13",
		DiskFormat:  "rbd",
		StoragePool: "rbd-pool",
		MACAddress:  "52:54:00:3A:10:01",
		VCPUs:       4,
		MemoryGB:    8,
		TPM2Enabled: true,
		UEFI:        true,
		CloudInit:   true,
	}
	args, err := BuildQEMUArgs(valid)
	if err != nil {
		t.Fatalf("expected valid args, got error: %v", err)
	}
	if !slices.Contains(args, "unix:/run/sparkve/qmp/vm-101.sock,server=on,wait=off") {
		t.Fatalf("expected modern QMP server=on,wait=off flag, got %v", args)
	}
	if !slices.Contains(args, "if=virtio,cache=none,aio=io_uring,format=raw,file=rbd:rbd-pool/vm-101") {
		t.Fatalf("expected Ceph RBD drive URI, got %v", args)
	}
	if !slices.Contains(args, "if=pflash,format=raw,file=/var/lib/sparkve/nvram/vm-101_VARS.fd") {
		t.Fatalf("expected writable OVMF NVRAM pflash drive, got %v", args)
	}
	if !slices.Contains(args, "host") {
		t.Fatalf("expected plain host CPU model for Linux guest, got %v", args)
	}

	winVM := valid
	winVM.OSType = "Windows Server 2025"
	winArgs, err := BuildQEMUArgs(winVM)
	if err != nil {
		t.Fatalf("expected valid Windows args, got error: %v", err)
	}
	foundHV := false
	for _, a := range winArgs {
		if strings.Contains(a, "hv_relaxed") {
			foundHV = true
			break
		}
	}
	if !foundHV {
		t.Fatalf("expected Hyper-V enlightenments for Windows guest, got %v", winArgs)
	}

	badPool := valid
	badPool.StoragePool = "../etc"
	if _, err := BuildQEMUArgs(badPool); err == nil {
		t.Fatalf("expected traversal RBD storage pool to be rejected")
	}

	traversal := valid
	traversal.ID = "../../etc/passwd"
	if _, err := BuildQEMUArgs(traversal); err == nil {
		t.Fatalf("expected path traversal ID to be rejected")
	}

	dotID := valid
	dotID.ID = "vm..101"
	if _, err := BuildQEMUArgs(dotID); err == nil {
		t.Fatalf("expected double-dot ID to be rejected")
	}

	badMAC := valid
	badMAC.MACAddress = "not-a-mac"
	if _, err := BuildQEMUArgs(badMAC); err == nil {
		t.Fatalf("expected invalid MAC to be rejected")
	}

	badVMID := valid
	badVMID.VMID = 0
	if _, err := BuildQEMUArgs(badVMID); err == nil {
		t.Fatalf("expected zero VMID to be rejected")
	}

	badVLAN := valid
	badVLAN.VLAN = 5000
	if _, err := BuildQEMUArgs(badVLAN); err == nil {
		t.Fatalf("expected out-of-range VLAN to be rejected")
	}

	// CVE-2026-137688 mitigation: DisableVhostNet removes vhost=on
	noVhostArgs, err := BuildQEMUArgsWithOptions(valid, QEMUOptions{DisableVhostNet: true})
	if err != nil {
		t.Fatalf("expected valid args without vhost, got error: %v", err)
	}
	for _, a := range noVhostArgs {
		if strings.Contains(a, "vhost=on") {
			t.Fatalf("expected vhost=on omitted when DisableVhostNet=true, got %v", noVhostArgs)
		}
	}

	// Profile D/I/K: virtio-scsi + Secure Boot + multiqueue + DisableBalloon + USBTablet + ISO
	sqlArgs, err := BuildQEMUArgsWithOptions(winVM, QEMUOptions{
		DiskBus:        "virtio-scsi",
		SecureBoot:     true,
		DisableBalloon: true,
		Multiqueue:     4,
		USBTablet:      true,
		ISOFile:        "virtio-win-0.1.302.iso",
	})
	if err != nil {
		t.Fatalf("expected valid Profile I args, got error: %v", err)
	}
	if slices.Contains(sqlArgs, "virtio-balloon-pci") {
		t.Fatal("expected virtio-balloon-pci omitted when DisableBalloon=true")
	}
	if !slices.Contains(sqlArgs, "virtio-scsi-pci,id=scsi0") ||
		!slices.Contains(sqlArgs, "if=pflash,format=raw,readonly=on,file=/usr/share/OVMF/OVMF_CODE_4M.secboot.fd") ||
		!slices.Contains(sqlArgs, "usb-tablet") ||
		!slices.Contains(sqlArgs, "type=q35,accel=kvm,kernel-irqchip=on,smm=on") {
		t.Fatalf("missing expected Profile I flags in %v", sqlArgs)
	}
	if _, err := BuildQEMUArgsWithOptions(valid, QEMUOptions{ISOFile: "../evil.iso"}); err == nil {
		t.Fatal("expected traversal ISO filename to be rejected")
	}
	if _, err := BuildQEMUArgsWithOptions(valid, QEMUOptions{DiskBus: "floppy"}); err == nil {
		t.Fatal("expected invalid disk bus to be rejected")
	}

	splashArgs, err := BuildQEMUArgsWithOptions(valid, QEMUOptions{BootSplashFile: "/var/lib/sparkve/sparkve-bootsplash.bmp"})
	if err != nil {
		t.Fatalf("expected valid bootsplash args, got error: %v", err)
	}
	if !slices.Contains(splashArgs, "type=1,manufacturer=SparkVE-HyperVisor,product=SparkVE-KVM") ||
		!slices.Contains(splashArgs, "name=opt/bootsplash.bmp,file=/var/lib/sparkve/sparkve-bootsplash.bmp") {
		t.Fatalf("missing SMBIOS/bootsplash args in %v", splashArgs)
	}
	if _, err := BuildQEMUArgsWithOptions(valid, QEMUOptions{BootSplashFile: "/var/lib/sparkve/bad,path.bmp"}); err == nil {
		t.Fatal("expected comma in bootsplash path to be rejected")
	}
}
