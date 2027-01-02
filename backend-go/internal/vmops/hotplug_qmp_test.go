package vmops

import (
	"strings"
	"testing"
)

func TestValidateProductionDiskFormat(t *testing.T) {
	for _, okFmt := range []string{"qcow2", "QCOW2", "raw", "rbd"} {
		if err := ValidateProductionDiskFormat(okFmt); err != nil {
			t.Fatalf("expected format %q allowed, got %v", okFmt, err)
		}
	}
	if err := ValidateProductionDiskFormat("vmdk"); err == nil || !strings.Contains(err.Error(), "import-only") {
		t.Fatalf("expected import-only rejection for vmdk, got %v", err)
	}
	if err := ValidateProductionDiskFormat("vhdx"); err == nil {
		t.Fatal("expected unsupported format rejection for vhdx")
	}
}

func TestBuildQMPHotplugHelpers(t *testing.T) {
	cpuCmd, err := BuildQMPCPUHotplug("cpu4", 0, 4, 0)
	if err != nil || cpuCmd.Execute != "device_add" {
		t.Fatalf("unexpected CPU QMP command: %+v err=%v", cpuCmd, err)
	}
	if _, err := BuildQMPCPUHotplug("cpu;bad", 0, 1, 0); err == nil {
		t.Fatal("expected unsafe deviceId rejection")
	}

	memCmds, err := BuildQMPMemoryHotplug("mem1", "dimm1", 1024, 0)
	if err != nil || len(memCmds) != 2 || memCmds[0].Execute != "object-add" || memCmds[1].Execute != "device_add" {
		t.Fatalf("unexpected memory QMP commands: %+v err=%v", memCmds, err)
	}
	if _, err := BuildQMPMemoryHotplug("mem1", "dimm1", 300, 0); err == nil {
		t.Fatal("expected unaligned memory size rejection")
	}

	diskCmds, err := BuildQMPDiskHotplug(DiskHotplugSpec{
		NodeName:     "blk1",
		DeviceID:     "virtio1",
		SourcePath:   "/var/lib/sparkve/images/data1.qcow2",
		Format:       "qcow2",
		SizeGB:       100,
		DiscardUnmap: true,
	})
	if err != nil || len(diskCmds) != 2 || diskCmds[0].Execute != "blockdev-add" {
		t.Fatalf("unexpected qcow2 disk QMP commands: %+v err=%v", diskCmds, err)
	}
	rbdCmds, err := BuildQMPDiskHotplug(DiskHotplugSpec{
		NodeName:   "rbd1",
		DeviceID:   "virtio2",
		SourcePath: "sparkve-rbd/vm-101-data",
		Format:     "rbd",
		SizeGB:     50,
		Bus:        "virtio-scsi",
	})
	if err != nil || len(rbdCmds) != 2 || rbdCmds[1].Arguments["driver"] != "scsi-hd" {
		t.Fatalf("unexpected rbd disk QMP commands: %+v err=%v", rbdCmds, err)
	}
	if _, err := BuildQMPDiskHotplug(DiskHotplugSpec{
		NodeName:   "vmdk1",
		DeviceID:   "virtio3",
		SourcePath: "/var/lib/sparkve/import/legacy.vmdk",
		Format:     "vmdk",
		SizeGB:     40,
	}); err == nil || !strings.Contains(err.Error(), "import-only") {
		t.Fatalf("expected vmdk hotplug rejection, got %v", err)
	}

	nicCmds, err := BuildQMPNICHotplug(NICHotplugSpec{
		NetdevID:  "net1",
		DeviceID:  "nic1",
		TapIfname: "tap101i1",
		MAC:       "52:54:00:AB:CD:01",
	})
	if err != nil || len(nicCmds) != 2 || nicCmds[0].Execute != "netdev_add" {
		t.Fatalf("unexpected NIC QMP commands: %+v err=%v", nicCmds, err)
	}
	if delCmd, err := BuildQMPDeviceDel("nic1"); err != nil || delCmd.Execute != "device_del" {
		t.Fatalf("unexpected device_del command: %+v err=%v", delCmd, err)
	}
}
