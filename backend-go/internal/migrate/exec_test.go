package migrate

import "testing"

func TestBuildRBDAndVirtV2VCommands(t *testing.T) {
	cmd, err := BuildRBDMoveCommand("sparkve-rbd", "vm-100", "archive-rbd", "vm-100-copy")
	if err != nil || cmd.Binary != "rbd" || len(cmd.Args) != 3 {
		t.Fatalf("unexpected rbd command: %+v %v", cmd, err)
	}
	if _, err := BuildRBDMoveCommand("../etc", "vm-1", "dst", "vm-1"); err == nil {
		t.Fatal("expected traversal rejection")
	}
	v2v, err := BuildVirtV2VCommand("vpx://vcenter.example.com/DC/host", "win-app-01", "sparkve-zfs")
	if err != nil || v2v.Binary != "virt-v2v" {
		t.Fatalf("unexpected virt-v2v command: %+v %v", v2v, err)
	}
	if _, err := BuildVirtV2VCommand("qemu+tcp://host/system", "vm-1", "pool"); err == nil {
		t.Fatal("expected plaintext tcp:// rejection")
	}
	if _, err := BuildVirtV2VCommand("vpx://user:pass@vcenter.example.com/DC", "vm-1", "pool"); err == nil {
		t.Fatal("expected embedded credentials rejection")
	}
}
