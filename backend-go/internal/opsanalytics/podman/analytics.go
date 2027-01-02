// Package podman provides Podman operations telemetry and analytics.
package podman

import (
	"fmt"

	"github.com/sparkve/sparkved/internal/opsanalytics"
)

const giBBytes = 1024.0 * 1024.0 * 1024.0

// AnalyzePodmanHealth produces deterministic findings for a Podman TelemetrySnapshot.
func AnalyzePodmanHealth(snap opsanalytics.TelemetrySnapshot) (opsanalytics.AnalyticsReport, error) {
	return defaultCollector.Analyze(snap)
}

// Analyze evaluates PID exhaustion, Quadlet unit health, userns drift, privileged
// containers, and layer/volume waste deterministically.
func (c *Collector) Analyze(snap opsanalytics.TelemetrySnapshot) (opsanalytics.AnalyticsReport, error) {
	now := c.sources.Now().UTC()
	rep := opsanalytics.AnalyticsReport{
		Domain:        opsanalytics.DomainPodman,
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

	if pidPct, ok := metrics["podman_pids_max_pct"]; ok {
		switch {
		case pidPct >= 90:
			addFinding("podman-pids-critical", "critical", "PODMAN_PIDS_EXHAUSTION",
				"Container PID limit near exhaustion",
				fmt.Sprintf("Peak container PID utilization is %.1f%% (>= 90%%).", pidPct),
				"podman_pids_max_pct", pidPct, 90, true, true,
				"Raise pids-limit or investigate runaway process spawning inside the container.")
		case pidPct >= 75:
			addFinding("podman-pids-warning", "warning", "PODMAN_PIDS_EXHAUSTION",
				"Container PID utilization elevated",
				fmt.Sprintf("Peak container PID utilization is %.1f%% (>= 75%%).", pidPct),
				"podman_pids_max_pct", pidPct, 75, true, true,
				"Monitor thread/process growth and verify PID limits match workload concurrency.")
		}
	}

	if qUnhealthy, ok := metrics["podman_quadlet_units_unhealthy"]; ok && qUnhealthy >= 1 {
		addFinding("podman-quadlet-unhealthy", "critical", "PODMAN_QUADLET_UNHEALTHY",
			"Quadlet-managed service(s) unhealthy",
			fmt.Sprintf("%.0f Quadlet unit(s) or container(s) are failed, inactive, or unhealthy.", qUnhealthy),
			"podman_quadlet_units_unhealthy", qUnhealthy, 1, true, true,
			"Inspect systemd unit status and journal logs for the affected Quadlet definitions.")
	}

	if drift, ok := metrics["podman_userns_drift_containers"]; ok && drift >= 1 {
		addFinding("podman-userns-drift", "warning", "PODMAN_USERNS_DRIFT",
			"User namespace mode drift detected",
			fmt.Sprintf("%.0f container(s) deviate from the dominant userns mapping mode.", drift),
			"podman_userns_drift_containers", drift, 1, true, true,
			"Standardize UsernsMode across pods/Quadlets to maintain consistent UID/GID isolation.")
	}

	if priv, ok := metrics["podman_privileged_containers"]; ok && priv >= 1 {
		addFinding("podman-privileged", "warning", "PODMAN_PRIVILEGED_CONTAINER",
			"Privileged Podman container(s) running",
			fmt.Sprintf("%.0f container(s) run in privileged mode.", priv),
			"podman_privileged_containers", priv, 1, true, true,
			"Replace privileged flags with minimal Linux capabilities where supported.")
	}

	if reclaimBytes, ok := metrics["podman_reclaimable_bytes"]; ok {
		reclaimGiB := reclaimBytes / giBBytes
		switch {
		case reclaimGiB >= 5:
			addFinding("podman-waste-warning", "warning", "PODMAN_LAYER_WASTE",
				"Significant Podman layer/volume waste",
				fmt.Sprintf("Approximately %.2f GiB can be reclaimed from unused images and volumes.", reclaimGiB),
				"podman_reclaimable_bytes", reclaimBytes, 5*giBBytes, true, true,
				"Run scheduled image and volume pruning for inactive Podman storage.")
		case reclaimGiB >= 1:
			addFinding("podman-waste-info", "info", "PODMAN_LAYER_WASTE",
				"Reclaimable Podman layer waste",
				fmt.Sprintf("Approximately %.2f GiB can be reclaimed from unused images and volumes.", reclaimGiB),
				"podman_reclaimable_bytes", reclaimBytes, giBBytes, true, true,
				"Prune dangling image layers periodically to preserve container storage headroom.")
		}
	}

	if snap.Availability == opsanalytics.AvailabilityDegraded {
		addFinding("podman-partial-telemetry", "info", "PODMAN_PARTIAL_TELEMETRY",
			"Partial Podman telemetry",
			snap.Reason,
			"", 0, 0, false, false,
			"Verify sparkved-helper access to the Podman socket and optional Quadlet unit probes.")
	}

	return rep, nil
}
