package clusterops

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sparkve/sparkved/internal/opsanalytics"
	"github.com/sparkve/sparkved/internal/reconcile"
	"github.com/sparkve/sparkved/internal/upgrade"
)

func TestClusterOpsStandaloneNAAndUnavailable(t *testing.T) {
	t.Parallel()
	solo := NewCollector(Sources{
		Mode: func() string { return "standalone" },
		JoinEnroll: func(context.Context) (JoinEnrollStats, bool) {
			t.Fatal("must not probe join latency in standalone mode")
			return JoinEnrollStats{}, false
		},
	})
	snap, err := solo.Collect(context.Background(), opsanalytics.CollectRequest{Domain: opsanalytics.DomainClusterOps})
	if err != nil || snap.Availability != opsanalytics.AvailabilityStandaloneNA || len(snap.Series) != 0 {
		t.Fatalf("unexpected standalone_na snapshot: %+v err=%v", snap, err)
	}
	rep, err := solo.Analyze(snap)
	if err != nil || rep.Availability != opsanalytics.AvailabilityStandaloneNA || len(rep.Findings) != 0 {
		t.Fatalf("unexpected standalone_na report: %+v err=%v", rep, err)
	}

	unavail := NewCollector(Sources{
		Mode:              func() string { return "cluster" },
		JoinEnroll:        func(context.Context) (JoinEnrollStats, bool) { return JoinEnrollStats{}, false },
		ConfigDrift:       func(context.Context) (ConfigDriftStats, bool) { return ConfigDriftStats{}, false },
		PendingPatches:    func(context.Context) (PendingPatchStats, bool) { return PendingPatchStats{}, false },
		ClusterNodes:      func(bool) []upgrade.ClusterNode { return nil },
		PerNodeUpgradeSec: func() float64 { return 0 },
		Benchmarks:        func(context.Context) ([]BenchmarkSample, bool) { return nil, false },
	})
	uSnap, err := unavail.Collect(context.Background(), opsanalytics.CollectRequest{Domain: opsanalytics.DomainClusterOps})
	if err != nil || uSnap.Availability != opsanalytics.AvailabilityUnavailable || len(uSnap.Series) != 0 {
		t.Fatalf("unexpected unavailable snapshot: %+v err=%v", uSnap, err)
	}
	uRep, err := unavail.Analyze(uSnap)
	if err != nil || uRep.Availability != opsanalytics.AvailabilityUnavailable || len(uRep.Findings) != 0 {
		t.Fatalf("unexpected unavailable report: %+v err=%v", uRep, err)
	}
}

func TestClusterOpsAvailableCacheAndFindings(t *testing.T) {
	t.Parallel()
	var patchCalls atomic.Int32
	curTime := time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)

	c := NewCollector(Sources{
		Mode: func() string { return "cluster" },
		JoinEnroll: func(context.Context) (JoinEnrollStats, bool) {
			return JoinEnrollStats{AvgLatencyMs: 22000, MaxLatencyMs: 31000, SampleCount: 3}, true
		},
		ConfigDrift: func(context.Context) (ConfigDriftStats, bool) {
			return ComputeConfigDrift(
				[]reconcile.DesiredSpec{{VMID: "vm-1", Name: "web", NodeID: "node1", PowerState: "running", VCPUs: 4, MemoryGB: 8}},
				nil,
			), true
		},
		PendingPatches: func(context.Context) (PendingPatchStats, bool) {
			patchCalls.Add(1)
			return PendingPatchStats{
				PendingPackages: 14,
				SecurityUpdates: 3,
				CVECount:        2,
				CVECountKnown:   true,
				CheckedAt:       curTime,
			}, true
		},
		ClusterNodes: func(bool) []upgrade.ClusterNode {
			return []upgrade.ClusterNode{
				{ID: "node1", IsLeader: true, Quorate: true},
				{ID: "node2", IsLeader: false, Quorate: true},
				{ID: "node3", IsLeader: false, Quorate: true},
			}
		},
		PerNodeUpgradeSec: func() float64 { return 180 },
		Benchmarks: func(context.Context) ([]BenchmarkSample, bool) {
			return []BenchmarkSample{
				{Metric: "disk_iops", Current: 7000, Baseline: 10000, HigherIsBetter: true},
				{Metric: "net_rtt_ms", Current: 1.0, Baseline: 1.0, HigherIsBetter: false},
			}, true
		},
		PatchCacheTTL: PatchCacheTTL,
		Now:           func() time.Time { return curTime },
	})

	snap1, err := c.Collect(context.Background(), opsanalytics.CollectRequest{Domain: opsanalytics.DomainClusterOps, NodeID: "node1"})
	if err != nil {
		t.Fatalf("Collect 1 failed: %v", err)
	}
	if snap1.Availability != opsanalytics.AvailabilityAvailable {
		t.Fatalf("expected available, got %q (%s)", snap1.Availability, snap1.Reason)
	}
	if eta, ok := snap1.Summary["rollingUpgradeEtaSec"].(float64); !ok || eta != 540 {
		t.Fatalf("expected rollingUpgradeEtaSec=540, got %v", snap1.Summary["rollingUpgradeEtaSec"])
	}

	// Second call within 5m hits cache.
	curTime = curTime.Add(2 * time.Minute)
	if _, err := c.Collect(context.Background(), opsanalytics.CollectRequest{Domain: opsanalytics.DomainClusterOps, NodeID: "node1"}); err != nil {
		t.Fatalf("Collect 2 failed: %v", err)
	}
	if patchCalls.Load() != 1 {
		t.Fatalf("expected 5m patch cache hit (1 call), got %d", patchCalls.Load())
	}

	// ForceRefresh bypasses 5m cache.
	if _, err := c.Collect(context.Background(), opsanalytics.CollectRequest{Domain: opsanalytics.DomainClusterOps, NodeID: "node1", ForceRefresh: true}); err != nil {
		t.Fatalf("Collect force refresh failed: %v", err)
	}
	if patchCalls.Load() != 2 {
		t.Fatalf("expected ForceRefresh to refresh patch cache (2 calls), got %d", patchCalls.Load())
	}

	rep, err := c.Analyze(snap1)
	if err != nil {
		t.Fatalf("Analyze failed: %v", err)
	}
	codes := make(map[string]bool, len(rep.Findings))
	for _, f := range rep.Findings {
		codes[f.Code] = true
	}
	for _, want := range []string{
		"CLUSTER_JOIN_LATENCY_HIGH",
		"CLUSTER_CONFIG_DRIFT",
		"CLUSTER_PENDING_CVES",
		"CLUSTER_PENDING_SECURITY_UPDATES",
		"CLUSTER_BENCHMARK_REGRESSION",
	} {
		if !codes[want] {
			t.Fatalf("expected finding %q, got %v", want, codes)
		}
	}

	reg := opsanalytics.NewRegistry()
	if err := reg.Register(opsanalytics.DomainClusterOps, c); err != nil {
		t.Fatalf("Register failed: %v", err)
	}
}

func TestClusterOpsHelpers(t *testing.T) {
	t.Parallel()
	jStats, ok := ParseJoinLatencyJournal("ok enroll_duration_ms=1200\nok join_latency_ms: 1800.5\n")
	if !ok || jStats.SampleCount != 2 || jStats.MaxLatencyMs != 1800.5 {
		t.Fatalf("unexpected join latency stats: %+v ok=%v", jStats, ok)
	}
	if _, ok := ParseJoinLatencyJournal("no latency markers"); ok {
		t.Fatal("expected ok=false when no join latency markers exist")
	}
	if got := CountUniqueCVEs("CVE-2026-137688 cve-2026-137688 CVE-2026-144214"); got != 2 {
		t.Fatalf("expected 2 unique CVEs, got %d", got)
	}
	regs := EvaluateBenchmarkRegressions([]BenchmarkSample{
		{Metric: "write_latency_ms", Current: 12.0, Baseline: 10.0, HigherIsBetter: false},
		{Metric: "throughput_mbps", Current: 950.0, Baseline: 1000.0, HigherIsBetter: true},
	}, 10.0)
	if len(regs) != 2 || !regs[0].Regressed || regs[1].Regressed {
		t.Fatalf("unexpected benchmark regression results: %+v", regs)
	}
	est, ok := ComputeRollingUpgradeEstimate([]upgrade.ClusterNode{
		{ID: "node1", IsLeader: true, Quorate: true},
		{ID: "node2", IsLeader: false, Quorate: false},
	}, 0)
	if !ok || est.Allowed || est.ETAAvailable {
		t.Fatalf("expected blocked rolling upgrade without ETA when perNodeSec=0, got %+v", est)
	}
}
