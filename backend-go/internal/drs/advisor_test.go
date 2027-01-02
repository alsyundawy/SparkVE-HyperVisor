package drs

import "testing"

func TestRecommendMaintenanceEvacuationAndBalance(t *testing.T) {
	nodes := []NodeState{
		{ID: "n1", Hostname: "node1", Status: "maintenance", CPUCores: 16, CPUPercent: 20, MemoryTotalGB: 64, MemoryUsedGB: 16},
		{ID: "n2", Hostname: "node2", Status: "online", CPUCores: 16, CPUPercent: 20, MemoryTotalGB: 64, MemoryUsedGB: 40},
		{ID: "n3", Hostname: "node3", Status: "online", CPUCores: 16, CPUPercent: 15, MemoryTotalGB: 64, MemoryUsedGB: 10},
	}
	vms := []VMState{
		{ID: "vm1", Name: "db-primary", NodeID: "n1", Status: "running", VCPUs: 4, MemoryGB: 16, AntiAffTag: "db"},
		{ID: "vm2", Name: "db-replica", NodeID: "n3", Status: "running", VCPUs: 4, MemoryGB: 16, AntiAffTag: "db"},
	}

	rep := Recommend(nodes, vms)
	if rep.Mode != "advisory" || rep.Balanced || len(rep.Recommendations) != 1 {
		t.Fatalf("unexpected report: %+v", rep)
	}
	rec := rep.Recommendations[0]
	// Anti-affinity must steer db-primary away from node3 where db-replica already runs.
	if rec.ToNode != "node2" || rec.Priority != "high" {
		t.Fatalf("expected high-priority move to node2 honoring anti-affinity, got %+v", rec)
	}
}

func TestRecommendBalancedClusterNoOps(t *testing.T) {
	nodes := []NodeState{
		{ID: "n1", Hostname: "node1", Status: "online", CPUCores: 16, CPUPercent: 30, MemoryTotalGB: 64, MemoryUsedGB: 20},
		{ID: "n2", Hostname: "node2", Status: "online", CPUCores: 16, CPUPercent: 28, MemoryTotalGB: 64, MemoryUsedGB: 18},
	}
	vms := []VMState{
		{ID: "vm1", Name: "web-01", NodeID: "n1", Status: "running", VCPUs: 2, MemoryGB: 4},
	}
	rep := Recommend(nodes, vms)
	if !rep.Balanced || len(rep.Recommendations) != 0 {
		t.Fatalf("expected balanced cluster with 0 recommendations, got %+v", rep)
	}
}
