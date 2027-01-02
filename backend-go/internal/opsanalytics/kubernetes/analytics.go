// Package kubernetes provides Kubernetes operations telemetry and analytics.
package kubernetes

import (
	"fmt"

	"github.com/sparkve/sparkved/internal/opsanalytics"
)

// AnalyzeKubernetesHealth produces deterministic findings for a Kubernetes TelemetrySnapshot.
func AnalyzeKubernetesHealth(snap opsanalytics.TelemetrySnapshot) (opsanalytics.AnalyticsReport, error) {
	return defaultCollector.Analyze(snap)
}

// Analyze evaluates node readiness/pressure, CrashLoopBackOff, Pending pods, restarts,
// resource pressure, PVC runway, certificate expiry, and etcd health deterministically.
func (c *Collector) Analyze(snap opsanalytics.TelemetrySnapshot) (opsanalytics.AnalyticsReport, error) {
	now := c.sources.Now().UTC()
	rep := opsanalytics.AnalyticsReport{
		Domain:        opsanalytics.DomainKubernetes,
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

	if notReady, ok := metrics["k8s_nodes_not_ready"]; ok && notReady >= 1 {
		addFinding("k8s-node-not-ready", "critical", "K8S_NODE_NOT_READY",
			"Kubernetes node(s) not Ready",
			fmt.Sprintf("%.0f node(s) are not reporting Ready status.", notReady),
			"k8s_nodes_not_ready", notReady, 1, true, true,
			"Inspect kubelet status, container runtime health, and node network conditions.")
	}

	if pressure, ok := metrics["k8s_nodes_pressure"]; ok && pressure >= 1 {
		sev := "warning"
		if metrics["k8s_nodes_memory_pressure"] >= 1 || metrics["k8s_nodes_disk_pressure"] >= 1 {
			sev = "critical"
		}
		addFinding("k8s-node-pressure", sev, "K8S_NODE_PRESSURE",
			"Kubernetes node pressure condition active",
			fmt.Sprintf("%.0f node(s) report memory, disk, PID, or network pressure.", pressure),
			"k8s_nodes_pressure", pressure, 1, true, true,
			"Evict low-priority workloads, reclaim disk space, or expand node capacity.")
	}

	if crashLoop, ok := metrics["k8s_pods_crashloop"]; ok && crashLoop >= 1 {
		addFinding("k8s-pod-crashloop", "critical", "K8S_POD_CRASHLOOP",
			"Pods in CrashLoopBackOff",
			fmt.Sprintf("%.0f pod(s) are currently in CrashLoopBackOff.", crashLoop),
			"k8s_pods_crashloop", crashLoop, 1, true, true,
			"Inspect previous container logs, probe failures, and missing config/secret references.")
	}

	if pending, ok := metrics["k8s_pods_pending"]; ok && pending >= 1 {
		addFinding("k8s-pod-pending", "warning", "K8S_POD_PENDING",
			"Pods stuck in Pending phase",
			fmt.Sprintf("%.0f pod(s) are unscheduled in Pending state.", pending),
			"k8s_pods_pending", pending, 1, true, true,
			"Review scheduler events for insufficient CPU/memory, taints, or unbound PVCs.")
	}

	if restarts, ok := metrics["k8s_pod_restarts_total"]; ok && restarts >= 10 {
		addFinding("k8s-pod-restarts", "warning", "K8S_POD_RESTARTS_HIGH",
			"Elevated cumulative pod restarts",
			fmt.Sprintf("Observed %.0f cumulative container restart(s) across sampled pods.", restarts),
			"k8s_pod_restarts_total", restarts, 10, true, true,
			"Investigate recurring OOMKills, liveness probe timeouts, or dependency outages.")
	}

	if cpuLimPct, ok := metrics["k8s_cpu_usage_vs_limits_pct"]; ok && cpuLimPct >= 85 {
		addFinding("k8s-cpu-limit-pressure", "warning", "K8S_RESOURCE_LIMIT_PRESSURE",
			"Aggregate CPU usage nearing limits",
			fmt.Sprintf("CPU usage is %.1f%% of configured limits (>= 85%%).", cpuLimPct),
			"k8s_cpu_usage_vs_limits_pct", cpuLimPct, 85, true, true,
			"Review CPU throttling and adjust workload requests/limits or add capacity.")
	}
	if memLimPct, ok := metrics["k8s_memory_usage_vs_limits_pct"]; ok && memLimPct >= 85 {
		addFinding("k8s-mem-limit-pressure", "warning", "K8S_RESOURCE_LIMIT_PRESSURE",
			"Aggregate memory usage nearing limits",
			fmt.Sprintf("Memory usage is %.1f%% of configured limits (>= 85%%).", memLimPct),
			"k8s_memory_usage_vs_limits_pct", memLimPct, 85, true, true,
			"Right-size memory limits to prevent OOMKill restarts.")
	}

	if runway, ok := metrics["k8s_pvc_min_runway_days"]; ok {
		switch {
		case runway <= 7:
			addFinding("k8s-pvc-runway-critical", "critical", "K8S_PVC_RUNWAY_LOW",
				"PVC capacity runway critical",
				fmt.Sprintf("Shortest projected PVC runway is %.1f day(s) (<= 7 days).", runway),
				"k8s_pvc_min_runway_days", runway, 7, true, true,
				"Expand the affected PVC or purge stale data immediately.")
		case runway <= 30:
			addFinding("k8s-pvc-runway-warning", "warning", "K8S_PVC_RUNWAY_LOW",
				"PVC capacity runway low",
				fmt.Sprintf("Shortest projected PVC runway is %.1f day(s) (<= 30 days).", runway),
				"k8s_pvc_min_runway_days", runway, 30, true, true,
				"Plan PVC expansion or tighten data retention policies.")
		}
	}
	if pvcUsed, ok := metrics["k8s_pvc_used_max_pct"]; ok && pvcUsed >= 85 {
		addFinding("k8s-pvc-used-high", "warning", "K8S_PVC_USAGE_HIGH",
			"PVC utilization high",
			fmt.Sprintf("Highest observed PVC utilization is %.1f%% (>= 85%%).", pvcUsed),
			"k8s_pvc_used_max_pct", pvcUsed, 85, true, true,
			"Check volume growth rate and provision additional storage headroom.")
	}

	invalidCerts := metrics["k8s_certs_invalid"]
	if invalidCerts >= 1 {
		addFinding("k8s-cert-invalid", "critical", "K8S_CERT_EXPIRING",
			"Invalid or expired cluster certificate(s)",
			fmt.Sprintf("%.0f cluster certificate(s) are invalid or expired.", invalidCerts),
			"k8s_certs_invalid", invalidCerts, 1, true, true,
			"Rotate affected Kubernetes/control-plane certificates immediately.")
	} else if minCertDays, ok := metrics["k8s_cert_min_days_expiry"]; ok {
		switch {
		case minCertDays <= 7:
			addFinding("k8s-cert-expiring-critical", "critical", "K8S_CERT_EXPIRING",
				"Cluster certificate expiring within 7 days",
				fmt.Sprintf("Nearest certificate expiry is %.1f day(s).", minCertDays),
				"k8s_cert_min_days_expiry", minCertDays, 7, true, true,
				"Trigger certificate rotation before API server or kubelet trust breaks.")
		case minCertDays <= 30:
			addFinding("k8s-cert-expiring-warning", "warning", "K8S_CERT_EXPIRING",
				"Cluster certificate expiring within 30 days",
				fmt.Sprintf("Nearest certificate expiry is %.1f day(s).", minCertDays),
				"k8s_cert_min_days_expiry", minCertDays, 30, true, true,
				"Schedule control-plane certificate renewal.")
		}
	}

	if healthy, ok := metrics["k8s_etcd_healthy"]; ok && healthy < 1 {
		addFinding("k8s-etcd-unhealthy", "critical", "K8S_ETCD_UNHEALTHY",
			"etcd cluster unhealthy",
			"Kubernetes etcd health check reports an unhealthy state.",
			"k8s_etcd_healthy", healthy, 1, true, true,
			"Inspect etcd quorum, disk fsync latency, and peer connectivity immediately.")
	}
	if alarms, ok := metrics["k8s_etcd_alarms"]; ok && alarms >= 1 {
		addFinding("k8s-etcd-alarms", "critical", "K8S_ETCD_UNHEALTHY",
			"etcd alarm active",
			"One or more active etcd alarms (e.g. NOSPACE) are raised.",
			"k8s_etcd_alarms", alarms, 1, true, true,
			"Compact/defragment etcd, verify disk space, and clear alarms once healthy.")
	}

	if snap.Availability == opsanalytics.AvailabilityDegraded {
		addFinding("k8s-partial-telemetry", "info", "K8S_PARTIAL_TELEMETRY",
			"Partial Kubernetes telemetry",
			snap.Reason,
			"", 0, 0, false, false,
			"Verify sparkved-helper Kubernetes probe coverage and warnings.")
	}

	return rep, nil
}
