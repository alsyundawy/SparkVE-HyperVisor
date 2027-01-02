// Package vmware provides VMware vSphere/ESXi import telemetry and analytics.
package vmware

import (
	"fmt"
	"slices"

	"github.com/sparkve/sparkved/internal/opsanalytics"
)

// AnalyzeVMwareImports produces deterministic findings from a VMware TelemetrySnapshot.
func AnalyzeVMwareImports(snap opsanalytics.TelemetrySnapshot) (opsanalytics.AnalyticsReport, error) {
	return defaultCollector.Analyze(snap)
}

// Analyze evaluates ESXi host connectivity, datastore headroom, VirtIO readiness,
// .vmdk/.ova/virt-v2v throughput, failure taxonomy, and import wave ETA.
func (c *Collector) Analyze(snap opsanalytics.TelemetrySnapshot) (opsanalytics.AnalyticsReport, error) {
	now := c.sources.Now().UTC()
	rep := opsanalytics.AnalyticsReport{
		Domain:        opsanalytics.DomainVMware,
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

	if total, ok := metrics["vmware_hosts_total"]; ok {
		if connected, okConn := metrics["vmware_hosts_connected"]; okConn && connected < total {
			addFinding("vmware-host-disconnected", "critical", "VMWARE_HOST_DISCONNECTED",
				"Disconnected ESXi host(s)",
				fmt.Sprintf("%.0f of %.0f ESXi hosts are not connected to vCenter.", total-connected, total),
				"vmware_hosts_connected", connected, total, true, true,
				"Restore management connectivity to disconnected ESXi hosts before launching migration waves.")
		}
	}

	if inacc, ok := metrics["vmware_datastores_inaccessible"]; ok && inacc >= 1 {
		addFinding("vmware-datastore-inaccessible", "critical", "VMWARE_DATASTORE_INACCESSIBLE",
			"Inaccessible VMware datastore(s)",
			fmt.Sprintf("%.0f datastore(s) are currently inaccessible.", inacc),
			"vmware_datastores_inaccessible", inacc, 0, true, true,
			"Check NFS/iSCSI/FC storage paths and exclude affected datastores from active exports.")
	}

	if minFree, ok := metrics["vmware_datastore_min_free_ratio"]; ok {
		switch {
		case minFree < 0.10:
			addFinding("vmware-datastore-low-critical", "critical", "VMWARE_DATASTORE_LOW_FREE",
				"Critical datastore free space",
				fmt.Sprintf("Lowest datastore free ratio is %.1f%% (< 10%%).", minFree*100),
				"vmware_datastore_min_free_ratio", minFree, 0.10, true, true,
				"Reclaim unused snapshots/templates before taking export snapshots for OVA/VMDK conversion.")
		case minFree < 0.20:
			addFinding("vmware-datastore-low-warning", "warning", "VMWARE_DATASTORE_LOW_FREE",
				"Low datastore free space",
				fmt.Sprintf("Lowest datastore free ratio is %.1f%% (< 20%%).", minFree*100),
				"vmware_datastore_min_free_ratio", minFree, 0.20, true, true,
				"Monitor snapshot growth during bulk VM exports.")
		}
	}

	if readyRatio, ok := metrics["vmware_virtio_ready_ratio"]; ok && readyRatio < 1.0 {
		sev := "warning"
		if readyRatio < 0.50 {
			sev = "critical"
		}
		addFinding("vmware-virtio-readiness", sev, "VMWARE_VIRTIO_NOT_READY",
			"Guests missing VirtIO readiness",
			fmt.Sprintf("%.1f%% of inspected VMs are VirtIO-ready.", readyRatio*100),
			"vmware_virtio_ready_ratio", readyRatio, 1.0, true, true,
			"Install virtio-win drivers (Windows) or rebuild initramfs with virtio modules (Linux) before cutover.")
	}

	if successRatio, ok := metrics["vmware_import_success_ratio"]; ok {
		failRatio := 1.0 - successRatio
		switch {
		case failRatio >= 0.30:
			addFinding("vmware-import-fail-critical", "critical", "VMWARE_IMPORT_FAILURE_RATE_HIGH",
				"High VMware import failure rate",
				fmt.Sprintf("%.1f%% of VMware imports failed (>= 30%%).", failRatio*100),
				"vmware_import_success_ratio", successRatio, 0.70, true, true,
				"Pause automated migration waves and resolve dominant failure taxonomy causes first.")
		case failRatio >= 0.15:
			addFinding("vmware-import-fail-warning", "warning", "VMWARE_IMPORT_FAILURE_RATE_HIGH",
				"Elevated VMware import failure rate",
				fmt.Sprintf("%.1f%% of VMware imports failed (>= 15%%).", failRatio*100),
				"vmware_import_success_ratio", successRatio, 0.85, true, true,
				"Inspect failed virt-v2v/OVA logs before scheduling additional VMs.")
		}
	}

	if avgTP, ok := metrics["vmware_import_throughput_mbps_avg"]; ok && avgTP > 0 && avgTP < 25 {
		addFinding("vmware-import-throughput-low", "warning", "VMWARE_IMPORT_THROUGHPUT_LOW",
			"Low VMware import throughput",
			fmt.Sprintf("Average .vmdk/.ova/virt-v2v throughput is %.1f MB/s (< 25 MB/s).", avgTP),
			"vmware_import_throughput_mbps_avg", avgTP, 25, true, true,
			"Prefer VDDK/NBD over HTTPS NFC where licensed, and check source ESXi NIC saturation.")
	}

	if eta, ok := metrics["vmware_import_eta_seconds"]; ok && eta >= 14400 {
		addFinding("vmware-import-eta-long", "warning", "VMWARE_IMPORT_ETA_LONG",
			"Long VMware import wave ETA",
			fmt.Sprintf("Estimated remaining import wave duration is %.1f hours (>= 4h).", eta/3600.0),
			"vmware_import_eta_seconds", eta, 14400, true, true,
			"Split large imports across staggered maintenance windows.")
	}

	if tax, ok := snap.Summary["failureTaxonomy"].(map[string]int); ok && len(tax) > 0 {
		cats := make([]string, 0, len(tax))
		for k, v := range tax {
			if v > 0 {
				cats = append(cats, k)
			}
		}
		slices.Sort(cats)
		if len(cats) > 0 {
			dominant := cats[0]
			for _, k := range cats[1:] {
				if tax[k] > tax[dominant] {
					dominant = k
				}
			}
			addFinding("vmware-failure-taxonomy", "warning", "VMWARE_IMPORT_FAILURE_TAXONOMY",
				"Dominant import failure category identified",
				fmt.Sprintf("Most frequent VMware import failure category: %s (%d occurrence(s)).", dominant, tax[dominant]),
				"", float64(tax[dominant]), 0, true, false,
				remediationForFailureCategory(dominant))
		}
	}

	if snap.Availability == opsanalytics.AvailabilityDegraded {
		addFinding("vmware-partial-telemetry", "info", "VMWARE_PARTIAL_TELEMETRY",
			"Partial VMware discovery telemetry",
			snap.Reason,
			"", 0, 0, false, false,
			"Verify vCenter REST session permissions or optional govc probe connectivity.")
	}

	return rep, nil
}

func remediationForFailureCategory(cat string) string {
	switch cat {
	case "auth":
		return "Rotate or refresh the vCenter API session token and verify RBAC read privileges."
	case "network":
		return "Check TLS trust, firewall rules (TCP 443/902), and packet loss between SparkVE and ESXi."
	case "format":
		return "Validate OVF manifest checksums and ensure VMDK descriptors are intact before running virt-v2v."
	case "virtio_driver":
		return "Pre-inject virtio-win drivers or kernel virtio modules prior to conversion."
	case "storage_space":
		return "Expand the target SparkVE staging pool before retrying imports."
	case "permission":
		return "Grant datastore browse and snapshot export permissions to the migration service account."
	case "timeout":
		return "Increase import deadline thresholds or reduce concurrent conversion jobs."
	default:
		return "Inspect virt-v2v stderr logs via the diagnostic task viewer."
	}
}
