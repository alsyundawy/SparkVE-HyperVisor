package docker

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
	cidRun := "abcdef0123456789abcdef01"
	cidLoop := "111111222222333333444444"

	c := NewCollector(Sources{
		Now: func() time.Time { return fixedNow },
		Probe: func(_ context.Context, path, _ string) (json.RawMessage, error) {
			switch path {
			case "/info":
				return json.RawMessage(`{
					"ServerVersion": "27.3.1",
					"Containers": 2,
					"ContainersRunning": 1,
					"ContainersPaused": 0,
					"ContainersStopped": 0,
					"Images": 4,
					"NCPU": 8,
					"MemTotal": 17179869184,
					"Swarm": {
						"LocalNodeState": "active",
						"ControlAvailable": true,
						"Managers": 2,
						"Nodes": 3
					}
				}`), nil
			case "/containers/json?all=1":
				return json.RawMessage(`[
					{"Id":"` + cidRun + `","Names":["/api"],"State":"running","Status":"Up 2 hours (unhealthy)"},
					{"Id":"` + cidLoop + `","Names":["/worker"],"State":"restarting","Status":"Restarting (1) 5 seconds ago"}
				]`), nil
			case "/containers/" + cidRun + "/json":
				return json.RawMessage(`{"Id":"` + cidRun + `","Name":"/api","RestartCount":0,"State":{"Status":"running","Running":true,"Restarting":false,"Health":{"Status":"unhealthy"}}}`), nil
			case "/containers/" + cidLoop + "/json":
				return json.RawMessage(`{"Id":"` + cidLoop + `","Name":"/worker","RestartCount":9,"State":{"Status":"restarting","Running":false,"Restarting":true}}`), nil
			case "/containers/" + cidRun + "/stats?stream=false":
				return json.RawMessage(`{
					"cpu_stats": {"cpu_usage":{"total_usage":5000000000},"system_cpu_usage":10000000000,"online_cpus":2},
					"precpu_stats": {"cpu_usage":{"total_usage":4000000000},"system_cpu_usage":8000000000},
					"memory_stats": {"usage":950000000,"limit":1000000000,"stats":{"inactive_file":10000000}},
					"blkio_stats": {"io_service_bytes_recursive":[{"op":"Read","value":4096},{"op":"Write","value":8192}]},
					"networks": {"eth0":{"rx_bytes":1000,"tx_bytes":2000}}
				}`), nil
			case "/nodes":
				return json.RawMessage(`[
					{"Spec":{"Role":"manager"},"Status":{"State":"ready"}},
					{"Spec":{"Role":"manager"},"Status":{"State":"ready"}},
					{"Spec":{"Role":"worker"},"Status":{"State":"down"}}
				]`), nil
			case "/system/df":
				return json.RawMessage(`{
					"Images": [{"Containers":0,"Size":4294967296},{"Containers":1,"Size":1073741824}],
					"Volumes": [{"UsageData":{"RefCount":0,"Size":2147483648}}]
				}`), nil
			default:
				return nil, errors.New("unexpected path: " + path)
			}
		},
	})

	snap, err := c.Collect(context.Background(), opsanalytics.CollectRequest{
		Domain: opsanalytics.DomainDocker,
		NodeID: "node-1",
		Window: "1h",
	})
	if err != nil {
		t.Fatalf("Collect error = %v", err)
	}
	if snap.Availability != opsanalytics.AvailabilityAvailable {
		t.Fatalf("Availability = %s, want available (reason=%s)", snap.Availability, snap.Reason)
	}

	got := metricMap(snap)
	if math.Abs(got["docker_cpu_max_pct"]-100.0) > 0.01 {
		t.Fatalf("docker_cpu_max_pct = %v, want 100.0", got["docker_cpu_max_pct"])
	}
	if math.Abs(got["docker_memory_max_pct"]-94.0) > 0.01 {
		t.Fatalf("docker_memory_max_pct = %v, want 94.0", got["docker_memory_max_pct"])
	}
	if got["docker_blkio_read_bytes"] != 4096 || got["docker_blkio_write_bytes"] != 8192 {
		t.Fatalf("blkio = read:%v write:%v, want 4096/8192", got["docker_blkio_read_bytes"], got["docker_blkio_write_bytes"])
	}
	if got["docker_net_rx_bytes"] != 1000 || got["docker_net_tx_bytes"] != 2000 {
		t.Fatalf("net = rx:%v tx:%v, want 1000/2000", got["docker_net_rx_bytes"], got["docker_net_tx_bytes"])
	}
	if got["docker_restart_loop_containers"] != 1 {
		t.Fatalf("docker_restart_loop_containers = %v, want 1", got["docker_restart_loop_containers"])
	}
	if got["docker_dangling_images"] != 1 || got["docker_dangling_volumes"] != 1 {
		t.Fatalf("dangling = imgs:%v vols:%v, want 1/1", got["docker_dangling_images"], got["docker_dangling_volumes"])
	}

	rep, err := c.Analyze(snap)
	if err != nil {
		t.Fatalf("Analyze error = %v", err)
	}
	codes := findingCodes(rep)
	for _, want := range []string{
		"DOCKER_RESTART_LOOP",
		"DOCKER_CONTAINER_UNHEALTHY",
		"DOCKER_CPU_CRITICAL",
		"DOCKER_MEMORY_CRITICAL",
		"DOCKER_SWARM_NODE_DOWN",
		"DOCKER_SWARM_QUORUM_RISK",
		"DOCKER_DANGLING_WASTE",
	} {
		if !codes[want] {
			t.Errorf("missing expected finding code %s (got %v)", want, codes)
		}
	}
}

func TestCollectDegradedOnPartialProbeFailure(t *testing.T) {
	c := NewCollector(Sources{
		Probe: func(_ context.Context, path, _ string) (json.RawMessage, error) {
			switch path {
			case "/info":
				return json.RawMessage(`{"ServerVersion":"27.3.1","Containers":1,"ContainersRunning":1,"Swarm":{"LocalNodeState":"inactive"}}`), nil
			case "/containers/json?all=1":
				return nil, errors.New("permission denied")
			case "/system/df":
				return nil, errors.New("timeout")
			case "/images/json":
				return nil, errors.New("timeout")
			default:
				return nil, errors.New("unexpected path")
			}
		},
	})

	snap, err := c.Collect(context.Background(), opsanalytics.CollectRequest{Domain: opsanalytics.DomainDocker})
	if err != nil {
		t.Fatalf("Collect error = %v", err)
	}
	if snap.Availability != opsanalytics.AvailabilityDegraded {
		t.Fatalf("Availability = %s, want degraded", snap.Availability)
	}
	if !strings.Contains(snap.Reason, "containers probe failed") {
		t.Fatalf("Reason = %q, expected containers probe warning", snap.Reason)
	}
	rep, err := c.Analyze(snap)
	if err != nil {
		t.Fatalf("Analyze error = %v", err)
	}
	if !findingCodes(rep)["DOCKER_PARTIAL_TELEMETRY"] {
		t.Fatalf("expected DOCKER_PARTIAL_TELEMETRY finding")
	}
}

func TestCollectUnavailableFailClosed(t *testing.T) {
	c := NewCollector(Sources{
		Probe: func(_ context.Context, _, _ string) (json.RawMessage, error) {
			return nil, errors.New("helper socket unavailable")
		},
	})

	snap, err := c.Collect(context.Background(), opsanalytics.CollectRequest{Domain: opsanalytics.DomainDocker})
	if err != nil {
		t.Fatalf("Collect error = %v", err)
	}
	if snap.Availability != opsanalytics.AvailabilityUnavailable {
		t.Fatalf("Availability = %s, want unavailable", snap.Availability)
	}
	if len(snap.Series) != 0 {
		t.Fatalf("expected zero series on unavailable snapshot, got %d", len(snap.Series))
	}
	rep, err := c.Analyze(snap)
	if err != nil {
		t.Fatalf("Analyze error = %v", err)
	}
	if rep.Availability != opsanalytics.AvailabilityUnavailable || len(rep.Findings) != 0 {
		t.Fatalf("expected unavailable empty report, got availability=%s findings=%d", rep.Availability, len(rep.Findings))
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
