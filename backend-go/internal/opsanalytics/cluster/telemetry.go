// Package cluster implements the OPERATIONS domain collector and health analyzer
// for cluster quorum, Corosync knet transport, etcd health, HA fence events,
// split-brain risk, N+1 evacuation headroom, and peer flapping detection.
package cluster

import (
	"context"
	"math"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/sparkve/sparkved/internal/agent"
	"github.com/sparkve/sparkved/internal/executil"
	"github.com/sparkve/sparkved/internal/ha"
	"github.com/sparkve/sparkved/internal/opsanalytics"
)

const (
	// DefaultFlapThreshold is the number of online/offline state transitions in the
	// observation window at or above which a peer is flagged as flapping.
	DefaultFlapThreshold = 3
	bytesPerGiB          = 1024.0 * 1024.0 * 1024.0
)

// KnetLinkMetrics captures real Corosync knet latency, packet loss, jitter, and link counters.
type KnetLinkMetrics struct {
	LinksTotal    int     `json:"linksTotal"`
	LinksUp       int     `json:"linksUp"`
	RTTAvgMs      float64 `json:"rttAvgMs"`
	RTTMinMs      float64 `json:"rttMinMs"`
	RTTMaxMs      float64 `json:"rttMaxMs"`
	HasRTT        bool    `json:"hasRtt"`
	JitterMs      float64 `json:"jitterMs"`
	HasJitter     bool    `json:"hasJitter"`
	PacketLossPct float64 `json:"packetLossPct"`
	HasLoss       bool    `json:"hasLoss"`
	TxPackets     uint64  `json:"txPackets"`
	TxRetries     uint64  `json:"txRetries"`
	RxPackets     uint64  `json:"rxPackets"`
}

// FenceEventStats captures real HA fencing event counts observed from host logs.
type FenceEventStats struct {
	Total   int `json:"total"`
	Pending int `json:"pending"`
	Failed  int `json:"failed"`
}

// Sources injects live cluster telemetry probes so unit tests run deterministically
// without mocking or fabricating data in production code.
type Sources struct {
	Mode           func() string
	CorosyncQuorum func() agent.CorosyncQuorum
	CorosyncLinks  func(ctx context.Context) (KnetLinkMetrics, bool)
	EtcdHealth     func() agent.EtcdHealth
	PeerNodes      func() []agent.ClusterNodeView
	PeerStats      func() []agent.PeerProbeStat
	LocalNode      func() (agent.ClusterNodeView, bool)
	FenceEvents    func(ctx context.Context) (FenceEventStats, bool)
	Now            func() time.Time
}

// DefaultSources binds real SparkVE agent and read-only bounded CLI probes.
func DefaultSources() Sources {
	return Sources{
		Mode:           func() string { return strings.TrimSpace(os.Getenv("SPARKVE_MODE")) },
		CorosyncQuorum: agent.ProbeCorosyncQuorum,
		CorosyncLinks:  probeCorosyncKnetLinks,
		EtcdHealth:     agent.ProbeEtcdHealth,
		PeerNodes:      agent.ProbePeerNodes,
		PeerStats:      agent.SnapshotPeerProbeStats,
		LocalNode:      probeLocalNodeView,
		FenceEvents:    probeFenceEventsFromJournal,
		Now:            func() time.Time { return time.Now().UTC() },
	}
}

// Collector implements opsanalytics.Collector for opsanalytics.DomainCluster.
type Collector struct {
	sources Sources
}

// NewCollector builds a cluster Collector using s, filling nil hooks from DefaultSources().
func NewCollector(s Sources) *Collector {
	def := DefaultSources()
	if s.Mode == nil {
		s.Mode = def.Mode
	}
	if s.CorosyncQuorum == nil {
		s.CorosyncQuorum = def.CorosyncQuorum
	}
	if s.CorosyncLinks == nil {
		s.CorosyncLinks = def.CorosyncLinks
	}
	if s.EtcdHealth == nil {
		s.EtcdHealth = def.EtcdHealth
	}
	if s.PeerNodes == nil {
		s.PeerNodes = def.PeerNodes
	}
	if s.PeerStats == nil {
		s.PeerStats = def.PeerStats
	}
	if s.LocalNode == nil {
		s.LocalNode = def.LocalNode
	}
	if s.FenceEvents == nil {
		s.FenceEvents = def.FenceEvents
	}
	if s.Now == nil {
		s.Now = def.Now
	}
	return &Collector{sources: s}
}

var defaultCollector = NewCollector(Sources{})

// CollectClusterTelemetry collects a fail-closed snapshot for opsanalytics.DomainCluster.
func CollectClusterTelemetry(ctx context.Context, req opsanalytics.CollectRequest) (opsanalytics.TelemetrySnapshot, error) {
	return defaultCollector.Collect(ctx, req)
}

// Collect gathers live cluster telemetry with zero synthetic fallback values.
func (c *Collector) Collect(ctx context.Context, req opsanalytics.CollectRequest) (opsanalytics.TelemetrySnapshot, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	nodeID := strings.TrimSpace(req.NodeID)
	if nodeID == "" {
		nodeID = "local"
	}
	window := strings.TrimSpace(req.Window)
	if window == "" {
		window = "1h"
	}
	if strings.EqualFold(strings.TrimSpace(c.sources.Mode()), "standalone") {
		return opsanalytics.StandaloneNASnapshot(
			opsanalytics.DomainCluster,
			nodeID,
			window,
			"SPARKVE_MODE=standalone; multi-node cluster telemetry not applicable",
		), nil
	}

	now := c.sources.Now().UTC()
	quorum := c.sources.CorosyncQuorum()
	knet, knetOK := c.sources.CorosyncLinks(ctx)
	etcd := c.sources.EtcdHealth()
	var peers []agent.ClusterNodeView
	if !req.LocalOnly {
		peers = c.sources.PeerNodes()
	}
	peerStats := c.sources.PeerStats()
	fence, fenceOK := c.sources.FenceEvents(ctx)
	localNode, localOK := c.sources.LocalNode()

	hasAnySource := quorum.Available || knetOK || etcd.Configured || len(peers) > 0 || len(peerStats) > 0 || fenceOK
	if !hasAnySource {
		return opsanalytics.UnavailableSnapshot(
			opsanalytics.DomainCluster,
			nodeID,
			window,
			"no cluster telemetry sources available (corosync, knet, etcd, peers, and fence logs unavailable)",
		), nil
	}

	series := make([]opsanalytics.SeriesPoint, 0, 24)
	summary := make(map[string]any)
	missing := make([]string, 0, 4)

	addMetric := func(name string, val float64, unit string, labels map[string]string) {
		v := round2(val)
		series = append(series, opsanalytics.SeriesPoint{
			Timestamp: now,
			Metric:    name,
			Value:     &v,
			Unit:      unit,
			Labels:    labels,
		})
	}

	if quorum.Available {
		qFlag := 0.0
		if quorum.Quorate {
			qFlag = 1.0
		}
		addMetric("cluster_quorate", qFlag, "bool", nil)
		addMetric("cluster_quorum_nodes", float64(quorum.Nodes), "nodes", nil)
		addMetric("cluster_quorum_expected_votes", float64(quorum.ExpectedVotes), "votes", nil)
		addMetric("cluster_quorum_total_votes", float64(quorum.TotalVotes), "votes", nil)
		addMetric("cluster_quorum_required", float64(quorum.Quorum), "votes", nil)
		summary["quorate"] = quorum.Quorate
		summary["quorumNodes"] = quorum.Nodes
		summary["expectedVotes"] = quorum.ExpectedVotes
		summary["totalVotes"] = quorum.TotalVotes
		summary["quorumRequired"] = quorum.Quorum
		if quorum.RingID != "" {
			summary["ringId"] = quorum.RingID
		}
	} else {
		missing = append(missing, "corosync_quorum")
	}

	if knetOK {
		if knet.LinksTotal > 0 {
			addMetric("knet_links_total", float64(knet.LinksTotal), "links", nil)
			addMetric("knet_links_up", float64(knet.LinksUp), "links", nil)
			summary["knetLinksTotal"] = knet.LinksTotal
			summary["knetLinksUp"] = knet.LinksUp
		}
		if knet.HasRTT {
			addMetric("knet_rtt_avg_ms", knet.RTTAvgMs, "ms", nil)
			addMetric("knet_rtt_min_ms", knet.RTTMinMs, "ms", nil)
			addMetric("knet_rtt_max_ms", knet.RTTMaxMs, "ms", nil)
			summary["knetRttAvgMs"] = round2(knet.RTTAvgMs)
			summary["knetRttMaxMs"] = round2(knet.RTTMaxMs)
		}
		if knet.HasJitter {
			addMetric("knet_jitter_ms", knet.JitterMs, "ms", nil)
			summary["knetJitterMs"] = round2(knet.JitterMs)
		}
		if knet.HasLoss {
			addMetric("knet_packet_loss_pct", knet.PacketLossPct, "%", nil)
			summary["knetPacketLossPct"] = round2(knet.PacketLossPct)
		}
	} else {
		missing = append(missing, "corosync_knet")
	}

	if etcd.Configured {
		unhealthy := len(etcd.Unhealthy)
		addMetric("etcd_endpoints_total", float64(etcd.Total), "endpoints", nil)
		addMetric("etcd_endpoints_healthy", float64(etcd.Healthy), "endpoints", nil)
		addMetric("etcd_endpoints_unhealthy", float64(unhealthy), "endpoints", nil)
		summary["etcdTotal"] = etcd.Total
		summary["etcdHealthy"] = etcd.Healthy
		summary["etcdUnhealthy"] = unhealthy
		if etcd.TLSMode != "" {
			summary["etcdTlsMode"] = etcd.TLSMode
		}
	} else {
		missing = append(missing, "etcd")
	}

	flappingPeers := 0
	maxTransitions := 0
	if len(peerStats) > 0 {
		reachableCount := 0
		rttSum := 0.0
		rttSamples := 0
		flappingNames := make([]string, 0)
		for _, ps := range peerStats {
			if ps.Reachable {
				reachableCount++
				if ps.LatencyMs > 0 {
					rttSum += ps.LatencyMs
					rttSamples++
				}
			}
			if ps.Transitions > maxTransitions {
				maxTransitions = ps.Transitions
			}
			if ps.Transitions >= DefaultFlapThreshold {
				flappingPeers++
				label := ps.Hostname
				if label == "" {
					label = ps.Endpoint
				}
				flappingNames = append(flappingNames, label)
			}
		}
		addMetric("cluster_peers_total", float64(len(peerStats)), "peers", nil)
		addMetric("cluster_peers_reachable", float64(reachableCount), "peers", nil)
		addMetric("cluster_peer_flapping_count", float64(flappingPeers), "peers", nil)
		addMetric("cluster_peer_max_transitions", float64(maxTransitions), "transitions", nil)
		if rttSamples > 0 {
			avgRTT := rttSum / float64(rttSamples)
			addMetric("cluster_peer_rtt_avg_ms", avgRTT, "ms", nil)
			summary["peerRttAvgMs"] = round2(avgRTT)
		}
		summary["peersTotal"] = len(peerStats)
		summary["peersReachable"] = reachableCount
		summary["flappingPeersCount"] = flappingPeers
		summary["peerMaxTransitions"] = maxTransitions
		if len(flappingNames) > 0 {
			summary["flappingPeers"] = flappingNames
		}
	}

	if fenceOK {
		addMetric("ha_fence_events_total", float64(fence.Total), "events", nil)
		addMetric("ha_fence_events_pending", float64(fence.Pending), "events", nil)
		addMetric("ha_fence_events_failed", float64(fence.Failed), "events", nil)
		summary["fenceEventsTotal"] = fence.Total
		summary["fenceEventsPending"] = fence.Pending
		summary["fenceEventsFailed"] = fence.Failed
	} else {
		missing = append(missing, "ha_fence_events")
	}

	// N+1 evacuation headroom derived strictly from observed real nodes via internal/ha.CheckNPlusOne.
	caps := buildNodeCapacities(localNode, localOK, peers)
	if len(caps) >= 2 {
		adm := ha.CheckNPlusOne(caps)
		sat := 0.0
		if adm.Satisfied {
			sat = 1.0
		}
		addMetric("n_plus_one_satisfied", sat, "bool", nil)
		addMetric("n_plus_one_headroom_gb", adm.MinFreeMemAfter, "GiB", nil)
		summary["nPlusOneSatisfied"] = adm.Satisfied
		summary["nPlusOneHeadroomGb"] = round2(adm.MinFreeMemAfter)
		summary["nPlusOneWorstNodeId"] = adm.MaxFailureNodeID
		summary["nPlusOneReason"] = adm.Reason
	}

	riskScore, factors := computeSplitBrainRisk(quorum, knet, knetOK, etcd, fence, fenceOK, flappingPeers)
	addMetric("cluster_split_brain_risk_score", float64(riskScore), "score", nil)
	summary["splitBrainRiskScore"] = riskScore
	if len(factors) > 0 {
		summary["splitBrainFactors"] = factors
	}

	avail := opsanalytics.AvailabilityAvailable
	reason := ""
	if len(missing) > 0 {
		avail = opsanalytics.AvailabilityDegraded
		reason = "partial telemetry; missing sources: " + strings.Join(missing, ", ")
	}
	return opsanalytics.TelemetrySnapshot{
		Domain:        opsanalytics.DomainCluster,
		NodeID:        nodeID,
		Window:        window,
		SchemaVersion: opsanalytics.SchemaVersionV1,
		Availability:  avail,
		Reason:        reason,
		CollectedAt:   now,
		Series:        series,
		Summary:       summary,
	}, nil
}

func buildNodeCapacities(local agent.ClusterNodeView, localOK bool, peers []agent.ClusterNodeView) []ha.NodeCapacity {
	seen := make(map[string]bool, 1+len(peers))
	caps := make([]ha.NodeCapacity, 0, 1+len(peers))
	add := func(n agent.ClusterNodeView) {
		id := strings.TrimSpace(n.Hostname)
		if id == "" {
			id = strings.TrimSpace(n.ID)
		}
		if id == "" || n.MemoryTotalGB <= 0 {
			return
		}
		key := strings.ToLower(id)
		if seen[key] {
			return
		}
		seen[key] = true
		caps = append(caps, ha.NodeCapacity{
			ID:            id,
			TotalMemoryGB: n.MemoryTotalGB,
			UsedMemoryGB:  n.MemoryUsedGB,
			TotalVCPUs:    n.CPUCores,
		})
	}
	if localOK {
		add(local)
	}
	for _, p := range peers {
		add(p)
	}
	return caps
}

func computeSplitBrainRisk(
	quorum agent.CorosyncQuorum,
	knet KnetLinkMetrics,
	knetOK bool,
	etcd agent.EtcdHealth,
	fence FenceEventStats,
	fenceOK bool,
	flappingPeers int,
) (int, []string) {
	score := 0
	factors := make([]string, 0, 6)
	if quorum.Available {
		if !quorum.Quorate {
			score += 50
			factors = append(factors, "quorum_lost")
		} else {
			if quorum.Nodes == 2 && quorum.ExpectedVotes == 2 {
				score += 25
				factors = append(factors, "two_node_without_qdevice")
			}
			if quorum.Quorum > 0 && quorum.TotalVotes == quorum.Quorum && quorum.ExpectedVotes > quorum.Quorum {
				score += 15
				factors = append(factors, "zero_vote_margin")
			}
		}
	}
	if etcd.Configured && etcd.Total > 0 && len(etcd.Unhealthy) > 0 {
		weight := int(math.Round((float64(len(etcd.Unhealthy)) / float64(etcd.Total)) * 30.0))
		if weight < 1 {
			weight = 1
		}
		score += weight
		factors = append(factors, "etcd_unhealthy_endpoints")
	}
	if knetOK {
		if knet.HasLoss {
			switch {
			case knet.PacketLossPct >= 5:
				score += 20
				factors = append(factors, "knet_high_packet_loss")
			case knet.PacketLossPct >= 1:
				score += 10
				factors = append(factors, "knet_packet_loss")
			}
		}
		if knet.HasRTT && knet.RTTAvgMs >= 50 {
			score += 10
			factors = append(factors, "knet_high_rtt")
		}
		if knet.LinksTotal > 0 && knet.LinksUp < knet.LinksTotal {
			score += 15
			factors = append(factors, "knet_link_down")
		}
	}
	if flappingPeers > 0 {
		score += 15
		factors = append(factors, "peer_flapping")
	}
	if fenceOK && fence.Failed > 0 {
		score += 15
		factors = append(factors, "fence_failures")
	}
	if score > 100 {
		score = 100
	}
	return score, factors
}

func probeLocalNodeView() (agent.ClusterNodeView, bool) {
	disc := agent.DiscoverHost()
	if disc.Hostname == "" || disc.MemoryTotalBytes == 0 {
		return agent.ClusterNodeView{}, false
	}
	var usedBytes uint64
	if disc.MemoryTotalBytes > disc.MemoryAvailableBytes {
		usedBytes = disc.MemoryTotalBytes - disc.MemoryAvailableBytes
	}
	return agent.ClusterNodeView{
		ID:            disc.Hostname,
		Hostname:      disc.Hostname,
		CPUCores:      disc.CPUCores,
		MemoryTotalGB: float64(disc.MemoryTotalBytes) / bytesPerGiB,
		MemoryUsedGB:  float64(usedBytes) / bytesPerGiB,
	}, true
}

func probeCorosyncKnetLinks(ctx context.Context) (KnetLinkMetrics, bool) {
	out, err := executil.RunBoundedProbeErr(ctx, 3*time.Second, "corosync-cmapctl", "stats.knet")
	if err != nil || strings.TrimSpace(out) == "" {
		return KnetLinkMetrics{}, false
	}
	return ParseKnetStatsOutput(out)
}

// ParseKnetStatsOutput parses `corosync-cmapctl stats.knet` key-value lines into KnetLinkMetrics.
// Returns ok=false when no real knet latency, packet, or link status observations exist.
func ParseKnetStatsOutput(raw string) (KnetLinkMetrics, bool) {
	var res KnetLinkMetrics
	var (
		rttSum   float64
		rttCount int
		minSeen  bool
		maxSeen  bool
		links    = make(map[string]bool)
		found    bool
	)
	for _, line := range strings.Split(raw, "\n") {
		key, rhs, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		if sp := strings.IndexByte(key, ' '); sp > 0 {
			key = strings.TrimSpace(key[:sp])
		}
		fields := strings.Fields(rhs)
		if len(fields) == 0 {
			continue
		}
		valStr := fields[len(fields)-1]
		if !strings.HasPrefix(key, "stats.knet.") {
			continue
		}
		parts := strings.Split(key, ".")
		// Track unique node/link pairs when formatted as stats.knet.nodeX.linkY.<metric>.
		if len(parts) >= 5 && strings.HasPrefix(parts[2], "node") && strings.HasPrefix(parts[3], "link") {
			linkID := parts[2] + "." + parts[3]
			if _, exists := links[linkID]; !exists {
				links[linkID] = false
				res.LinksTotal++
			}
			if parts[len(parts)-1] == "connected" && (valStr == "1" || strings.EqualFold(valStr, "yes")) {
				links[linkID] = true
				found = true
			}
		}
		metric := parts[len(parts)-1]
		val, err := strconv.ParseFloat(valStr, 64)
		if err != nil {
			continue
		}
		// Corosync cmap reports knet latency fields in microseconds (u32/u64).
		switch metric {
		case "latency_ave":
			ms := val / 1000.0
			rttSum += ms
			rttCount++
			res.HasRTT = true
			found = true
		case "latency_min":
			ms := val / 1000.0
			if !minSeen || ms < res.RTTMinMs {
				res.RTTMinMs = ms
				minSeen = true
			}
			found = true
		case "latency_max":
			ms := val / 1000.0
			if !maxSeen || ms > res.RTTMaxMs {
				res.RTTMaxMs = ms
				maxSeen = true
			}
			found = true
		case "tx_data_packets":
			if val >= 0 {
				res.TxPackets += uint64(val)
				found = true
			}
		case "tx_data_retries":
			if val >= 0 {
				res.TxRetries += uint64(val)
				found = true
			}
		case "rx_data_packets":
			if val >= 0 {
				res.RxPackets += uint64(val)
				found = true
			}
		}
	}
	if !found {
		return KnetLinkMetrics{}, false
	}
	for _, up := range links {
		if up {
			res.LinksUp++
		}
	}
	if rttCount > 0 {
		res.RTTAvgMs = math.Round((rttSum/float64(rttCount))*1000) / 1000
	}
	if minSeen && maxSeen && res.RTTMaxMs >= res.RTTMinMs {
		res.JitterMs = math.Round(((res.RTTMaxMs-res.RTTMinMs)/2.0)*1000) / 1000
		res.HasJitter = true
	}
	if res.TxPackets > 0 {
		loss := (float64(res.TxRetries) / float64(res.TxPackets)) * 100.0
		if loss > 100 {
			loss = 100
		}
		res.PacketLossPct = loss
		res.HasLoss = true
	}
	return res, true
}

func probeFenceEventsFromJournal(ctx context.Context) (FenceEventStats, bool) {
	out, err := executil.RunBoundedProbeErr(ctx, 3*time.Second, "journalctl", "-u", "corosync", "-u", "sparkved", "-n", "500", "--no-pager", "-q")
	if err != nil {
		return FenceEventStats{}, false
	}
	if strings.TrimSpace(out) == "" {
		return FenceEventStats{}, false
	}
	return ParseFenceJournalOutput(out), true
}

// ParseFenceJournalOutput counts real HA fencing markers in systemd journal lines.
func ParseFenceJournalOutput(raw string) FenceEventStats {
	var stats FenceEventStats
	for _, line := range strings.Split(raw, "\n") {
		l := strings.ToLower(line)
		isFence := strings.Contains(l, "fencingconfirmed") ||
			strings.Contains(l, "fencingpending") ||
			strings.Contains(l, "fence_action") ||
			strings.Contains(l, "stonith") ||
			strings.Contains(l, "fence failed")
		if !isFence {
			continue
		}
		stats.Total++
		if strings.Contains(l, "fencingpending") || strings.Contains(l, "pending") {
			stats.Pending++
		}
		if strings.Contains(l, "fail") || strings.Contains(l, "error") || strings.Contains(l, "timeout") {
			stats.Failed++
		}
	}
	return stats
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}
