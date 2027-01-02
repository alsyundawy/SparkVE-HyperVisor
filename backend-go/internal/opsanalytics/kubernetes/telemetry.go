// Package kubernetes implements the OPERATIONS domain collector and health analyzer
// for Kubernetes / k3s node readiness/pressure, pod restarts/CrashLoopBackOff,
// resource requests/limits/usage, Pending pods, PVC runway, and cert/etcd health.
package kubernetes

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/sparkve/sparkved/internal/helperclient"
	"github.com/sparkve/sparkved/internal/helperproto"
	"github.com/sparkve/sparkved/internal/opsanalytics"
)

// NodeStatus captures observed readiness, pressure conditions, and allocatable capacity.
type NodeStatus struct {
	Name                string `json:"name"`
	Ready               bool   `json:"ready"`
	MemoryPressure      bool   `json:"memoryPressure"`
	DiskPressure        bool   `json:"diskPressure"`
	PIDPressure         bool   `json:"pidPressure"`
	NetworkUnavailable  bool   `json:"networkUnavailable"`
	CPUCapacityMillis   int64  `json:"cpuCapacityMillis"`
	MemoryCapacityBytes int64  `json:"memoryCapacityBytes"`
}

// PodStatus captures observed pod phase, restart counts, and resource requests/limits/usage.
type PodStatus struct {
	Namespace          string `json:"namespace"`
	Name               string `json:"name"`
	Phase              string `json:"phase"`
	Restarts           int    `json:"restarts"`
	CrashLoopBackOff   bool   `json:"crashLoopBackOff"`
	CPURequestMillis   int64  `json:"cpuRequestMillis"`
	CPULimitMillis     int64  `json:"cpuLimitMillis"`
	CPUUsageMillis     *int64 `json:"cpuUsageMillis,omitempty"`
	MemoryRequestBytes int64  `json:"memoryRequestBytes"`
	MemoryLimitBytes   int64  `json:"memoryLimitBytes"`
	MemoryUsageBytes   *int64 `json:"memoryUsageBytes,omitempty"`
}

// PVCStatus captures observed volume capacity, usage, and optional daily growth rate.
type PVCStatus struct {
	Namespace        string   `json:"namespace"`
	Name             string   `json:"name"`
	Phase            string   `json:"phase"`
	CapacityBytes    int64    `json:"capacityBytes"`
	UsedBytes        *int64   `json:"usedBytes,omitempty"`
	DailyGrowthBytes *float64 `json:"dailyGrowthBytes,omitempty"`
}

// CertStatus captures cluster/control-plane certificate validity and expiry horizon.
type CertStatus struct {
	Name            string  `json:"name"`
	DaysUntilExpiry float64 `json:"daysUntilExpiry"`
	Valid           bool    `json:"valid"`
}

// EtcdStatus captures observed etcd cluster health and database footprint.
type EtcdStatus struct {
	Available       bool  `json:"available"`
	Healthy         bool  `json:"healthy"`
	DBSizeBytes     int64 `json:"dbSizeBytes"`
	LeaderIDPresent bool  `json:"leaderIdPresent"`
	HasAlarms       bool  `json:"hasAlarms"`
}

// ClusterPayload defines the normalized JSON result contract returned by sparkved-helper
// for helperproto.MethodOrchProbe with Kind="kubernetes".
type ClusterPayload struct {
	Nodes        []NodeStatus `json:"nodes,omitempty"`
	Pods         []PodStatus  `json:"pods,omitempty"`
	PVCs         []PVCStatus  `json:"pvcs,omitempty"`
	Certificates []CertStatus `json:"certificates,omitempty"`
	Etcd         *EtcdStatus  `json:"etcd,omitempty"`
	Warnings     []string     `json:"warnings,omitempty"`
}

// Sources injects live Kubernetes probes so unit tests run deterministically
// without mocking or fabricating data in production code.
type Sources struct {
	Probe func(ctx context.Context) (json.RawMessage, error)
	Now   func() time.Time
}

// DefaultSources routes local Kubernetes probing through sparkved-helper (MethodOrchProbe).
func DefaultSources() Sources {
	return Sources{
		Probe: defaultHelperProbe,
		Now:   func() time.Time { return time.Now().UTC() },
	}
}

type orchProbeEnvelope struct {
	Kind string          `json:"kind"`
	Data json.RawMessage `json:"data"`
}

func defaultHelperProbe(ctx context.Context) (json.RawMessage, error) {
	var resp orchProbeEnvelope
	params := helperproto.OrchProbeParams{Kind: "kubernetes"}
	if err := helperclient.New("", 0).Call(ctx, helperproto.MethodOrchProbe, params, &resp); err != nil {
		return nil, err
	}
	return resp.Data, nil
}

// Collector implements opsanalytics.Collector for opsanalytics.DomainKubernetes.
type Collector struct {
	sources Sources
}

var _ opsanalytics.Collector = (*Collector)(nil)

// NewCollector builds a Kubernetes Collector using s, filling nil hooks from DefaultSources().
func NewCollector(s Sources) *Collector {
	def := DefaultSources()
	if s.Probe == nil {
		s.Probe = def.Probe
	}
	if s.Now == nil {
		s.Now = def.Now
	}
	return &Collector{sources: s}
}

var defaultCollector = NewCollector(Sources{})

// CollectKubernetesTelemetry collects a fail-closed snapshot for opsanalytics.DomainKubernetes.
func CollectKubernetesTelemetry(ctx context.Context, req opsanalytics.CollectRequest) (opsanalytics.TelemetrySnapshot, error) {
	return defaultCollector.Collect(ctx, req)
}

// Collect queries Kubernetes telemetry through Sources.Probe and fails closed with
// AvailabilityUnavailable whenever the helper probe fails or returns no live data.
func (c *Collector) Collect(ctx context.Context, req opsanalytics.CollectRequest) (opsanalytics.TelemetrySnapshot, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	now := c.sources.Now().UTC()
	nodeID := strings.TrimSpace(req.NodeID)
	if nodeID == "" {
		nodeID = "local"
	}
	window := strings.TrimSpace(req.Window)
	if window == "" {
		window = "1h"
	}

	raw, err := c.sources.Probe(ctx)
	if err != nil {
		return opsanalytics.UnavailableSnapshot(opsanalytics.DomainKubernetes, nodeID, window, err.Error()), nil
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return opsanalytics.UnavailableSnapshot(opsanalytics.DomainKubernetes, nodeID, window, "kubernetes probe returned empty payload"), nil
	}

	var payload ClusterPayload
	if err := json.Unmarshal(trimmed, &payload); err != nil {
		return opsanalytics.UnavailableSnapshot(opsanalytics.DomainKubernetes, nodeID, window, fmt.Sprintf("invalid kubernetes probe payload: %v", err)), nil
	}

	totalObjects := len(payload.Nodes) + len(payload.Pods) + len(payload.PVCs) + len(payload.Certificates)
	if totalObjects == 0 && payload.Etcd == nil {
		return opsanalytics.UnavailableSnapshot(opsanalytics.DomainKubernetes, nodeID, window, "kubernetes probe contained no observed cluster objects"), nil
	}

	warnings := make([]string, 0, len(payload.Warnings)+1)
	warnings = append(warnings, payload.Warnings...)

	series := make([]opsanalytics.SeriesPoint, 0, 32)
	addMetric := func(metric string, val float64, unit string) {
		if math.IsNaN(val) || math.IsInf(val, 0) {
			return
		}
		v := val
		series = append(series, opsanalytics.SeriesPoint{
			Timestamp: now,
			Metric:    metric,
			Value:     &v,
			Unit:      unit,
		})
	}

	// Nodes: Ready / Pressure / Capacity.
	var (
		nodesReady       int
		nodesNotReady    int
		nodesPressure    int
		nodesMemPressure int
		nodesDiskPress   int
		nodesPIDPressure int
		totalCPUCap      int64
		totalMemCap      int64
	)
	for _, n := range payload.Nodes {
		if n.Ready {
			nodesReady++
		} else {
			nodesNotReady++
		}
		if n.MemoryPressure || n.DiskPressure || n.PIDPressure || n.NetworkUnavailable {
			nodesPressure++
		}
		if n.MemoryPressure {
			nodesMemPressure++
		}
		if n.DiskPressure {
			nodesDiskPress++
		}
		if n.PIDPressure {
			nodesPIDPressure++
		}
		if n.CPUCapacityMillis > 0 {
			totalCPUCap += n.CPUCapacityMillis
		}
		if n.MemoryCapacityBytes > 0 {
			totalMemCap += n.MemoryCapacityBytes
		}
	}
	if len(payload.Nodes) > 0 {
		addMetric("k8s_nodes_total", float64(len(payload.Nodes)), "count")
		addMetric("k8s_nodes_ready", float64(nodesReady), "count")
		addMetric("k8s_nodes_not_ready", float64(nodesNotReady), "count")
		addMetric("k8s_nodes_pressure", float64(nodesPressure), "count")
		addMetric("k8s_nodes_memory_pressure", float64(nodesMemPressure), "count")
		addMetric("k8s_nodes_disk_pressure", float64(nodesDiskPress), "count")
		addMetric("k8s_nodes_pid_pressure", float64(nodesPIDPressure), "count")
	}

	// Pods: restarts, CrashLoopBackOff, Pending, requests vs limits vs usage.
	var (
		podsRunning   int
		podsPending   int
		podsFailed    int
		totalRestarts int
		crashLoops    int
		cpuReqMillis  int64
		cpuLimMillis  int64
		cpuUseMillis  int64
		hasCPUUse     bool
		memReqBytes   int64
		memLimBytes   int64
		memUseBytes   int64
		hasMemUse     bool
	)
	for _, p := range payload.Pods {
		switch strings.ToLower(strings.TrimSpace(p.Phase)) {
		case "running":
			podsRunning++
		case "pending":
			podsPending++
		case "failed":
			podsFailed++
		}
		if p.Restarts > 0 {
			totalRestarts += p.Restarts
		}
		if p.CrashLoopBackOff {
			crashLoops++
		}
		if p.CPURequestMillis > 0 {
			cpuReqMillis += p.CPURequestMillis
		}
		if p.CPULimitMillis > 0 {
			cpuLimMillis += p.CPULimitMillis
		}
		if p.CPUUsageMillis != nil && *p.CPUUsageMillis >= 0 {
			hasCPUUse = true
			cpuUseMillis += *p.CPUUsageMillis
		}
		if p.MemoryRequestBytes > 0 {
			memReqBytes += p.MemoryRequestBytes
		}
		if p.MemoryLimitBytes > 0 {
			memLimBytes += p.MemoryLimitBytes
		}
		if p.MemoryUsageBytes != nil && *p.MemoryUsageBytes >= 0 {
			hasMemUse = true
			memUseBytes += *p.MemoryUsageBytes
		}
	}
	if len(payload.Pods) > 0 {
		addMetric("k8s_pods_total", float64(len(payload.Pods)), "count")
		addMetric("k8s_pods_running", float64(podsRunning), "count")
		addMetric("k8s_pods_pending", float64(podsPending), "count")
		addMetric("k8s_pods_failed", float64(podsFailed), "count")
		addMetric("k8s_pod_restarts_total", float64(totalRestarts), "count")
		addMetric("k8s_pods_crashloop", float64(crashLoops), "count")
		addMetric("k8s_cpu_requests_millis", float64(cpuReqMillis), "millicores")
		addMetric("k8s_cpu_limits_millis", float64(cpuLimMillis), "millicores")
		addMetric("k8s_memory_requests_bytes", float64(memReqBytes), "bytes")
		addMetric("k8s_memory_limits_bytes", float64(memLimBytes), "bytes")
		if totalCPUCap > 0 {
			addMetric("k8s_cpu_requests_vs_capacity_pct", round2(float64(cpuReqMillis)/float64(totalCPUCap)*100.0), "percent")
		}
		if totalMemCap > 0 {
			addMetric("k8s_memory_requests_vs_capacity_pct", round2(float64(memReqBytes)/float64(totalMemCap)*100.0), "percent")
		}
		if hasCPUUse {
			addMetric("k8s_cpu_usage_millis", float64(cpuUseMillis), "millicores")
			if cpuReqMillis > 0 {
				addMetric("k8s_cpu_usage_vs_requests_pct", round2(float64(cpuUseMillis)/float64(cpuReqMillis)*100.0), "percent")
			}
			if cpuLimMillis > 0 {
				addMetric("k8s_cpu_usage_vs_limits_pct", round2(float64(cpuUseMillis)/float64(cpuLimMillis)*100.0), "percent")
			}
		}
		if hasMemUse {
			addMetric("k8s_memory_usage_bytes", float64(memUseBytes), "bytes")
			if memReqBytes > 0 {
				addMetric("k8s_memory_usage_vs_requests_pct", round2(float64(memUseBytes)/float64(memReqBytes)*100.0), "percent")
			}
			if memLimBytes > 0 {
				addMetric("k8s_memory_usage_vs_limits_pct", round2(float64(memUseBytes)/float64(memLimBytes)*100.0), "percent")
			}
		}
	}

	// PVCs: usage % and runway days.
	var (
		maxPVCUsedPct float64
		hasPVCUsed    bool
		minRunwayDays float64
		hasRunway     bool
	)
	for _, pvc := range payload.PVCs {
		if pvc.CapacityBytes > 0 && pvc.UsedBytes != nil && *pvc.UsedBytes >= 0 {
			pct := (float64(*pvc.UsedBytes) / float64(pvc.CapacityBytes)) * 100.0
			if !hasPVCUsed || pct > maxPVCUsedPct {
				hasPVCUsed = true
				maxPVCUsedPct = pct
			}
			if pvc.DailyGrowthBytes != nil && *pvc.DailyGrowthBytes > 0 {
				rem := float64(pvc.CapacityBytes - *pvc.UsedBytes)
				if rem < 0 {
					rem = 0
				}
				days := rem / *pvc.DailyGrowthBytes
				if !hasRunway || days < minRunwayDays {
					hasRunway = true
					minRunwayDays = days
				}
			}
		}
	}
	if len(payload.PVCs) > 0 {
		addMetric("k8s_pvcs_total", float64(len(payload.PVCs)), "count")
		if hasPVCUsed {
			addMetric("k8s_pvc_used_max_pct", round2(maxPVCUsedPct), "percent")
		}
		if hasRunway {
			addMetric("k8s_pvc_min_runway_days", round2(minRunwayDays), "days")
		}
	}

	// Certificates: validity and minimum expiry horizon.
	if len(payload.Certificates) > 0 {
		invalidCerts := 0
		minDays := payload.Certificates[0].DaysUntilExpiry
		for _, cert := range payload.Certificates {
			if !cert.Valid || cert.DaysUntilExpiry <= 0 {
				invalidCerts++
			}
			if cert.DaysUntilExpiry < minDays {
				minDays = cert.DaysUntilExpiry
			}
		}
		addMetric("k8s_certs_total", float64(len(payload.Certificates)), "count")
		addMetric("k8s_certs_invalid", float64(invalidCerts), "count")
		addMetric("k8s_cert_min_days_expiry", round2(minDays), "days")
	}

	// Etcd health.
	if payload.Etcd != nil && payload.Etcd.Available {
		if payload.Etcd.Healthy {
			addMetric("k8s_etcd_healthy", 1, "bool")
		} else {
			addMetric("k8s_etcd_healthy", 0, "bool")
		}
		if payload.Etcd.HasAlarms {
			addMetric("k8s_etcd_alarms", 1, "bool")
		} else {
			addMetric("k8s_etcd_alarms", 0, "bool")
		}
		if payload.Etcd.LeaderIDPresent {
			addMetric("k8s_etcd_has_leader", 1, "bool")
		} else {
			addMetric("k8s_etcd_has_leader", 0, "bool")
		}
		if payload.Etcd.DBSizeBytes >= 0 {
			addMetric("k8s_etcd_db_size_bytes", float64(payload.Etcd.DBSizeBytes), "bytes")
		}
	} else if len(payload.Nodes) > 0 {
		warnings = append(warnings, "etcd status unavailable")
	}

	summary := map[string]any{
		"nodesTotal": len(payload.Nodes),
		"podsTotal":  len(payload.Pods),
		"pvcsTotal":  len(payload.PVCs),
		"certsTotal": len(payload.Certificates),
	}

	availability := opsanalytics.AvailabilityAvailable
	reason := ""
	if len(warnings) > 0 {
		availability = opsanalytics.AvailabilityDegraded
		reason = strings.Join(warnings, "; ")
		summary["warnings"] = warnings
	}

	return opsanalytics.TelemetrySnapshot{
		Domain:        opsanalytics.DomainKubernetes,
		NodeID:        nodeID,
		Window:        window,
		SchemaVersion: opsanalytics.SchemaVersionV1,
		Availability:  availability,
		Reason:        reason,
		CollectedAt:   now,
		Series:        series,
		Summary:       summary,
	}, nil
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}
