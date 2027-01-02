package observability

import (
	"math"
	"testing"
	"time"
)

func TestDeepProcParsers(t *testing.T) {
	statRaw := `cpu  1000 100 500 8000 200 50 50 100 0 0
cpu0 600 50 300 3900 100 25 25 0 0 0
cpu1 400 50 200 4100 100 25 25 100 0 0
ctxt 987654
processes 4321
`
	cores := ParseProcStatCores(statRaw)
	if len(cores) != 2 {
		t.Fatalf("expected 2 cores, got %d", len(cores))
	}
	if cores[0].Name != "cpu0" || cores[0].Total != 5000 || cores[0].Busy != 1000 || cores[0].BusyPct != 20.0 {
		t.Fatalf("unexpected cpu0 stats: %+v", cores[0])
	}
	if cores[1].Steal != 100 || cores[1].Busy != 800 {
		t.Fatalf("unexpected cpu1 stats: %+v", cores[1])
	}

	memRaw := `MemTotal:       16384000 kB
MemFree:         2048000 kB
MemAvailable:   10240000 kB
Buffers:          512000 kB
Cached:          4096000 kB
Slab:             655360 kB
SReclaimable:     524288 kB
Dirty:              4096 kB
PageTables:        65536 kB
Shmem:            131072 kB
KernelStack:       16384 kB
SwapTotal:       2097152 kB
SwapFree:        2000000 kB
`
	mem := ParseMeminfoExtended(memRaw)
	if mem.SlabKiB != 655360 || mem.SReclaimableKiB != 524288 || mem.DirtyKiB != 4096 ||
		mem.PageTablesKiB != 65536 || mem.ShmemKiB != 131072 || mem.KernelStackKiB != 16384 {
		t.Fatalf("unexpected meminfo: %+v", mem)
	}

	vmRaw := `pgpgin 1200
pgpgout 2400
pgfault 55555
pgmajfault 77
oom_kill 1
`
	vm := ParseVMStat(statRaw + vmRaw)
	if vm.Ctxt != 987654 || vm.Processes != 4321 || vm.PgFault != 55555 || vm.PgMajFault != 77 || vm.OOMKill != 1 {
		t.Fatalf("unexpected vmstat: %+v", vm)
	}

	psi := ParsePSI(
		"some avg10=1.25 avg60=0.80 avg300=0.45 total=123456\n",
		"some avg10=0.10 avg60=0.05 avg300=0.01 total=100\nfull avg10=0.02 avg60=0.01 avg300=0.00 total=20\n",
		"some avg10=2.50 avg60=1.50 avg300=1.00 total=9000\nfull avg10=0.50 avg60=0.25 avg300=0.10 total=3000\n",
	)
	if !psi.Available || psi.CPU == nil || psi.CPU.Some.Avg10 != 1.25 || psi.Memory == nil || psi.Memory.Full == nil || psi.IO == nil || psi.IO.Full.Total != 3000 {
		t.Fatalf("unexpected psi metrics: %+v", psi)
	}
	if empty := ParsePSI("", "", ""); empty.Available {
		t.Fatal("expected empty PSI to report Available=false")
	}
}

func TestParseProcStatCoresDelta(t *testing.T) {
	raw1 := `cpu  1000 100 500 8000 200 50 50 100 0 0
cpu0 600 50 300 3900 100 25 25 0 0 0
cpu1 400 50 200 4100 100 25 25 100 0 0
`
	first, snap1 := ParseProcStatCoresDelta(raw1, nil)
	if len(first) != 2 {
		t.Fatalf("expected 2 cores on initial sample, got %d", len(first))
	}
	if first[0].Total != 0 || first[0].BusyPct != 0 || first[1].Total != 0 || first[1].BusyPct != 0 {
		t.Fatalf("expected zeroed deltas on initial sample, got %+v", first)
	}

	raw2 := `cpu  1050 100 520 8100 210 55 55 110 5 0
cpu0 650 50 320 4000 110 30 30 10 5 0
cpu1 300 50 200 4100 100 25 25 100 0 0
cpu2 10 0 5 100 0 0 0 0 0 0
`
	second, snap2 := ParseProcStatCoresDelta(raw2, snap1)
	if len(second) != 3 {
		t.Fatalf("expected 3 cores on second sample, got %d", len(second))
	}
	c0 := second[0]
	if c0.Total != 200 || c0.Busy != 90 || c0.BusyPct != 45.0 {
		t.Fatalf("unexpected cpu0 delta totals: %+v", c0)
	}
	if c0.UserPct != 25.0 || c0.SystemPct != 10.0 || c0.IOwaitPct != 5.0 ||
		c0.IRQPct != 2.5 || c0.SoftIRQPct != 2.5 || c0.StealPct != 5.0 || c0.GuestPct != 2.5 {
		t.Fatalf("unexpected cpu0 delta breakdown: %+v", c0)
	}
	// Regressed counter (cpu1) and hotplugged core (cpu2) must return zeroed deltas.
	if second[1].Total != 0 || second[1].BusyPct != 0 {
		t.Fatalf("expected regressed cpu1 delta to reset to zero, got %+v", second[1])
	}
	if second[2].Total != 0 || second[2].BusyPct != 0 || snap2["cpu2"].Idle != 100 {
		t.Fatalf("expected hotplugged cpu2 to seed snapshot with zero delta, got %+v", second[2])
	}
}

func TestComputeSLASummary(t *testing.T) {
	base := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	ack1 := base.Add(4 * time.Minute)
	res1 := base.Add(20 * time.Minute)
	ack2 := base.Add(2 * time.Minute)
	res2 := base.Add(10 * time.Minute)

	res, err := ComputeSLASummary(SLARequest{
		TargetSLOPct:        99.9,
		ProbeDowntimeMin:    10.8,
		IncidentDowntimeMin: 6.0,
		ErrorRate1hPct:      1.5, // burn = 15.0x -> critical
		ErrorRate6hPct:      0.4,
		Incidents: []IncidentWindow{
			{DetectedAt: base, AcknowledgedAt: &ack1, ResolvedAt: &res1},
			{DetectedAt: base, AcknowledgedAt: &ack2, ResolvedAt: &res2},
		},
		LatencySamplesMs: []float64{5, 10, 15, 20, 25, 30, 35, 40, 45, 100},
		HeatmapCounts:    []int{0, 1, 50, 1000},
	})
	if err != nil {
		t.Fatalf("ComputeSLASummary failed: %v", err)
	}
	if res.ErrorBudgetMin != 43.2 || res.ConsumedMin != 10.8 || res.RemainingPct != 75.0 {
		t.Fatalf("unexpected error budget: %+v", res)
	}
	if res.BurnRate1h != 15.0 || res.AlertSeverity != "critical" || res.SuppressedMaintenance {
		t.Fatalf("unexpected burn rate: %+v", res)
	}
	if res.MTTDMin == nil || *res.MTTDMin != 3.0 || res.MTTRMin == nil || *res.MTTRMin != 15.0 {
		t.Fatalf("unexpected MTTD/MTTR: mttd=%v mttr=%v", res.MTTDMin, res.MTTRMin)
	}
	if res.P50Ms != 25 || res.P95Ms != 100 || res.P99Ms != 100 {
		t.Fatalf("unexpected percentiles: p50=%v p95=%v p99=%v", res.P50Ms, res.P95Ms, res.P99Ms)
	}
	if len(res.HeatmapScale) != 4 || res.HeatmapScale[0] != 0 || res.HeatmapScale[1] < 0.06 || res.HeatmapScale[3] != 1.0 {
		t.Fatalf("unexpected heatmap scale: %v", res.HeatmapScale)
	}

	// Warning suppressed during maintenance window.
	warnRes, err := ComputeSLASummary(SLARequest{
		TargetSLOPct:      99.9,
		ErrorRate1hPct:    0.2,
		ErrorRate6hPct:    0.65, // 6.5x warning
		MaintenanceActive: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if warnRes.AlertSeverity != "ok" || !warnRes.SuppressedMaintenance {
		t.Fatalf("expected maintenance suppression, got %+v", warnRes)
	}

	if _, err := ComputeSLASummary(SLARequest{TargetSLOPct: 100}); err == nil {
		t.Fatal("expected targetSloPct=100 to fail")
	}
	if _, err := ComputeSLASummary(SLARequest{TargetSLOPct: 99.9, ErrorRate1hPct: math.NaN()}); err == nil {
		t.Fatal("expected NaN error rate to fail")
	}
}
