// Package clusterops provides cluster operations telemetry and analytics.
package clusterops

import (
	"fmt"

	"github.com/sparkve/sparkved/internal/opsanalytics"
)

// AnalyzeClusterOps produces deterministic findings for a cluster-ops TelemetrySnapshot.
func AnalyzeClusterOps(snap opsanalytics.TelemetrySnapshot) (opsanalytics.AnalyticsReport, error) {
	return defaultCollector.Analyze(snap)
}

// Analyze evaluates join/enroll latency, config drift, pending patches/CVEs,
// rolling upgrade readiness/blast radius, and benchmark regressions.
func (c *Collector) Analyze(snap opsanalytics.TelemetrySnapshot) (opsanalytics.AnalyticsReport, error) {
	now := c.sources.Now().UTC()
	rep := opsanalytics.AnalyticsReport{
		Domain:        opsanalytics.DomainClusterOps,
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

	addFinding := func(id, severity, code, title, detail, metric string, observed, threshold float64, rec string) {
		obs := observed
		thr := threshold
		rep.Findings = append(rep.Findings, opsanalytics.AnalyticsFinding{
			ID:             id,
			Severity:       severity,
			Code:           code,
			Title:          title,
			Detail:         detail,
			Metric:         metric,
			Observed:       &obs,
			Threshold:      &thr,
			Recommendation: rec,
		})
	}

	// Node join/enroll latency.
	if lat, ok := metrics["cluster_ops_join_latency_avg_ms"]; ok {
		switch {
		case lat >= 60000:
			addFinding("join-latency-critical", "critical", "CLUSTER_JOIN_LATENCY_CRITICAL",
				"Critical node join/enroll latency",
				fmt.Sprintf("Average node join/enroll latency is %.0f ms (>= 60000 ms).", lat),
				"cluster_ops_join_latency_avg_ms", lat, 60000,
				"Check PKI CA signing path, etcd leader health, and Corosync authkey/network delays.")
		case lat >= 15000:
			addFinding("join-latency-high", "warning", "CLUSTER_JOIN_LATENCY_HIGH",
				"Elevated node join/enroll latency",
				fmt.Sprintf("Average node join/enroll latency is %.0f ms (>= 15000 ms).", lat),
				"cluster_ops_join_latency_avg_ms", lat, 15000,
				"Inspect enrollment TLS handshakes and cluster peer round-trip time.")
		}
	}

	// Config drift delta.
	if drift, ok := metrics["cluster_ops_config_drift_actions"]; ok && drift > 0 {
		missing := metrics["cluster_ops_config_drift_missing"]
		sev := "warning"
		if drift >= 5 || missing > 0 {
			sev = "critical"
		}
		addFinding("config-drift", sev, "CLUSTER_CONFIG_DRIFT",
			"Configuration drift detected",
			fmt.Sprintf("%.0f reconciliation action(s) pending (%.0f missing VM definitions).", drift, missing),
			"cluster_ops_config_drift_actions", drift, 0,
			"Review desired-vs-observed reconciliation plan before applying state changes.")
	}

	// Pending patches and CVEs.
	if cves, ok := metrics["cluster_ops_pending_cve_count"]; ok && cves > 0 {
		addFinding("pending-cves", "critical", "CLUSTER_PENDING_CVES",
			"Unpatched CVEs reported",
			fmt.Sprintf("%.0f unique CVE(s) remain unpatched on this node.", cves),
			"cluster_ops_pending_cve_count", cves, 0,
			"Schedule a quorum-safe rolling upgrade non-leader first to remediate CVEs.")
	}
	if sec, ok := metrics["cluster_ops_pending_security_updates"]; ok && sec > 0 {
		sev := "warning"
		if sec >= 10 {
			sev = "critical"
		}
		addFinding("pending-security-updates", sev, "CLUSTER_PENDING_SECURITY_UPDATES",
			"Pending security package updates",
			fmt.Sprintf("%.0f security package update(s) are pending.", sec),
			"cluster_ops_pending_security_updates", sec, 0,
			"Stage package upgrades in the rolling maintenance plan after verifying backups.")
	} else if pkgs, ok := metrics["cluster_ops_pending_packages"]; ok && pkgs >= 20 {
		addFinding("pending-packages", "warning", "CLUSTER_PENDING_PACKAGES_HIGH",
			"High pending package backlog",
			fmt.Sprintf("%.0f package upgrades are pending.", pkgs),
			"cluster_ops_pending_packages", pkgs, 20,
			"Plan routine rolling patch maintenance to minimize upgrade blast radius.")
	}

	// Rolling upgrade safety and blast radius.
	if allowed, ok := metrics["cluster_ops_rolling_upgrade_allowed"]; ok && allowed < 1 {
		reason, _ := snap.Summary["rollingUpgradeReason"].(string)
		if reason == "" {
			reason = "quorum invariants currently block rolling node drain"
		}
		addFinding("rolling-blocked", "critical", "CLUSTER_ROLLING_UPGRADE_BLOCKED",
			"Rolling upgrade blocked",
			"Quorum-safe rolling upgrade cannot proceed: "+reason,
			"cluster_ops_rolling_upgrade_allowed", allowed, 1,
			"Restore majority quorum and healthy nodes before initiating rolling upgrades.")
	} else if blast, ok := metrics["cluster_ops_rolling_upgrade_blast_radius_pct"]; ok && blast > 50 {
		addFinding("rolling-blast-radius", "warning", "CLUSTER_ROLLING_BLAST_RADIUS_HIGH",
			"Wide rolling upgrade blast radius",
			fmt.Sprintf("Draining 1 node affects %.1f%% of cluster capacity (> 50%%).", blast),
			"cluster_ops_rolling_upgrade_blast_radius_pct", blast, 50,
			"Verify N+1 evacuation headroom and snapshot critical workloads before draining.")
	}

	// Benchmark regression check.
	if regs, ok := metrics["cluster_ops_benchmark_regressions"]; ok && regs > 0 {
		maxPct := metrics["cluster_ops_benchmark_max_regression_pct"]
		sev := "warning"
		if maxPct >= 25 {
			sev = "critical"
		}
		addFinding("benchmark-regression", sev, "CLUSTER_BENCHMARK_REGRESSION",
			"Benchmark regression detected",
			fmt.Sprintf("%.0f benchmark metric(s) regressed (worst regression %.2f%%).", regs, maxPct),
			"cluster_ops_benchmark_max_regression_pct", maxPct, DefaultBenchmarkRegressionPct,
			"Compare kernel/QEMU/storage settings against the baseline before expanding rollout.")
	}

	rep.Summary["findingCount"] = len(rep.Findings)
	return rep, nil
}
