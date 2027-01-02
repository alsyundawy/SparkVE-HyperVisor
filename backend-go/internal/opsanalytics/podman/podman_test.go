package podman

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

func TestCollectAndAnalyzeAvailable(t *testing.T) {
	fixedNow := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	cid1 := "aaaa1111bbbb2222cccc3333"
	cid2 := "dddd4444eeee5555ffff6666"

	c := NewCollector(Sources{
		Now: func() time.Time { return fixedNow },
		Probe: func(_ context.Context, path, _ string) (json.RawMessage, error) {
			switch path {
			case "/info":
				return json.RawMessage(`{
					"ServerVersion": "5.2.0",
					"Containers": 2,
					"ContainersRunning": 1,
					"ContainersStopped": 1,
					"Images": 5,
					"host": {"security": {"rootless": true}}
				}`), nil
			case "/containers/json?all=1":
				return json.RawMessage(`[
					{"Id":"` + cid1 + `","Names":["web"],"State":"running","Status":"Up 1h","Pod":"pod-alpha","Labels":{"PODMAN_SYSTEMD_UNIT":"web.service"}},
					{"Id":"` + cid2 + `","Names":["db"],"State":"exited","Status":"Exited (1) 2m ago","Pod":"pod-alpha","Labels":{"PODMAN_SYSTEMD_UNIT":"db.service"}}
				]`), nil
			case "/containers/" + cid1 + "/json":
				return json.RawMessage(`{"Id":"` + cid1 + `","Name":"web","State":{"Status":"running","Pid":42},"HostConfig":{"UsernsMode":"keep-id","Privileged":false},"Config":{"Labels":{"PODMAN_SYSTEMD_UNIT":"web.service"}}}`), nil
			case "/containers/" + cid2 + "/json":
				return json.RawMessage(`{"Id":"` + cid2 + `","Name":"db","State":{"Status":"exited","Pid":0},"HostConfig":{"UsernsMode":"host","Privileged":true},"Config":{"Labels":{"PODMAN_SYSTEMD_UNIT":"db.service"}}}`), nil
			case "/containers/" + cid1 + "/stats?stream=false":
				return json.RawMessage(`{"pids_stats":{"current":920,"limit":1000},"memory_stats":{"usage":512000000,"limit":1024000000}}`), nil
			case "/system/df":
				return json.RawMessage(`{
					"LayersSize": 8589934592,
					"Images": [{"Containers":0,"Size":6442450944}],
					"Volumes": [{"UsageData":{"RefCount":0,"Size":1073741824}}]
				}`), nil
			default:
				return nil, errors.New("unexpected path: " + path)
			}
		},
	})

	snap, err := c.Collect(context.Background(), opsanalytics.CollectRequest{Domain: opsanalytics.DomainPodman})
	if err != nil {
		t.Fatalf("Collect error = %v", err)
	}
	if snap.Availability != opsanalytics.AvailabilityAvailable {
		t.Fatalf("Availability = %s, want available (reason=%s)", snap.Availability, snap.Reason)
	}
	got := metricMap(snap)
	if got["podman_rootless"] != 1 || got["podman_pods_total"] != 1 {
		t.Fatalf("rootless=%v pods=%v, want 1/1", got["podman_rootless"], got["podman_pods_total"])
	}
	if math.Abs(got["podman_pids_max_pct"]-92.0) > 0.01 {
		t.Fatalf("podman_pids_max_pct = %v, want 92.0", got["podman_pids_max_pct"])
	}
	if got["podman_quadlet_units_unhealthy"] != 1 {
		t.Fatalf("podman_quadlet_units_unhealthy = %v, want 1", got["podman_quadlet_units_unhealthy"])
	}
	if got["podman_userns_drift_containers"] != 1 || got["podman_privileged_containers"] != 1 {
		t.Fatalf("drift=%v priv=%v, want 1/1", got["podman_userns_drift_containers"], got["podman_privileged_containers"])
	}

	rep, err := c.Analyze(snap)
	if err != nil {
		t.Fatalf("Analyze error = %v", err)
	}
	codes := findingCodes(rep)
	for _, want := range []string{
		"PODMAN_PIDS_EXHAUSTION",
		"PODMAN_QUADLET_UNHEALTHY",
		"PODMAN_USERNS_DRIFT",
		"PODMAN_PRIVILEGED_CONTAINER",
		"PODMAN_LAYER_WASTE",
	} {
		if !codes[want] {
			t.Errorf("missing finding code %s (got %v)", want, codes)
		}
	}
}

func TestCollectDegraded(t *testing.T) {
	c := NewCollector(Sources{
		Probe: func(_ context.Context, path, _ string) (json.RawMessage, error) {
			if path == "/info" {
				return json.RawMessage(`{"ServerVersion":"5.2.0","Containers":1,"ContainersRunning":1,"SecurityOptions":["name=rootless"]}`), nil
			}
			return nil, errors.New("endpoint unavailable")
		},
	})
	snap, err := c.Collect(context.Background(), opsanalytics.CollectRequest{Domain: opsanalytics.DomainPodman})
	if err != nil {
		t.Fatalf("Collect error = %v", err)
	}
	if snap.Availability != opsanalytics.AvailabilityDegraded {
		t.Fatalf("Availability = %s, want degraded", snap.Availability)
	}
	if !strings.Contains(snap.Reason, "containers probe failed") {
		t.Fatalf("unexpected reason: %q", snap.Reason)
	}
}

func TestCollectUnavailableFailClosed(t *testing.T) {
	c := NewCollector(Sources{
		Probe: func(_ context.Context, _, _ string) (json.RawMessage, error) {
			return nil, errors.New("socket missing")
		},
	})
	snap, err := c.Collect(context.Background(), opsanalytics.CollectRequest{Domain: opsanalytics.DomainPodman})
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
