package cluster

import (
	"context"
	"testing"
	"time"

	"github.com/sparkve/sparkved/internal/agent"
	"github.com/sparkve/sparkved/internal/opsanalytics"
)

func TestClusterCollectorStandaloneNA(t *testing.T) {
	t.Parallel()
	c := NewCollector(Sources{
		Mode: func() string { return "standalone" },
		CorosyncQuorum: func() agent.CorosyncQuorum {
			t.Fatal("must not probe corosync in standalone mode")
			return agent.CorosyncQuorum{}
		},
	})
	snap, err := c.Collect(context.Background(), opsanalytics.CollectRequest{
		Domain: opsanalytics.DomainCluster,
		NodeID: "sve-solo",
		Window: "1h",
	})
	if err != nil {
		t.Fatalf("Collect failed: %v", err)
	}
	if snap.Availability != opsanalytics.AvailabilityStandaloneNA {
		t.Fatalf("expected standalone_na, got %q", snap.Availability)
	}
	if len(snap.Series) != 0 || len(snap.Summary) != 0 {
		t.Fatalf("expected empty series/summary for standalone_na, got %+v", snap)
	}
	rep, err := c.Analyze(snap)
	if err != nil || rep.Availability != opsanalytics.AvailabilityStandaloneNA || len(rep.Findings) != 0 {
		t.Fatalf("unexpected standalone_na report: %+v err=%v", rep, err)
	}
}

func TestClusterCollectorUnavailable(t *testing.T) {
	t.Parallel()
	c := NewCollector(Sources{
		Mode:           func() string { return "cluster" },
		CorosyncQuorum: func() agent.CorosyncQuorum { return agent.CorosyncQuorum{Available: false} },
		CorosyncLinks:  func(context.Context) (KnetLinkMetrics, bool) { return KnetLinkMetrics{}, false },
		EtcdHealth:     func() agent.EtcdHealth { return agent.EtcdHealth{Configured: false} },
		PeerNodes:      func() []agent.ClusterNodeView { return nil },
		PeerStats:      func() []agent.PeerProbeStat { return nil },
		LocalNode:      func() (agent.ClusterNodeView, bool) { return agent.ClusterNodeView{}, false },
		FenceEvents:    func(context.Context) (FenceEventStats, bool) { return FenceEventStats{}, false },
	})
	snap, err := c.Collect(context.Background(), opsanalytics.CollectRequest{Domain: opsanalytics.DomainCluster})
	if err != nil {
		t.Fatalf("Collect failed: %v", err)
	}
	if snap.Availability != opsanalytics.AvailabilityUnavailable {
		t.Fatalf("expected unavailable, got %q", snap.Availability)
	}
	if len(snap.Series) != 0 {
		t.Fatalf("expected zero fake metrics when unavailable, got %+v", snap.Series)
	}
	rep, err := c.Analyze(snap)
	if err != nil || rep.Availability != opsanalytics.AvailabilityUnavailable || len(rep.Findings) != 0 {
		t.Fatalf("unexpected unavailable report: %+v err=%v", rep, err)
	}
}

func TestClusterCollectorAvailableAndFindings(t *testing.T) {
	t.Parallel()
	fixedNow := time.Date(2027, 1, 2, 10, 0, 0, 0, time.UTC)
	c := NewCollector(Sources{
		Mode: func() string { return "cluster" },
		CorosyncQuorum: func() agent.CorosyncQuorum {
			return agent.CorosyncQuorum{
				Available:     true,
				Quorate:       true,
				Nodes:         3,
				ExpectedVotes: 3,
				TotalVotes:    2,
				Quorum:        2,
				RingID:        "1.20",
			}
		},
		CorosyncLinks: func(context.Context) (KnetLinkMetrics, bool) {
			return KnetLinkMetrics{
				LinksTotal:    2,
				LinksUp:       2,
				RTTAvgMs:      25.5,
				RTTMinMs:      10.0,
				RTTMaxMs:      41.0,
				HasRTT:        true,
				JitterMs:      15.5,
				HasJitter:     true,
				PacketLossPct: 2.0,
				HasLoss:       true,
			}, true
		},
		EtcdHealth: func() agent.EtcdHealth {
			return agent.EtcdHealth{
				Configured: true,
				Total:      3,
				Healthy:    2,
				Unhealthy:  []string{"https://10.200.0.103:2379"},
				TLSMode:    "mtls-tls1.3",
			}
		},
		LocalNode: func() (agent.ClusterNodeView, bool) {
			return agent.ClusterNodeView{Hostname: "node1", CPUCores: 16, MemoryTotalGB: 64, MemoryUsedGB: 50}, true
		},
		PeerNodes: func() []agent.ClusterNodeView {
			return []agent.ClusterNodeView{
				{Hostname: "node2", CPUCores: 16, MemoryTotalGB: 64, MemoryUsedGB: 40},
			}
		},
		PeerStats: func() []agent.PeerProbeStat {
			return []agent.PeerProbeStat{
				{Endpoint: "https://10.200.0.102:8080", Hostname: "node2", Reachable: true, LatencyMs: 4.2, Transitions: 4},
			}
		},
		FenceEvents: func(context.Context) (FenceEventStats, bool) {
			return FenceEventStats{Total: 2, Pending: 0, Failed: 1}, true
		},
		Now: func() time.Time { return fixedNow },
	})

	snap, err := c.Collect(context.Background(), opsanalytics.CollectRequest{
		Domain: opsanalytics.DomainCluster,
		NodeID: "node1",
		Window: "1h",
	})
	if err != nil {
		t.Fatalf("Collect failed: %v", err)
	}
	if snap.Availability != opsanalytics.AvailabilityAvailable {
		t.Fatalf("expected available, got %q (%s)", snap.Availability, snap.Reason)
	}
	if sat, ok := snap.Summary["nPlusOneSatisfied"].(bool); !ok || sat {
		t.Fatalf("expected N+1 deficit, got %v", snap.Summary["nPlusOneSatisfied"])
	}
	if flap, ok := snap.Summary["flappingPeersCount"].(int); !ok || flap != 1 {
		t.Fatalf("expected 1 flapping peer, got %v", snap.Summary["flappingPeersCount"])
	}

	rep, err := c.Analyze(snap)
	if err != nil {
		t.Fatalf("Analyze failed: %v", err)
	}
	codes := make(map[string]bool, len(rep.Findings))
	for _, f := range rep.Findings {
		codes[f.Code] = true
	}
	for _, want := range []string{
		"CLUSTER_QUORUM_MARGIN_THIN",
		"KNET_RTT_HIGH",
		"KNET_PACKET_LOSS_HIGH",
		"KNET_JITTER_HIGH",
		"ETCD_ENDPOINT_UNHEALTHY",
		"HA_FENCE_FAILURE",
		"CLUSTER_N_PLUS_ONE_DEFICIT",
		"CLUSTER_PEER_FLAPPING",
		"CLUSTER_SPLIT_BRAIN_RISK_CRITICAL",
	} {
		if !codes[want] {
			t.Fatalf("expected finding %q, got %v", want, codes)
		}
	}

	// Verify Collector integrates cleanly with opsanalytics.Registry.
	reg := opsanalytics.NewRegistry()
	if err := reg.Register(opsanalytics.DomainCluster, c); err != nil {
		t.Fatalf("Register failed: %v", err)
	}
}

func TestParseKnetAndFenceOutputs(t *testing.T) {
	t.Parallel()
	knetRaw := `stats.knet.node1.link0.connected (u8) = 1
stats.knet.node1.link0.latency_ave (u32) = 1200
stats.knet.node1.link0.latency_min (u32) = 800
stats.knet.node1.link0.latency_max (u32) = 2400
stats.knet.node1.link0.tx_data_packets (u64) = 1000
stats.knet.node1.link0.tx_data_retries (u64) = 15
`
	m, ok := ParseKnetStatsOutput(knetRaw)
	if !ok || m.LinksTotal != 1 || m.LinksUp != 1 || !m.HasRTT || !m.HasJitter || !m.HasLoss {
		t.Fatalf("unexpected knet metrics: %+v ok=%v", m, ok)
	}
	if m.RTTAvgMs != 1.2 || m.JitterMs != 0.8 || m.PacketLossPct != 1.5 {
		t.Fatalf("unexpected knet values: %+v", m)
	}
	if _, ok := ParseKnetStatsOutput("unrelated output"); ok {
		t.Fatal("expected ok=false for empty/unrelated knet output")
	}

	fStats := ParseFenceJournalOutput("HA FencingPending node-2\nSTONITH fence failed timeout\nnormal line")
	if fStats.Total != 2 || fStats.Pending != 1 || fStats.Failed != 1 {
		t.Fatalf("unexpected fence stats: %+v", fStats)
	}
}
