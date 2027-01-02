package migration

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/sparkve/sparkved/internal/opsanalytics"
)

func f64p(v float64) *float64 { return &v }
func intp(v int) *int         { return &v }

func TestCollectAndAnalyzeAvailable(t *testing.T) {
	fixedNow := time.Date(2026, 11, 15, 10, 0, 0, 0, time.UTC)
	c := NewCollector(Sources{
		Now: func() time.Time { return fixedNow },
		Probe: func(_ context.Context) (Payload, error) {
			return Payload{
				LinkCapacityMBps:    f64p(1000),
				StorageCapacityMBps: f64p(800),
				Jobs: []Job{
					{
						ID:                   "mig-active-1",
						VMID:                 "101",
						Mode:                 "live",
						State:                "active",
						TotalBytes:           10 * 1024 * 1024 * 1024,
						TransferredBytes:     4 * 1024 * 1024 * 1024,
						RemainingBytes:       6 * 1024 * 1024 * 1024,
						ThroughputMBps:       f64p(500),
						DirtyRateMBps:        f64p(420), // 84% of throughput => dirty_rate bottleneck
						PreCopyIterations:    intp(12),
						SwitchoverDowntimeMs: f64p(2300),
						StartedAt:            fixedNow.Add(-2 * time.Minute),
					},
					{
						ID:                   "mig-done-1",
						VMID:                 "102",
						Mode:                 "live",
						State:                "completed",
						ThroughputMBps:       f64p(600),
						DirtyRateMBps:        f64p(50),
						PreCopyIterations:    intp(3),
						SwitchoverDowntimeMs: f64p(120),
						DurationSeconds:      f64p(45),
						StartedAt:            fixedNow.Add(-30 * time.Minute),
					},
					{
						ID:            "mig-abort-1",
						VMID:          "103",
						Mode:          "live",
						State:         "aborted",
						FailureReason: "exceeded max downtime",
						StartedAt:     fixedNow.Add(-60 * time.Minute),
					},
				},
			}, nil
		},
	})

	snap, err := c.Collect(context.Background(), opsanalytics.CollectRequest{Domain: opsanalytics.DomainMigration})
	if err != nil {
		t.Fatalf("Collect error = %v", err)
	}
	if snap.Availability != opsanalytics.AvailabilityAvailable {
		t.Fatalf("Availability = %s, want available (reason=%s)", snap.Availability, snap.Reason)
	}

	got := metricMap(snap)
	// ETA = 6144 MiB / (500 - 420) MiB/s = 76.8s
	if math.Abs(got["migration_eta_seconds_max"]-76.8) > 0.1 {
		t.Fatalf("migration_eta_seconds_max = %v, want 76.8", got["migration_eta_seconds_max"])
	}
	if math.Abs(got["migration_abort_ratio"]-0.5) > 0.001 {
		t.Fatalf("migration_abort_ratio = %v, want 0.5", got["migration_abort_ratio"])
	}
	if snap.Summary["bottleneckHint"] != "dirty_rate" {
		t.Fatalf("bottleneckHint = %v, want dirty_rate", snap.Summary["bottleneckHint"])
	}

	rep, err := c.Analyze(snap)
	if err != nil {
		t.Fatalf("Analyze error = %v", err)
	}
	codes := findingCodes(rep)
	for _, want := range []string{
		"MIGRATION_DOWNTIME_CRITICAL",
		"MIGRATION_PRECOPY_EXCESSIVE",
		"MIGRATION_ABORT_RATIO_HIGH",
		"MIGRATION_BOTTLENECK_DIRTY_RATE",
	} {
		if !codes[want] {
			t.Errorf("missing expected finding code %s (got %v)", want, codes)
		}
	}
}

func TestCollectNonConvergingOmitsETA(t *testing.T) {
	c := NewCollector(Sources{
		Probe: func(_ context.Context) (Payload, error) {
			return Payload{
				Jobs: []Job{
					{
						ID:             "mig-diverge",
						VMID:           "201",
						Mode:           "live",
						State:          "active",
						RemainingBytes: 2 * 1024 * 1024 * 1024,
						ThroughputMBps: f64p(300),
						DirtyRateMBps:  f64p(350),
					},
				},
			}, nil
		},
	})
	snap, err := c.Collect(context.Background(), opsanalytics.CollectRequest{Domain: opsanalytics.DomainMigration})
	if err != nil {
		t.Fatalf("Collect error = %v", err)
	}
	got := metricMap(snap)
	if _, exists := got["migration_eta_seconds_max"]; exists {
		t.Fatalf("expected ETA to be omitted for non-converging migration, got %v", got["migration_eta_seconds_max"])
	}
	if got["migration_non_converging_active"] != 1 {
		t.Fatalf("migration_non_converging_active = %v, want 1", got["migration_non_converging_active"])
	}
	rep, err := c.Analyze(snap)
	if err != nil {
		t.Fatalf("Analyze error = %v", err)
	}
	if !findingCodes(rep)["MIGRATION_NON_CONVERGING"] {
		t.Fatalf("expected MIGRATION_NON_CONVERGING finding")
	}
}

func TestCollectDegradedPartialAndBottlenecks(t *testing.T) {
	c := NewCollector(Sources{
		Probe: func(_ context.Context) (Payload, error) {
			return Payload{
				Partial:             true,
				LinkCapacityMBps:    f64p(500),
				StorageCapacityMBps: f64p(1000),
				Warnings:            []string{"peer node2 job history unreachable"},
				Jobs: []Job{
					{
						ID:             "mig-net",
						VMID:           "301",
						Mode:           "storage",
						State:          "active",
						RemainingBytes: 1024 * 1024 * 1024,
						ThroughputMBps: f64p(460), // 92% of link cap => network bottleneck
					},
					{
						ID:    "mig-nodata",
						VMID:  "302",
						Mode:  "live",
						State: "active",
					},
				},
			}, nil
		},
	})
	snap, err := c.Collect(context.Background(), opsanalytics.CollectRequest{Domain: opsanalytics.DomainMigration})
	if err != nil {
		t.Fatalf("Collect error = %v", err)
	}
	if snap.Availability != opsanalytics.AvailabilityDegraded {
		t.Fatalf("Availability = %s, want degraded", snap.Availability)
	}
	if snap.Summary["bottleneckHint"] != "network" {
		t.Fatalf("bottleneckHint = %v, want network", snap.Summary["bottleneckHint"])
	}
	rep, err := c.Analyze(snap)
	if err != nil {
		t.Fatalf("Analyze error = %v", err)
	}
	codes := findingCodes(rep)
	if !codes["MIGRATION_PARTIAL_TELEMETRY"] || !codes["MIGRATION_BOTTLENECK_NETWORK"] {
		t.Fatalf("unexpected findings: %v", codes)
	}

	diskBN := classifyJobBottleneck(Job{
		ThroughputMBps: f64p(480),
		DiskWriteMBps:  f64p(500),
	}, nil, nil)
	if diskBN != "disk" {
		t.Fatalf("classifyJobBottleneck disk = %q, want disk", diskBN)
	}
}

func TestCollectUnavailableFailClosed(t *testing.T) {
	c := NewCollector(Sources{
		Probe: func(_ context.Context) (Payload, error) {
			return Payload{}, errors.New("libvirt socket unavailable")
		},
	})
	snap, err := c.Collect(context.Background(), opsanalytics.CollectRequest{Domain: opsanalytics.DomainMigration})
	if err != nil {
		t.Fatalf("Collect error = %v", err)
	}
	if snap.Availability != opsanalytics.AvailabilityUnavailable || len(snap.Series) != 0 {
		t.Fatalf("want empty unavailable snapshot, got %s len=%d", snap.Availability, len(snap.Series))
	}
	rep, err := c.Analyze(snap)
	if err != nil {
		t.Fatalf("Analyze error = %v", err)
	}
	if rep.Availability != opsanalytics.AvailabilityUnavailable || len(rep.Findings) != 0 {
		t.Fatalf("want empty unavailable report, got %s findings=%d", rep.Availability, len(rep.Findings))
	}

	// Default unconfigured source and nil Jobs payload must both fail closed.
	defSnap, err := CollectMigrationTelemetry(context.Background(), opsanalytics.CollectRequest{Domain: opsanalytics.DomainMigration})
	if err != nil || defSnap.Availability != opsanalytics.AvailabilityUnavailable || len(defSnap.Series) != 0 {
		t.Fatalf("default collector did not fail closed: err=%v avail=%s len=%d", err, defSnap.Availability, len(defSnap.Series))
	}

	nilJobs := NewCollector(Sources{
		Probe: func(_ context.Context) (Payload, error) { return Payload{}, nil },
	})
	nilSnap, err := nilJobs.Collect(context.Background(), opsanalytics.CollectRequest{Domain: opsanalytics.DomainMigration})
	if err != nil || nilSnap.Availability != opsanalytics.AvailabilityUnavailable {
		t.Fatalf("nil Jobs payload did not fail closed: err=%v avail=%s", err, nilSnap.Availability)
	}
}

func TestCollectDropsNaNValues(t *testing.T) {
	c := NewCollector(Sources{
		Probe: func(_ context.Context) (Payload, error) {
			return Payload{
				Jobs: []Job{
					{
						ID:             "mig-nan",
						VMID:           "401",
						Mode:           "live",
						State:          "completed",
						ThroughputMBps: f64p(math.NaN()),
						DirtyRateMBps:  f64p(math.Inf(1)),
					},
				},
			}, nil
		},
	})
	snap, err := c.Collect(context.Background(), opsanalytics.CollectRequest{Domain: opsanalytics.DomainMigration})
	if err != nil {
		t.Fatalf("Collect error = %v", err)
	}
	got := metricMap(snap)
	if _, ok := got["migration_throughput_mbps_avg"]; ok {
		t.Fatalf("NaN throughput should have been omitted")
	}
	if _, ok := got["migration_dirty_rate_mbps_avg"]; ok {
		t.Fatalf("Inf dirty rate should have been omitted")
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
