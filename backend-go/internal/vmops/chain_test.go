package vmops

import "testing"

func TestSnapshotChainAndHotplug(t *testing.T) {
	chain := []SnapshotNode{
		{ID: "s1"},
		{ID: "s2", ParentID: "s1"},
		{ID: "s3", ParentID: "s2"},
	}
	if err := ValidateChain(chain); err != nil {
		t.Fatalf("valid chain rejected: %v", err)
	}
	if err := CanDeleteSnapshot(chain, "s1", false); err == nil {
		t.Fatal("expected child dependency block")
	}
	if err := CanDeleteSnapshot(chain, "s1", true); err != nil {
		t.Fatalf("merge delete rejected: %v", err)
	}
	if err := ValidateChain([]SnapshotNode{{ID: "a", ParentID: "b"}, {ID: "b", ParentID: "a"}}); err == nil {
		t.Fatal("expected cycle detection")
	}
	if err := ValidateHotplug(HotplugRequest{CurrentVCPUs: 4, MaxVCPUs: 8, TargetVCPUs: 6, CurrentMemGB: 8, MaxMemGB: 32, TargetMemGB: 16}); err != nil {
		t.Fatalf("valid hotplug rejected: %v", err)
	}
	if err := ValidateHotplug(HotplugRequest{CurrentVCPUs: 4, MaxVCPUs: 8, TargetVCPUs: 2, CurrentMemGB: 8, MaxMemGB: 32, TargetMemGB: 16}); err == nil {
		t.Fatal("expected live shrink rejection")
	}
}
