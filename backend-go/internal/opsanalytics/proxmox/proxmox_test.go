package proxmox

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
func u64p(v uint64) *uint64   { return &v }

func TestCollectAndAnalyzeAvailable(t *testing.T) {
	fixedNow := time.Date(2026, 11, 15, 12, 0, 0, 0, time.UTC)
	const gib = 1024 * 1024 * 1024
	c := NewCollector(Sources{
		Now: func() time.Time { return fixedNow },
		Probe: func(_ context.Context) (PVEPayload, error) {
			return PVEPayload{
				Cluster: &ClusterHealth{
					Name:    "pve-src",
					Quorate: boolp(false),
					Nodes: []ClusterNode{
						{Name: "pve1", Online: true},
						{Name: "pve2", Online: false},
					},
				},
				Artifacts: []ImportArtifact{
					{
						ID:             "art-1",
						Name:           "vzdump-qemu-100.vma.zst",
						Format:         "vma",
						State:          "active",
						RawBytes:       100 * gib,
						RemainingBytes: 50 * gib,
						ThroughputMBps: f64p(20),
						CRCVerified:    boolp(true),
					},
					{
						ID:       "art-2",
						Name:     "vzdump-lxc-200.tar.zst",
						Format:   "vzdump-lxc",
						State:    "failed",
						RawBytes: 20 * gib,
						CRCError: true,
					},
					{
						ID:             "art-3",
						Name:           "vzdump-lxc-201.tar.zst",
						Format:         "vzdump-lxc",
						State:          "completed",
						ThroughputMBps: f64p(80),
						CRCVerified:    boolp(true),
					},
				},
				UIDMaps: []UIDMapStatus{
					{CTID: "200", Unprivileged: true, SubUIDConfigured: true, SubGIDConfigured: true},
					{CTID: "201", Unprivileged: true, SubUIDConfigured: false, SubGIDConfigured: true, Conflict: true},
				},
				TargetPoolName:      "sparkve-zfs",
				TargetPoolFreeBytes: u64p(100 * gib), // recommended = ceil(100 GiB * 1.25) = 125 GiB => shortfall 25 GiB
			}, nil
		},
	})

	snap, err := c.Collect(context.Background(), opsanalytics.CollectRequest{Domain: opsanalytics.DomainProxmox})
	if err != nil {
		t.Fatalf("Collect error = %v", err)
	}
	if snap.Availability != opsanalytics.AvailabilityAvailable {
		t.Fatalf("Availability = %s, want available (reason=%s)", snap.Availability, snap.Reason)
	}
	got := metricMap(snap)
	if math.Abs(got["proxmox_target_storage_recommended_bytes"]-float64(125*gib)) > 1 {
		t.Fatalf("recommended = %v, want %v", got["proxmox_target_storage_recommended_bytes"], 125*gib)
	}
	if math.Abs(got["proxmox_target_storage_shortfall_bytes"]-float64(25*gib)) > 1 {
		t.Fatalf("shortfall = %v, want %v", got["proxmox_target_storage_shortfall_bytes"], 25*gib)
	}
	if math.Abs(got["proxmox_unprivileged_uidmap_ready_ratio"]-0.5) > 0.001 {
		t.Fatalf("uidmap ready ratio = %v, want 0.5", got["proxmox_unprivileged_uidmap_ready_ratio"])
	}

	rep, err := c.Analyze(snap)
	if err != nil {
		t.Fatalf("Analyze error = %v", err)
	}
	codes := findingCodes(rep)
	for _, want := range []string{
		"PROXMOX_CLUSTER_QUORUM_LOST",
		"PROXMOX_CLUSTER_NODE_OFFLINE",
		"PROXMOX_CRC_CHECK_FAILED",
		"PROXMOX_IMPORT_ERROR_RATE_HIGH",
		"PROXMOX_UIDMAP_CONFLICT",
		"PROXMOX_UIDMAP_NOT_READY",
		"PROXMOX_TARGET_STORAGE_INSUFFICIENT",
		"PROXMOX_IMPORT_THROUGHPUT_LOW",
	} {
		if !codes[want] {
			t.Errorf("missing expected finding code %s (got %v)", want, codes)
		}
	}
}

func TestCollectDegradedAndPVEHTTPProbe(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "PVEAPIToken=auditor@pve!ro=supersecret" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"type":"cluster","name":"prod-pve","quorate":1,"version":5},{"type":"node","name":"pve1","online":1,"local":1}]}`))
	}))
	defer srv.Close()

	// Reject plain HTTP unless explicitly allowed.
	strict := NewPVEHTTPProbe(PVEHTTPConfig{BaseURL: srv.URL, APIToken: "auditor@pve!ro=supersecret"})
	if _, err := strict(context.Background()); err == nil || !strings.Contains(err.Error(), "https") {
		t.Fatalf("expected https enforcement error, got %v", err)
	}

	probe := NewPVEHTTPProbe(PVEHTTPConfig{
		BaseURL:           srv.URL,
		APIToken:          "auditor@pve!ro=supersecret",
		AllowInsecureHTTP: true,
		HTTPClient:        srv.Client(),
	})
	payload, err := probe(context.Background())
	if err != nil {
		t.Fatalf("PVE probe error = %v", err)
	}
	if payload.Cluster == nil || payload.Cluster.Quorate == nil || !*payload.Cluster.Quorate || len(payload.Cluster.Nodes) != 1 {
		t.Fatalf("unexpected PVE cluster payload: %+v", payload.Cluster)
	}

	// Token must never leak in error reason.
	badProbe := NewPVEHTTPProbe(PVEHTTPConfig{
		BaseURL:           srv.URL,
		APIToken:          "auditor@pve!ro=badtokensecret",
		AllowInsecureHTTP: true,
		HTTPClient:        srv.Client(),
	})
	badCol := NewCollector(Sources{Probe: badProbe})
	badSnap, err := badCol.Collect(context.Background(), opsanalytics.CollectRequest{Domain: opsanalytics.DomainProxmox})
	if err != nil || badSnap.Availability != opsanalytics.AvailabilityUnavailable {
		t.Fatalf("expected unavailable on 401, got err=%v avail=%s", err, badSnap.Availability)
	}
	if strings.Contains(badSnap.Reason, "badtokensecret") {
		t.Fatalf("API token leaked in snapshot reason: %s", badSnap.Reason)
	}

	// Degraded snapshot when completed artifact lacks CRC status.
	deg := NewCollector(Sources{
		Probe: func(_ context.Context) (PVEPayload, error) {
			return PVEPayload{
				Artifacts: []ImportArtifact{
					{ID: "a1", Name: "dump.vma", Format: "vma", State: "completed"},
				},
			}, nil
		},
	})
	degSnap, err := deg.Collect(context.Background(), opsanalytics.CollectRequest{Domain: opsanalytics.DomainProxmox})
	if err != nil || degSnap.Availability != opsanalytics.AvailabilityDegraded {
		t.Fatalf("expected degraded snapshot, got err=%v avail=%s", err, degSnap.Availability)
	}
	rep, err := deg.Analyze(degSnap)
	if err != nil || !findingCodes(rep)["PROXMOX_PARTIAL_TELEMETRY"] {
		t.Fatalf("expected PROXMOX_PARTIAL_TELEMETRY finding, got %+v", rep.Findings)
	}
}

func TestCollectUnavailableFailClosed(t *testing.T) {
	c := NewCollector(Sources{
		Probe: func(_ context.Context) (PVEPayload, error) {
			return PVEPayload{}, errors.New("pve endpoint unreachable")
		},
	})
	snap, err := c.Collect(context.Background(), opsanalytics.CollectRequest{Domain: opsanalytics.DomainProxmox})
	if err != nil || snap.Availability != opsanalytics.AvailabilityUnavailable || len(snap.Series) != 0 {
		t.Fatalf("expected unavailable empty snapshot, got err=%v avail=%s len=%d", err, snap.Availability, len(snap.Series))
	}
	rep, err := c.Analyze(snap)
	if err != nil || rep.Availability != opsanalytics.AvailabilityUnavailable || len(rep.Findings) != 0 {
		t.Fatalf("expected empty unavailable report, got err=%v avail=%s findings=%d", err, rep.Availability, len(rep.Findings))
	}

	defSnap, err := CollectProxmoxTelemetry(context.Background(), opsanalytics.CollectRequest{Domain: opsanalytics.DomainProxmox})
	if err != nil || defSnap.Availability != opsanalytics.AvailabilityUnavailable {
		t.Fatalf("default collector did not fail closed: err=%v avail=%s", err, defSnap.Availability)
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
