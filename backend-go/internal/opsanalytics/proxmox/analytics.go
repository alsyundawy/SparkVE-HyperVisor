// Package proxmox provides Proxmox VE migration telemetry and analytics.
package proxmox

import (
	"fmt"

	"github.com/sparkve/sparkved/internal/opsanalytics"
)

// AnalyzeProxmoxImports produces deterministic findings from a Proxmox TelemetrySnapshot.
func AnalyzeProxmoxImports(snap opsanalytics.TelemetrySnapshot) (opsanalytics.AnalyticsReport, error) {
	return defaultCollector.Analyze(snap)
}

// Analyze evaluates PVE quorum health, .vma/vzdump-lxc CRC integrity and error rates,
// unprivileged UID map readiness/conflicts, target storage sizing, and import ETA.
func (c *Collector) Analyze(snap opsanalytics.TelemetrySnapshot) (opsanalytics.AnalyticsReport, error) {
	now := c.sources.Now().UTC()
	rep := opsanalytics.AnalyticsReport{
		Domain:        opsanalytics.DomainProxmox,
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

	if q, ok := metrics["proxmox_cluster_quorate"]; ok && q == 0 {
		addFinding("proxmox-quorum-lost", "critical", "PROXMOX_CLUSTER_QUORUM_LOST",
			"Source Proxmox cluster lost quorum",
			"Source PVE cluster reports quorate=0.",
			"proxmox_cluster_quorate", q, 1, true, true,
			"Avoid live backup pulls from an unquorate source cluster until quorum is stabilized.")
	}

	if total, ok := metrics["proxmox_cluster_nodes_total"]; ok {
		if online, okOn := metrics["proxmox_cluster_nodes_online"]; okOn && online < total {
			sev := "warning"
			if online == 0 {
				sev = "critical"
			}
			addFinding("proxmox-node-offline", sev, "PROXMOX_CLUSTER_NODE_OFFLINE",
				"Source Proxmox node(s) offline",
				fmt.Sprintf("%.0f of %.0f PVE nodes are offline.", total-online, total),
				"proxmox_cluster_nodes_online", online, total, true, true,
				"Restore offline PVE nodes or reschedule exports from online cluster members.")
		}
	}

	if crcFail, ok := metrics["proxmox_import_crc_failed_count"]; ok && crcFail >= 1 {
		addFinding("proxmox-crc-failed", "critical", "PROXMOX_CRC_CHECK_FAILED",
			"VMA/LXC archive CRC verification failed",
			fmt.Sprintf("%.0f archive(s) failed CRC/integrity validation during import.", crcFail),
			"proxmox_import_crc_failed_count", crcFail, 0, true, true,
			"Quarantine corrupted backup files and re-transfer from the source PVE storage with checksum verification.")
	}

	if errRatio, ok := metrics["proxmox_import_error_ratio"]; ok {
		switch {
		case errRatio >= 0.25:
			addFinding("proxmox-import-err-critical", "critical", "PROXMOX_IMPORT_ERROR_RATE_HIGH",
				"High Proxmox import error rate",
				fmt.Sprintf("%.1f%% of Proxmox archive imports failed (>= 25%%).", errRatio*100),
				"proxmox_import_error_ratio", errRatio, 0.25, true, true,
				"Halt batch imports and inspect VMA header/compression compatibility logs.")
		case errRatio >= 0.10:
			addFinding("proxmox-import-err-warning", "warning", "PROXMOX_IMPORT_ERROR_RATE_HIGH",
				"Elevated Proxmox import error rate",
				fmt.Sprintf("%.1f%% of Proxmox archive imports failed (>= 10%%).", errRatio*100),
				"proxmox_import_error_ratio", errRatio, 0.10, true, true,
				"Review failed archive errors before continuing bulk import waves.")
		}
	}

	if conflicts, ok := metrics["proxmox_unprivileged_uidmap_conflicts"]; ok && conflicts >= 1 {
		addFinding("proxmox-uidmap-conflict", "critical", "PROXMOX_UIDMAP_CONFLICT",
			"Unprivileged LXC UID/GID mapping conflict",
			fmt.Sprintf("%.0f unprivileged CT(s) have conflicting /etc/subuid or /etc/subgid ranges.", conflicts),
			"proxmox_unprivileged_uidmap_conflicts", conflicts, 0, true, true,
			"Allocate disjoint subuid/subgid ranges per container namespace before restoring vzdump-lxc archives.")
	}

	if readyRatio, ok := metrics["proxmox_unprivileged_uidmap_ready_ratio"]; ok && readyRatio < 1.0 {
		addFinding("proxmox-uidmap-not-ready", "warning", "PROXMOX_UIDMAP_NOT_READY",
			"Unprivileged LXC UID/GID map incomplete",
			fmt.Sprintf("%.1f%% of unprivileged containers have valid subuid/subgid mappings.", readyRatio*100),
			"proxmox_unprivileged_uidmap_ready_ratio", readyRatio, 1.0, true, true,
			"Configure /etc/subuid and /etc/subgid entries on the target host prior to LXC import.")
	}

	if shortfall, ok := metrics["proxmox_target_storage_shortfall_bytes"]; ok && shortfall > 0 {
		addFinding("proxmox-storage-shortfall", "critical", "PROXMOX_TARGET_STORAGE_INSUFFICIENT",
			"Target storage pool insufficient for recommended sizing",
			fmt.Sprintf("Target pool is short by %.2f GiB compared to recommended import sizing (1.25x raw).", shortfall/(1024*1024*1024)),
			"proxmox_target_storage_shortfall_bytes", shortfall, 0, true, true,
			"Expand the destination ZFS/Ceph pool or select a larger storage target before starting imports.")
	} else if recBytes, hasRec := metrics["proxmox_target_storage_recommended_bytes"]; hasRec && recBytes > 0 {
		if freeBytes, hasFree := metrics["proxmox_target_storage_free_bytes"]; hasFree && freeBytes < recBytes*1.15 {
			addFinding("proxmox-storage-tight", "warning", "PROXMOX_TARGET_STORAGE_TIGHT",
				"Target storage headroom is tight",
				fmt.Sprintf("Free space (%.2f GiB) is within 15%% of recommended import size (%.2f GiB).", freeBytes/(1024*1024*1024), recBytes/(1024*1024*1024)),
				"proxmox_target_storage_free_bytes", freeBytes, recBytes*1.15, true, true,
				"Monitor pool free space and snapshot retention during extraction.")
		}
	}

	if vmaTP, ok := metrics["proxmox_vma_throughput_mbps_avg"]; ok && vmaTP > 0 && vmaTP < 30 {
		addFinding("proxmox-vma-tp-low", "warning", "PROXMOX_IMPORT_THROUGHPUT_LOW",
			"Low VMA import throughput",
			fmt.Sprintf("Average .vma import throughput is %.1f MB/s (< 30 MB/s).", vmaTP),
			"proxmox_vma_throughput_mbps_avg", vmaTP, 30, true, true,
			"Check decompression CPU pressure, zstd settings, and destination pool write latency.")
	}

	if eta, ok := metrics["proxmox_import_eta_seconds"]; ok && eta >= 14400 {
		addFinding("proxmox-import-eta-long", "warning", "PROXMOX_IMPORT_ETA_LONG",
			"Long Proxmox import ETA",
			fmt.Sprintf("Estimated remaining import duration is %.1f hours (>= 4h).", eta/3600.0),
			"proxmox_import_eta_seconds", eta, 14400, true, true,
			"Stage archives locally or parallelize non-overlapping target pools.")
	}

	if snap.Availability == opsanalytics.AvailabilityDegraded {
		addFinding("proxmox-partial-telemetry", "info", "PROXMOX_PARTIAL_TELEMETRY",
			"Partial Proxmox telemetry",
			snap.Reason,
			"", 0, 0, false, false,
			"Verify optional PVE REST token permissions and ensure import jobs emit CRC and throughput stats.")
	}

	return rep, nil
}
