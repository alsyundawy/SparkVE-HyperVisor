// Package vagrant provides Vagrant operations telemetry and analytics.
package vagrant

import (
	"fmt"

	"github.com/sparkve/sparkved/internal/opsanalytics"
)

// AnalyzeVagrantHealth produces deterministic findings for a Vagrant TelemetrySnapshot.
func AnalyzeVagrantHealth(snap opsanalytics.TelemetrySnapshot) (opsanalytics.AnalyticsReport, error) {
	return defaultCollector.Analyze(snap)
}

// Analyze evaluates orphaned Vagrant environments, stale boxes, reclaimable disk space,
// and suspended/saved environment hygiene deterministically.
func (c *Collector) Analyze(snap opsanalytics.TelemetrySnapshot) (opsanalytics.AnalyticsReport, error) {
	now := c.sources.Now().UTC()
	rep := opsanalytics.AnalyticsReport{
		Domain:        opsanalytics.DomainVagrant,
		NodeID:        snap.NodeID,
		Window:        snap.Window,
		SchemaVersion: opsanalytics.SchemaVersionV1,
		Availability:  snap.Availability,
		Reason:        ScrubPaths(snap.Reason),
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
			Detail:         ScrubPaths(detail),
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

	if orphans, ok := metrics["vagrant_envs_orphan"]; ok && orphans >= 1 {
		addFinding("vagrant-orphan-envs", "warning", "VAGRANT_ORPHAN_ENVS",
			"Orphaned Vagrant environments detected",
			fmt.Sprintf("%.0f Vagrant environment(s) appear aborted, inaccessible, or missing backing directories.", orphans),
			"vagrant_envs_orphan", orphans, 1, true, true,
			"Verify unused environments and run a controlled prune after confirming backups.")
	}

	if staleBoxes, ok := metrics["vagrant_stale_boxes"]; ok && staleBoxes >= 1 {
		sev := "info"
		if staleBoxes >= 3 {
			sev = "warning"
		}
		addFinding("vagrant-stale-boxes", sev, "VAGRANT_STALE_BOXES",
			"Stale Vagrant box versions present",
			fmt.Sprintf("%.0f outdated or unreferenced Vagrant box version(s) were reported.", staleBoxes),
			"vagrant_stale_boxes", staleBoxes, 1, true, true,
			"Remove obsolete box versions to free local storage.")
	}

	if reclaimGiB, ok := metrics["vagrant_reclaimable_gib"]; ok {
		switch {
		case reclaimGiB >= 10:
			addFinding("vagrant-reclaimable-warning", "warning", "VAGRANT_RECLAIMABLE_HIGH",
				"High reclaimable Vagrant disk usage",
				fmt.Sprintf("Approximately %.2f GiB may be reclaimed from stale boxes and orphaned VMs.", reclaimGiB),
				"vagrant_reclaimable_gib", reclaimGiB, 10, true, true,
				"Audit orphaned environments and stale boxes before reclaiming disk space.")
		case reclaimGiB >= 2:
			addFinding("vagrant-reclaimable-info", "info", "VAGRANT_RECLAIMABLE_HIGH",
				"Reclaimable Vagrant disk space available",
				fmt.Sprintf("Approximately %.2f GiB may be reclaimed from stale boxes and orphaned VMs.", reclaimGiB),
				"vagrant_reclaimable_gib", reclaimGiB, 2, true, true,
				"Periodically prune superseded box versions.")
		}
	}

	if saved, ok := metrics["vagrant_envs_saved"]; ok && saved >= 1 {
		addFinding("vagrant-saved-envs", "info", "VAGRANT_SAVED_ENVS",
			"Saved/suspended Vagrant environments present",
			fmt.Sprintf("%.0f environment(s) are suspended with memory snapshots persisted on disk.", saved),
			"vagrant_envs_saved", saved, 1, true, true,
			"Power off idle environments instead of leaving memory snapshots resident.")
	}

	if snap.Availability == opsanalytics.AvailabilityDegraded {
		addFinding("vagrant-partial-telemetry", "info", "VAGRANT_PARTIAL_TELEMETRY",
			"Partial Vagrant telemetry",
			snap.Reason,
			"", 0, 0, false, false,
			"Inspect sparkved-helper vagrant probe output format and inventory extras status.")
	}

	return rep, nil
}
