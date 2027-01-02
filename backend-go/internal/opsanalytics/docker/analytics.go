// Package docker provides Docker operations telemetry and analytics.
package docker

import (
	"fmt"

	"github.com/sparkve/sparkved/internal/opsanalytics"
)

const (
	giBBytes = 1024.0 * 1024.0 * 1024.0
)

// AnalyzeDockerHealth produces deterministic findings for a Docker TelemetrySnapshot.
func AnalyzeDockerHealth(snap opsanalytics.TelemetrySnapshot) (opsanalytics.AnalyticsReport, error) {
	return defaultCollector.Analyze(snap)
}

// Analyze evaluates container restart loops, unhealthy containers, CPU/RAM saturation,
// Swarm quorum/readiness, and dangling image/volume waste deterministically.
func (c *Collector) Analyze(snap opsanalytics.TelemetrySnapshot) (opsanalytics.AnalyticsReport, error) {
	now := c.sources.Now().UTC()
	rep := opsanalytics.AnalyticsReport{
		Domain:        opsanalytics.DomainDocker,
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

	if loops, ok := metrics["docker_restart_loop_containers"]; ok && loops >= 1 {
		addFinding("docker-restart-loop", "critical", "DOCKER_RESTART_LOOP",
			"Containers in restart loop",
			fmt.Sprintf("%.0f container(s) are restarting or exceeded %d restarts.", loops, defaultRestartLoopThreshold),
			"docker_restart_loop_containers", loops, 1, true, true,
			"Inspect container exit codes and recent logs to stop crash loops before exhausting host I/O.")
	}

	if unhealthy, ok := metrics["docker_containers_unhealthy"]; ok && unhealthy >= 1 {
		addFinding("docker-unhealthy", "warning", "DOCKER_CONTAINER_UNHEALTHY",
			"Unhealthy containers detected",
			fmt.Sprintf("%.0f container(s) report an unhealthy healthcheck status.", unhealthy),
			"docker_containers_unhealthy", unhealthy, 1, true, true,
			"Review failing healthcheck probes and downstream dependency reachability.")
	}

	if cpuMax, ok := metrics["docker_cpu_max_pct"]; ok {
		switch {
		case cpuMax >= 95:
			addFinding("docker-cpu-critical", "critical", "DOCKER_CPU_CRITICAL",
				"Container CPU saturation critical",
				fmt.Sprintf("Peak container CPU utilization is %.1f%% (>= 95%%).", cpuMax),
				"docker_cpu_max_pct", cpuMax, 95, true, true,
				"Scale horizontally, raise CPU limits, or profile hot processes inside the container.")
		case cpuMax >= 80:
			addFinding("docker-cpu-high", "warning", "DOCKER_CPU_HIGH",
				"Container CPU utilization elevated",
				fmt.Sprintf("Peak container CPU utilization is %.1f%% (>= 80%%).", cpuMax),
				"docker_cpu_max_pct", cpuMax, 80, true, true,
				"Monitor CPU throttling and review workload scheduling headroom.")
		}
	}

	if memMax, ok := metrics["docker_memory_max_pct"]; ok {
		switch {
		case memMax >= 92:
			addFinding("docker-mem-critical", "critical", "DOCKER_MEMORY_CRITICAL",
				"Container memory near OOM limit",
				fmt.Sprintf("Peak container memory utilization is %.1f%% (>= 92%%).", memMax),
				"docker_memory_max_pct", memMax, 92, true, true,
				"Increase memory limits or investigate memory leaks before the kernel OOM-killer terminates the workload.")
		case memMax >= 80:
			addFinding("docker-mem-high", "warning", "DOCKER_MEMORY_HIGH",
				"Container memory utilization elevated",
				fmt.Sprintf("Peak container memory utilization is %.1f%% (>= 80%%).", memMax),
				"docker_memory_max_pct", memMax, 80, true, true,
				"Check container cache growth and right-size memory reservations.")
		}
	}

	if swarmActive, ok := metrics["docker_swarm_active"]; ok && swarmActive >= 1 {
		total, hasTotal := metrics["docker_swarm_nodes_total"]
		ready, hasReady := metrics["docker_swarm_nodes_ready"]
		if hasTotal && hasReady && ready < total {
			addFinding("docker-swarm-node-down", "critical", "DOCKER_SWARM_NODE_DOWN",
				"Swarm node(s) not ready",
				fmt.Sprintf("%.0f of %.0f Swarm nodes are ready.", ready, total),
				"docker_swarm_nodes_ready", ready, total, true, true,
				"Inspect unreachable Swarm workers/managers and confirm overlay networking health.")
		}
		if mgrs, hasMgrs := metrics["docker_swarm_managers"]; hasMgrs && hasTotal && total >= 2 && (mgrs == 2 || mgrs < 1) {
			addFinding("docker-swarm-quorum-risk", "warning", "DOCKER_SWARM_QUORUM_RISK",
				"Swarm manager topology lacks Raft fault tolerance",
				fmt.Sprintf("Swarm reports %.0f manager node(s); 2 managers cannot tolerate a single manager failure.", mgrs),
				"docker_swarm_managers", mgrs, 3, true, true,
				"Promote or deploy an odd number of Swarm managers (3 or 5) for Raft quorum resilience.")
		}
	}

	if reclaimBytes, ok := metrics["docker_reclaimable_bytes"]; ok {
		reclaimGiB := reclaimBytes / giBBytes
		switch {
		case reclaimGiB >= 5:
			addFinding("docker-waste-warning", "warning", "DOCKER_DANGLING_WASTE",
				"Significant dangling Docker image/volume waste",
				fmt.Sprintf("Approximately %.2f GiB can be reclaimed from unused images and volumes.", reclaimGiB),
				"docker_reclaimable_bytes", reclaimBytes, 5*giBBytes, true, true,
				"Prune unused images and orphaned volumes during a scheduled maintenance window.")
		case reclaimGiB >= 1:
			addFinding("docker-waste-info", "info", "DOCKER_DANGLING_WASTE",
				"Reclaimable Docker image/volume waste",
				fmt.Sprintf("Approximately %.2f GiB can be reclaimed from unused images and volumes.", reclaimGiB),
				"docker_reclaimable_bytes", reclaimBytes, giBBytes, true, true,
				"Periodically prune dangling layers and unused volumes to maintain disk headroom.")
		}
	}

	if snap.Availability == opsanalytics.AvailabilityDegraded {
		addFinding("docker-partial-telemetry", "info", "DOCKER_PARTIAL_TELEMETRY",
			"Partial Docker telemetry",
			snap.Reason,
			"", 0, 0, false, false,
			"Verify sparkved-helper access to the Docker socket and check warning details.")
	}

	return rep, nil
}
