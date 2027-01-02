// Package migration provides live VM migration telemetry and analytics.
package migration

import (
	"fmt"

	"github.com/sparkve/sparkved/internal/opsanalytics"
)

// AnalyzeMigrationPerformance produces deterministic findings from a migration TelemetrySnapshot.
func AnalyzeMigrationPerformance(snap opsanalytics.TelemetrySnapshot) (opsanalytics.AnalyticsReport, error) {
	return defaultCollector.Analyze(snap)
}

// Analyze evaluates migration convergence, dirty-page pressure, switchover downtime,
// pre-copy iterations, abort/failure ratio, ETA, and network/disk bottlenecks.
func (c *Collector) Analyze(snap opsanalytics.TelemetrySnapshot) (opsanalytics.AnalyticsReport, error) {
	now := c.sources.Now().UTC()
	rep := opsanalytics.AnalyticsReport{
		Domain:        opsanalytics.DomainMigration,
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

	if nonConv, ok := metrics["migration_non_converging_active"]; ok && nonConv >= 1 {
		addFinding("migration-non-converging", "critical", "MIGRATION_NON_CONVERGING",
			"Active migration cannot converge",
			fmt.Sprintf("%.0f active migration(s) have dirty-page rate >= transfer throughput; ETA is unbounded.", nonConv),
			"migration_non_converging_active", nonConv, 1, true, true,
			"Enable auto-converge/post-copy, pause write-heavy workloads inside the guest, or dedicate higher-bandwidth migration links.")
	}

	if dtMax, ok := metrics["migration_switchover_downtime_ms_max"]; ok {
		switch {
		case dtMax >= 2000:
			addFinding("migration-downtime-critical", "critical", "MIGRATION_DOWNTIME_CRITICAL",
				"Excessive live migration switchover downtime",
				fmt.Sprintf("Peak switchover downtime reached %.0f ms (>= 2000 ms).", dtMax),
				"migration_switchover_downtime_ms_max", dtMax, 2000, true, true,
				"Inspect dirty-page spikes and private migration network latency before scheduling sensitive VM moves.")
		case dtMax >= 500:
			addFinding("migration-downtime-high", "warning", "MIGRATION_DOWNTIME_HIGH",
				"Elevated live migration switchover downtime",
				fmt.Sprintf("Peak switchover downtime reached %.0f ms (>= 500 ms).", dtMax),
				"migration_switchover_downtime_ms_max", dtMax, 500, true, true,
				"Tune max-downtime limits or migrate during lower write-activity windows.")
		}
	}

	if iterMax, ok := metrics["migration_precopy_iterations_max"]; ok && iterMax >= 10 {
		addFinding("migration-precopy-excessive", "warning", "MIGRATION_PRECOPY_EXCESSIVE",
			"High pre-copy iteration count",
			fmt.Sprintf("Peak migration pre-copy count reached %.0f iterations (>= 10).", iterMax),
			"migration_precopy_iterations_max", iterMax, 10, true, true,
			"Review guest memory churn and consider enabling multifd or auto-converge throttling.")
	}

	if abortRatio, ok := metrics["migration_abort_ratio"]; ok {
		switch {
		case abortRatio >= 0.30:
			addFinding("migration-abort-critical", "critical", "MIGRATION_ABORT_RATIO_HIGH",
				"High migration abort/failure ratio",
				fmt.Sprintf("%.1f%% of completed/attempted migrations aborted or failed (>= 30%%).", abortRatio*100),
				"migration_abort_ratio", abortRatio, 0.30, true, true,
				"Audit TLS peer connectivity, resource locks, and storage reachability before retrying queued migrations.")
		case abortRatio >= 0.15:
			addFinding("migration-abort-warning", "warning", "MIGRATION_ABORT_RATIO_HIGH",
				"Elevated migration abort/failure ratio",
				fmt.Sprintf("%.1f%% of completed/attempted migrations aborted or failed (>= 15%%).", abortRatio*100),
				"migration_abort_ratio", abortRatio, 0.15, true, true,
				"Review recent aborted migration reasons to prevent recurring failures.")
		}
	}

	if etaMax, ok := metrics["migration_eta_seconds_max"]; ok && etaMax >= 3600 {
		addFinding("migration-eta-long", "warning", "MIGRATION_ETA_LONG",
			"Long migration ETA detected",
			fmt.Sprintf("Longest active migration ETA is %.0f seconds (>= 3600s).", etaMax),
			"migration_eta_seconds_max", etaMax, 3600, true, true,
			"Verify migration subnet throughput and confirm no competing backup or rebuild traffic saturates the link.")
	}

	if hint, ok := snap.Summary["bottleneckHint"].(string); ok {
		switch hint {
		case "dirty_rate":
			obs, hasObs := metrics["migration_dirty_rate_mbps_max"]
			addFinding("migration-bottleneck-dirty-rate", "warning", "MIGRATION_BOTTLENECK_DIRTY_RATE",
				"Dirty-page rate bottleneck",
				"Guest memory dirty-page rate is consuming >= 80% of live migration transfer throughput.",
				"migration_dirty_rate_mbps_max", obs, 0, hasObs, false,
				"Reduce guest write load during migration or upgrade dedicated migration link bandwidth.")
		case "network":
			obs, hasObs := metrics["migration_throughput_mbps_avg"]
			addFinding("migration-bottleneck-network", "info", "MIGRATION_BOTTLENECK_NETWORK",
				"Network bandwidth bottleneck",
				"Observed migration throughput is near the declared private migration network capacity.",
				"migration_throughput_mbps_avg", obs, 0, hasObs, false,
				"Isolate live migrations on a dedicated 10/25GbE VLAN or enable multifd compression.")
		case "disk":
			obs, hasObs := metrics["migration_throughput_mbps_avg"]
			addFinding("migration-bottleneck-disk", "info", "MIGRATION_BOTTLENECK_DISK",
				"Storage write bottleneck",
				"Observed migration throughput is near the declared target storage write capacity.",
				"migration_throughput_mbps_avg", obs, 0, hasObs, false,
				"Check target pool queue depth, ZFS sync writes, or Ceph backfill pressure.")
		}
	}

	if snap.Availability == opsanalytics.AvailabilityDegraded {
		addFinding("migration-partial-telemetry", "info", "MIGRATION_PARTIAL_TELEMETRY",
			"Partial migration telemetry",
			snap.Reason,
			"", 0, 0, false, false,
			"Verify all libvirt/QEMU job stats probes and migration job history stores are reachable.")
	}

	return rep, nil
}
