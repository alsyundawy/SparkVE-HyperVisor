package reconcile

import "testing"

func TestPlanDetectsDriftWithoutMutatingObserved(t *testing.T) {
	desired := []DesiredSpec{
		{VMID: "vm-1", Name: "web", NodeID: "node1", PowerState: "running", VCPUs: 4, MemoryGB: 8, Generation: 3},
		{VMID: "vm-2", Name: "db", NodeID: "node2", PowerState: "running", VCPUs: 8, MemoryGB: 32, Generation: 2},
		{VMID: "vm-3", Name: "idle", NodeID: "node1", PowerState: "stopped", VCPUs: 2, MemoryGB: 4, Generation: 1},
	}
	observed := []ObservedState{
		{VMID: "vm-1", Name: "web", NodeID: "node1", Status: "stopped", VCPUs: 2, MemoryGB: 8},
		{VMID: "vm-3", Name: "idle", NodeID: "node1", Status: "running", VCPUs: 2, MemoryGB: 4},
		{VMID: "vm-x", Name: "orphan", NodeID: "node3", Status: "running", VCPUs: 1, MemoryGB: 2},
	}

	actions := Plan(desired, observed)
	found := map[ActionKind]int{}
	for _, a := range actions {
		found[a.Kind]++
	}
	if found[ActionStart] != 1 || found[ActionResize] != 1 || found[ActionCreateMissing] != 1 || found[ActionStop] != 1 || found[ActionReportUnknown] != 1 {
		t.Fatalf("unexpected drift actions: %+v", actions)
	}
	if observed[0].Status != "stopped" {
		t.Fatalf("reconciler mutated observed state!")
	}
}
