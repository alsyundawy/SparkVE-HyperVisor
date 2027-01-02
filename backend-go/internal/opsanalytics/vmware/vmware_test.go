package vmware

import (
	"context"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/sparkve/sparkved/internal/opsanalytics"
)

func boolp(v bool) *bool      { return &v }
func f64p(v float64) *float64 { return &v }

func TestCollectAndAnalyzeAvailable(t *testing.T) {
	fixedNow := time.Date(2026, 11, 15, 11, 0, 0, 0, time.UTC)
	c := NewCollector(Sources{
		Now: func() time.Time { return fixedNow },
		Probe: func(_ context.Context) (VCenterPayload, error) {
			return VCenterPayload{
				Source:   "vcenter_rest",
				Endpoint: "vcenter.lab.local",
				Hosts: []HostInfo{
					{Name: "esxi-01", ConnectionState: "connected"},
					{Name: "esxi-02", ConnectionState: "disconnected"},
				},
				Datastores: []Datastore{
					{Name: "ds-fast", Type: "vmfs", CapacityBytes: 1000, FreeBytes: 80, Accessible: true},
					{Name: "ds-offline", Type: "nfs", CapacityBytes: 500, FreeBytes: 500, Accessible: false},
				},
				VMs: []VMRecord{
					{ID: "vm-1", Name: "web", PowerState: "powered_on", VirtIOReady: boolp(true)},
					{ID: "vm-2", Name: "win-legacy", PowerState: "powered_on", VirtIOReady: boolp(false), Blockers: []string{"missing virtio-win"}},
					{ID: "vm-3", Name: "db-old", PowerState: "powered_off", VirtIOReady: boolp(false)},
				},
				Imports: []ImportJob{
					{ID: "imp-1", Format: "vmdk", State: "active", RemainingBytes: 500 * 1024 * 1024, ThroughputMBps: f64p(20)},
					{ID: "imp-2", Format: "ova", State: "completed", ThroughputMBps: f64p(10)},
					{ID: "imp-3", Format: "v2v", State: "failed", FailureCategory: "virtio"},
					{ID: "imp-4", Format: "v2v", State: "failed", FailureCategory: "driver"},
				},
			}, nil
		},
	})

	snap, err := c.Collect(context.Background(), opsanalytics.CollectRequest{Domain: opsanalytics.DomainVMware})
	if err != nil {
		t.Fatalf("Collect error = %v", err)
	}
	// Inaccessible datastore surfaces warning => degraded availability honestly.
	if snap.Availability != opsanalytics.AvailabilityDegraded {
		t.Fatalf("Availability = %s, want degraded", snap.Availability)
	}
	got := metricMap(snap)
	if math.Abs(got["vmware_datastore_min_free_ratio"]-0.08) > 0.001 {
		t.Fatalf("vmware_datastore_min_free_ratio = %v, want 0.08", got["vmware_datastore_min_free_ratio"])
	}
	if math.Abs(got["vmware_virtio_ready_ratio"]-(1.0/3.0)) > 0.001 {
		t.Fatalf("vmware_virtio_ready_ratio = %v, want 0.333", got["vmware_virtio_ready_ratio"])
	}
	if math.Abs(got["vmware_import_throughput_mbps_avg"]-15.0) > 0.001 {
		t.Fatalf("vmware_import_throughput_mbps_avg = %v, want 15", got["vmware_import_throughput_mbps_avg"])
	}
	tax := snap.Summary["failureTaxonomy"].(map[string]int)
	if tax["virtio_driver"] != 2 {
		t.Fatalf("failureTaxonomy[virtio_driver] = %d, want 2", tax["virtio_driver"])
	}

	rep, err := c.Analyze(snap)
	if err != nil {
		t.Fatalf("Analyze error = %v", err)
	}
	codes := findingCodes(rep)
	for _, want := range []string{
		"VMWARE_HOST_DISCONNECTED",
		"VMWARE_DATASTORE_INACCESSIBLE",
		"VMWARE_DATASTORE_LOW_FREE",
		"VMWARE_VIRTIO_NOT_READY",
		"VMWARE_IMPORT_FAILURE_RATE_HIGH",
		"VMWARE_IMPORT_THROUGHPUT_LOW",
		"VMWARE_IMPORT_FAILURE_TAXONOMY",
		"VMWARE_PARTIAL_TELEMETRY",
	} {
		if !codes[want] {
			t.Errorf("missing expected finding code %s (got %v)", want, codes)
		}
	}
}

func TestCollectCleanAvailableAndHTTPProbe(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("vmware-api-session-id") != "tok-secret-test" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/vcenter/host":
			_, _ = w.Write([]byte(`[{"name":"esxi-1","connection_state":"CONNECTED","power_state":"POWERED_ON"}]`))
		case "/api/vcenter/datastore":
			_, _ = w.Write([]byte(`[{"name":"ds-1","type":"VMFS","capacity":2000,"free_space":1200,"accessible":true}]`))
		case "/api/vcenter/vm":
			_, _ = w.Write([]byte(`[{"vm":"vm-10","name":"app","power_state":"POWERED_ON","cpu_count":4,"memory_size_MiB":8192}]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	// Reject insecure HTTP unless explicitly opted in.
	strictProbe := NewVCenterHTTPProbe(VCenterConfig{
		BaseURL:      srv.URL,
		SessionToken: "tok-secret-test",
	})
	if _, err := strictProbe(context.Background()); err == nil || !strings.Contains(err.Error(), "https") {
		t.Fatalf("expected https enforcement error, got %v", err)
	}

	probe := NewVCenterHTTPProbe(VCenterConfig{
		BaseURL:           srv.URL,
		SessionToken:      "tok-secret-test",
		AllowInsecureHTTP: true,
		HTTPClient:        srv.Client(),
	})
	payload, err := probe(context.Background())
	if err != nil {
		t.Fatalf("HTTP probe error = %v", err)
	}
	if len(payload.Hosts) != 1 || len(payload.Datastores) != 1 || len(payload.VMs) != 1 {
		t.Fatalf("unexpected payload counts: %+v", payload)
	}

	// Bad token fails closed without leaking the secret token string.
	badProbe := NewVCenterHTTPProbe(VCenterConfig{
		BaseURL:           srv.URL,
		SessionToken:      "wrong-token-xyz",
		AllowInsecureHTTP: true,
		HTTPClient:        srv.Client(),
	})
	c := NewCollector(Sources{Probe: badProbe})
	snap, err := c.Collect(context.Background(), opsanalytics.CollectRequest{Domain: opsanalytics.DomainVMware})
	if err != nil {
		t.Fatalf("Collect error = %v", err)
	}
	if snap.Availability != opsanalytics.AvailabilityUnavailable {
		t.Fatalf("Availability = %s, want unavailable", snap.Availability)
	}
	if strings.Contains(snap.Reason, "wrong-token-xyz") {
		t.Fatalf("token leaked in snapshot reason: %s", snap.Reason)
	}

	// Clean fully-inspected payload returns AvailabilityAvailable.
	clean := NewCollector(Sources{
		Probe: func(_ context.Context) (VCenterPayload, error) {
			return VCenterPayload{
				Source:     "govc",
				Hosts:      []HostInfo{{Name: "esxi-1", ConnectionState: "connected"}},
				Datastores: []Datastore{{Name: "ds-1", CapacityBytes: 1000, FreeBytes: 600, Accessible: true}},
				VMs:        []VMRecord{{ID: "vm-1", PowerState: "powered_on", VirtIOReady: boolp(true)}},
				Imports:    []ImportJob{{ID: "imp-1", Format: "vmdk", State: "completed", ThroughputMBps: f64p(120)}},
			}, nil
		},
	})
	cleanSnap, err := clean.Collect(context.Background(), opsanalytics.CollectRequest{Domain: opsanalytics.DomainVMware})
	if err != nil || cleanSnap.Availability != opsanalytics.AvailabilityAvailable {
		t.Fatalf("expected available snapshot, got err=%v avail=%s reason=%s", err, cleanSnap.Availability, cleanSnap.Reason)
	}
}

func TestCollectUnavailableFailClosed(t *testing.T) {
	c := NewCollector(Sources{
		Probe: func(_ context.Context) (VCenterPayload, error) {
			return VCenterPayload{}, errors.New("govc binary not found")
		},
	})
	snap, err := c.Collect(context.Background(), opsanalytics.CollectRequest{Domain: opsanalytics.DomainVMware})
	if err != nil || snap.Availability != opsanalytics.AvailabilityUnavailable || len(snap.Series) != 0 {
		t.Fatalf("expected unavailable empty snapshot, got err=%v avail=%s len=%d", err, snap.Availability, len(snap.Series))
	}
	rep, err := c.Analyze(snap)
	if err != nil || rep.Availability != opsanalytics.AvailabilityUnavailable || len(rep.Findings) != 0 {
		t.Fatalf("expected empty unavailable report, got err=%v avail=%s findings=%d", err, rep.Availability, len(rep.Findings))
	}

	defSnap, err := CollectVMwareTelemetry(context.Background(), opsanalytics.CollectRequest{Domain: opsanalytics.DomainVMware})
	if err != nil || defSnap.Availability != opsanalytics.AvailabilityUnavailable {
		t.Fatalf("default source did not fail closed: err=%v avail=%s", err, defSnap.Availability)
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
