package kubernetes

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/sparkve/sparkved/internal/opsanalytics"
)

func int64Ptr(v int64) *int64       { return &v }
func float64Ptr(v float64) *float64 { return &v }

func TestCollectAndAnalyzeAvailable(t *testing.T) {
	fixedNow := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	payload := ClusterPayload{
		Nodes: []NodeStatus{
			{Name: "n1", Ready: true, CPUCapacityMillis: 4000, MemoryCapacityBytes: 8000},
			{Name: "n2", Ready: false, DiskPressure: true, CPUCapacityMillis: 4000, MemoryCapacityBytes: 8000},
		},
		Pods: []PodStatus{
			{
				Namespace: "prod", Name: "api", Phase: "Running", Restarts: 12, CrashLoopBackOff: true,
				CPURequestMillis: 1000, CPULimitMillis: 2000, CPUUsageMillis: int64Ptr(1800),
				MemoryRequestBytes: 2000, MemoryLimitBytes: 4000, MemoryUsageBytes: int64Ptr(3600),
			},
			{Namespace: "prod", Name: "batch", Phase: "Pending"},
		},
		PVCs: []PVCStatus{
			{Namespace: "prod", Name: "db-data", Phase: "Bound", CapacityBytes: 100, UsedBytes: int64Ptr(90), DailyGrowthBytes: float64Ptr(2)},
		},
		Certificates: []CertStatus{
			{Name: "apiserver", DaysUntilExpiry: 5, Valid: true},
		},
		Etcd: &EtcdStatus{Available: true, Healthy: false, DBSizeBytes: 50000000, LeaderIDPresent: true, HasAlarms: true},
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}

	c := NewCollector(Sources{
		Now:   func() time.Time { return fixedNow },
		Probe: func(_ context.Context) (json.RawMessage, error) { return raw, nil },
	})
	snap, err := c.Collect(context.Background(), opsanalytics.CollectRequest{Domain: opsanalytics.DomainKubernetes})
	if err != nil {
		t.Fatalf("Collect error = %v", err)
	}
	if snap.Availability != opsanalytics.AvailabilityAvailable {
		t.Fatalf("Availability = %s, want available (reason=%s)", snap.Availability, snap.Reason)
	}

	got := metricMap(snap)
	if math.Abs(got["k8s_cpu_usage_vs_limits_pct"]-90.0) > 0.01 {
		t.Fatalf("k8s_cpu_usage_vs_limits_pct = %v, want 90.0", got["k8s_cpu_usage_vs_limits_pct"])
	}
	if math.Abs(got["k8s_pvc_min_runway_days"]-5.0) > 0.01 {
		t.Fatalf("k8s_pvc_min_runway_days = %v, want 5.0", got["k8s_pvc_min_runway_days"])
	}

	rep, err := c.Analyze(snap)
	if err != nil {
		t.Fatalf("Analyze error = %v", err)
	}
	codes := findingCodes(rep)
	for _, want := range []string{
		"K8S_NODE_NOT_READY",
		"K8S_NODE_PRESSURE",
		"K8S_POD_CRASHLOOP",
		"K8S_POD_PENDING",
		"K8S_POD_RESTARTS_HIGH",
		"K8S_RESOURCE_LIMIT_PRESSURE",
		"K8S_PVC_RUNWAY_LOW",
		"K8S_PVC_USAGE_HIGH",
		"K8S_CERT_EXPIRING",
		"K8S_ETCD_UNHEALTHY",
	} {
		if !codes[want] {
			t.Errorf("missing expected finding code %s (got %v)", want, codes)
		}
	}
}

func TestCollectDegradedWithoutEtcd(t *testing.T) {
	payload := ClusterPayload{
		Nodes: []NodeStatus{{Name: "worker-1", Ready: true}},
	}
	raw, _ := json.Marshal(payload)
	c := NewCollector(Sources{
		Probe: func(_ context.Context) (json.RawMessage, error) { return raw, nil },
	})
	snap, err := c.Collect(context.Background(), opsanalytics.CollectRequest{Domain: opsanalytics.DomainKubernetes})
	if err != nil {
		t.Fatalf("Collect error = %v", err)
	}
	if snap.Availability != opsanalytics.AvailabilityDegraded {
		t.Fatalf("Availability = %s, want degraded", snap.Availability)
	}
	if !strings.Contains(snap.Reason, "etcd status unavailable") {
		t.Fatalf("unexpected reason: %q", snap.Reason)
	}
}

func TestCollectUnavailableFailClosed(t *testing.T) {
	c := NewCollector(Sources{
		Probe: func(_ context.Context) (json.RawMessage, error) {
			return nil, errors.New("NOT_CONFIGURED: kubernetes probe is not yet configured in sparkved-helper")
		},
	})
	snap, err := c.Collect(context.Background(), opsanalytics.CollectRequest{Domain: opsanalytics.DomainKubernetes})
	if err != nil {
		t.Fatalf("Collect error = %v", err)
	}
	if snap.Availability != opsanalytics.AvailabilityUnavailable || len(snap.Series) != 0 {
		t.Fatalf("want unavailable empty snapshot, got %s len=%d", snap.Availability, len(snap.Series))
	}
}

func metricMap(snap opsanalytics.TelemetrySnapshot) map[string]float64 {
	out := make(map[string]float64, len(snap.Series))
	for _, pt := range snap.Series {
		if pt.Value != nil {
			out[pt.Metric] = *pt.Value
		}
	}
	return out
}

func findingCodes(rep opsanalytics.AnalyticsReport) map[string]bool {
	out := make(map[string]bool, len(rep.Findings))
	for _, f := range rep.Findings {
		out[f.Code] = true
	}
	return out
}
