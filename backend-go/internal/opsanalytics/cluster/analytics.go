// Package cluster provides cluster health telemetry and analytics.
package cluster

import (
	"fmt"

	"github.com/sparkve/sparkved/internal/opsanalytics"
)

// AnalyzeClusterHealth produces deterministic findings for a cluster TelemetrySnapshot.
func AnalyzeClusterHealth(snap opsanalytics.TelemetrySnapshot) (opsanalytics.AnalyticsReport, error) {
	return defaultCollector.Analyze(snap)
}

// Analyze evaluates cluster quorum, knet transport, etcd, HA fence, split-brain risk,
// N+1 evacuation headroom, and peer flapping findings deterministically.
func (c *Collector) Analyze(snap opsanalytics.TelemetrySnapshot) (opsanalytics.AnalyticsReport, error) {
	now := c.sources.Now().UTC()
	rep := opsanalytics.AnalyticsReport{
		Domain:        opsanalytics.DomainCluster,
		NodeID:        snap.NodeID,
		Window:        snap.Window,
		SchemaVersion: opsanalytics.SchemaVersionV1,
		Availability:  snap.Availability,
		Reason:        snap.Reason,
		GeneratedAt:   now,
		Findings:      make([]opsanalytics.AnalyticsFinding, 0),
		Summary:       make(map[string]any, len(snap.Summary)),
	}
	for k, v := range snap.Summary {
		rep.Summary[k] = v
	}
	if snap.Availability == opsanalytics.AvailabilityUnavailable || snap.Availability == opsanalytics.AvailabilityStandaloneNA {
		return rep, nil
	}

	metrics := make(map[string]float64, len(snap.Series))
	for _, pt := range snap.Series {
		if pt.Value != nil {
			metrics[pt.Metric] = *pt.Value
		}
	}

	addFinding := func(id, severity, code, title, detail, metric string, observed, threshold float64, hasObs, hasThr bool, rec string) {
		f := opsanalytics.AnalyticsFinding{
			ID:             id,
			Severity:       severity,
			Code:           code,
			Title:          title,
			Detail:         detail,
			Metric:         metric,
			Recommendation: rec,
		}
		if hasObs {
			o := observed
			f.Observed = &o
		}
		if hasThr {
			t := threshold
			f.Threshold = &t
		}
		rep.Findings = append(rep.Findings, f)
	}

	// Quorum checks.
	if q, ok := metrics["cluster_quorate"]; ok && q < 1 {
		addFinding("cluster-quorum-lost", "critical", "CLUSTER_QUORUM_LOST",
			"Cluster quorum lost",
			"Corosync votequorum reports the cluster is non-quorate; HA failover and fenced operations are blocked.",
			"cluster_quorate", q, 1, true, true,
			"Restore unreachable nodes or verify Corosync knet connectivity immediately.")
	} else if nodes, hasNodes := metrics["cluster_quorum_nodes"]; hasNodes {
		exp, hasExp := metrics["cluster_quorum_expected_votes"]
		if hasExp && nodes == 2 && exp == 2 {
			addFinding("cluster-two-node", "warning", "CLUSTER_TWO_NODE_NO_QDEVICE",
				"Two-node cluster without arbiter",
				"A 2-node cluster without a QDevice/arbiter is vulnerable to split-brain on single-link partition.",
				"cluster_quorum_expected_votes", exp, 3, true, true,
				"Deploy a Corosync qnetd arbiter on TCP 5403 or expand to 3 voting nodes.")
		}
		tot, hasTot := metrics["cluster_quorum_total_votes"]
		req, hasReq := metrics["cluster_quorum_required"]
		if hasTot && hasReq && hasExp && req > 0 && tot == req && exp > req {
			addFinding("cluster-quorum-thin", "warning", "CLUSTER_QUORUM_MARGIN_THIN",
				"Zero vote margin above quorum",
				fmt.Sprintf("Cluster has %.0f/%.0f votes (quorum %.0f); losing one more vote will break quorum.", tot, exp, req),
				"cluster_quorum_total_votes", tot, req+1, true, true,
				"Bring offline nodes back online before draining or upgrading any host.")
		}
	}

	// Knet latency, jitter, packet loss, and link count.
	if rtt, ok := metrics["knet_rtt_avg_ms"]; ok {
		switch {
		case rtt >= 100:
			addFinding("knet-rtt-critical", "critical", "KNET_RTT_CRITICAL",
				"Corosync knet latency critical",
				fmt.Sprintf("Average knet RTT is %.2f ms (>= 100 ms), risking token timeouts.", rtt),
				"knet_rtt_avg_ms", rtt, 100, true, true,
				"Inspect private interconnect congestion, MTU mismatch, and NIC drops.")
		case rtt >= 20:
			addFinding("knet-rtt-high", "warning", "KNET_RTT_HIGH",
				"Corosync knet latency elevated",
				fmt.Sprintf("Average knet RTT is %.2f ms (>= 20 ms).", rtt),
				"knet_rtt_avg_ms", rtt, 20, true, true,
				"Check switch queuing and keep Corosync traffic isolated on the cluster subnet.")
		}
	}
	if loss, ok := metrics["knet_packet_loss_pct"]; ok {
		switch {
		case loss >= 5:
			addFinding("knet-loss-critical", "critical", "KNET_PACKET_LOSS_CRITICAL",
				"Severe knet packet loss",
				fmt.Sprintf("Estimated knet retry/loss ratio is %.2f%% (>= 5%%).", loss),
				"knet_packet_loss_pct", loss, 5, true, true,
				"Investigate physical link errors, duplex mismatches, or firewall drops on UDP 5404-5405.")
		case loss >= 1:
			addFinding("knet-loss-warning", "warning", "KNET_PACKET_LOSS_HIGH",
				"Elevated knet packet loss",
				fmt.Sprintf("Estimated knet retry/loss ratio is %.2f%% (>= 1%%).", loss),
				"knet_packet_loss_pct", loss, 1, true, true,
				"Verify UDP 5404-5405 interface counters and redundant knet links.")
		}
	}
	if jit, ok := metrics["knet_jitter_ms"]; ok && jit >= 10 {
		addFinding("knet-jitter-high", "warning", "KNET_JITTER_HIGH",
			"Corosync knet jitter elevated",
			fmt.Sprintf("Observed knet jitter is %.2f ms (>= 10 ms).", jit),
			"knet_jitter_ms", jit, 10, true, true,
			"Isolate knet traffic from bulk live-migration and backup flows.")
	}
	if tot, hasTot := metrics["knet_links_total"]; hasTot && tot > 0 {
		if up, hasUp := metrics["knet_links_up"]; hasUp && up < tot {
			addFinding("knet-link-down", "critical", "KNET_LINK_DEGRADED",
				"Corosync knet link down",
				fmt.Sprintf("Only %.0f of %.0f knet links are connected.", up, tot),
				"knet_links_up", up, tot, true, true,
				"Restore redundant knet transport links to eliminate single points of failure.")
		}
	}

	// etcd health.
	if un, hasUn := metrics["etcd_endpoints_unhealthy"]; hasUn && un > 0 {
		tot := metrics["etcd_endpoints_total"]
		sev := "warning"
		if tot > 0 && un >= (tot/2)+0.5 {
			sev = "critical"
		}
		addFinding("etcd-unhealthy", sev, "ETCD_ENDPOINT_UNHEALTHY",
			"Unhealthy etcd endpoints detected",
			fmt.Sprintf("%.0f of %.0f configured etcd endpoints failed health or mTLS/CRL verification.", un, tot),
			"etcd_endpoints_unhealthy", un, 0, true, true,
			"Inspect etcd service health, TCP 2379-2380 UFW rules, TLS certificates, and CRL freshness.")
	}

	// HA fencing events.
	if failed, ok := metrics["ha_fence_events_failed"]; ok && failed > 0 {
		addFinding("fence-failed", "critical", "HA_FENCE_FAILURE",
			"HA fencing failures observed",
			fmt.Sprintf("%.0f fencing failure log entries were observed in the current window.", failed),
			"ha_fence_events_failed", failed, 0, true, true,
			"Verify IPMI/Redfish BMC connectivity, allowlists, and hardware watchdog state.")
	} else if total, ok := metrics["ha_fence_events_total"]; ok && total > 0 {
		addFinding("fence-events", "warning", "HA_FENCE_EVENTS_DETECTED",
			"Recent HA fencing activity",
			fmt.Sprintf("%.0f fencing-related events were observed in the current window.", total),
			"ha_fence_events_total", total, 0, true, true,
			"Review root cause of node fencing events before re-enabling automatic recovery.")
	}

	// N+1 evacuation headroom.
	if sat, ok := metrics["n_plus_one_satisfied"]; ok && sat < 1 {
		headroom := metrics["n_plus_one_headroom_gb"]
		addFinding("n-plus-one-deficit", "critical", "CLUSTER_N_PLUS_ONE_DEFICIT",
			"N+1 evacuation headroom exhausted",
			fmt.Sprintf("Cluster fails N+1 memory failover check (worst-case post-failure headroom %.2f GiB).", headroom),
			"n_plus_one_headroom_gb", headroom, 0, true, true,
			"Free memory or add cluster capacity before putting any host into maintenance.")
	}

	// Peer flapping detection.
	if flap, ok := metrics["cluster_peer_flapping_count"]; ok && flap > 0 {
		sev := "warning"
		if tot := metrics["cluster_peers_total"]; flap >= 2 || (tot > 0 && flap >= tot/2) {
			sev = "critical"
		}
		addFinding("peer-flapping", sev, "CLUSTER_PEER_FLAPPING",
			"Cluster peer flapping detected",
			fmt.Sprintf("%.0f peer(s) exceeded %d online/offline transitions in the observation window.", flap, DefaultFlapThreshold),
			"cluster_peer_flapping_count", flap, 0, true, true,
			"Inspect peer API latency, TLS/CRL rotation, and private subnet packet drops.")
	}

	// Split-brain risk score.
	if risk, ok := metrics["cluster_split_brain_risk_score"]; ok {
		switch {
		case risk >= 60:
			addFinding("split-brain-critical", "critical", "CLUSTER_SPLIT_BRAIN_RISK_CRITICAL",
				"Critical split-brain risk score",
				fmt.Sprintf("Composite split-brain risk score is %.0f/100.", risk),
				"cluster_split_brain_risk_score", risk, 60, true, true,
				"Halt maintenance/drains and restore quorum, etcd health, and stable knet links.")
		case risk >= 30:
			addFinding("split-brain-warning", "warning", "CLUSTER_SPLIT_BRAIN_RISK_ELEVATED",
				"Elevated split-brain risk score",
				fmt.Sprintf("Composite split-brain risk score is %.0f/100.", risk),
				"cluster_split_brain_risk_score", risk, 30, true, true,
				"Resolve listed splitBrainFactors before performing cluster topology changes.")
		}
	}

	rep.Summary["findingCount"] = len(rep.Findings)
	return rep, nil
}
