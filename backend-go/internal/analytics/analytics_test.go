package analytics

import (
	"math"
	"testing"
	"time"
)

func almostEqual(a, b, tol float64) bool {
	return math.Abs(a-b) <= tol
}

func makeLinearSamples(start time.Time, count int, step time.Duration, intercept, slopePerDay float64) []SamplePoint {
	out := make([]SamplePoint, count)
	for i := range count {
		ts := start.Add(time.Duration(i) * step)
		days := ts.Sub(start).Hours() / 24.0
		out[i] = SamplePoint{
			Timestamp: ts,
			Value:     intercept + slopePerDay*days,
		}
	}
	return out
}

func TestEstimateCapacityRunwayInsufficientAndInvalid(t *testing.T) {
	base := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)

	res := EstimateCapacityRunway(ForecastRequest{
		Metric:  "zfs_pool_used_pct",
		Samples: makeLinearSamples(base, 23, time.Hour, 40, 2.0),
	})
	if res.Status != StatusInsufficientData || res.DaysToSaturation != nil || res.ProjectedAt != nil {
		t.Fatalf("expected insufficient_data for 23 samples, got %+v", res)
	}

	// 25 inputs, 2 invalid -> 23 valid -> still insufficient_data.
	samples := makeLinearSamples(base, 25, time.Hour, 40, 2.0)
	samples[3].Value = math.NaN()
	samples[8].Value = math.Inf(1)
	res = EstimateCapacityRunway(ForecastRequest{Metric: "disk", Samples: samples})
	if res.Status != StatusInsufficientData || res.FilteredInvalid != 2 || res.SampleCount != 23 {
		t.Fatalf("expected filtered insufficient_data, got %+v", res)
	}

	// Degenerate identical timestamps.
	sameTS := make([]SamplePoint, 24)
	for i := range sameTS {
		sameTS[i] = SamplePoint{Timestamp: base, Value: float64(40 + i)}
	}
	res = EstimateCapacityRunway(ForecastRequest{Metric: "flat_ts", Samples: sameTS})
	if res.Status != StatusInsufficientData || res.Reason != "degenerate_time_span" {
		t.Fatalf("expected degenerate_time_span, got %+v", res)
	}

	// Invalid config bounds.
	if r := EstimateCapacityRunway(ForecastRequest{SaturationThreshold: 120}); r.Reason != "invalid_saturation_threshold" {
		t.Fatalf("expected invalid_saturation_threshold, got %+v", r)
	}
	if r := EstimateCapacityRunway(ForecastRequest{EWMAAlpha: -0.1}); r.Reason != "invalid_ewma_alpha" {
		t.Fatalf("expected invalid_ewma_alpha, got %+v", r)
	}
	if r := EstimateCapacityRunway(ForecastRequest{CapacityTotal: -10}); r.Reason != "invalid_capacity_total" {
		t.Fatalf("expected invalid_capacity_total, got %+v", r)
	}
}

func TestEstimateCapacityRunwayTrendsAndSaturated(t *testing.T) {
	base := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)

	// Rising 5%/day from 40% over 24 hours (end ~44.79%). Threshold 85%.
	samples := makeLinearSamples(base, 24, time.Hour, 40.0, 5.0)
	// Reverse order to verify sorting works.
	for i, j := 0, len(samples)-1; i < j; i, j = i+1, j-1 {
		samples[i], samples[j] = samples[j], samples[i]
	}
	res := EstimateCapacityRunway(ForecastRequest{
		Metric:  "ram_pct",
		Samples: samples,
	})
	if res.Status != StatusProjected || res.DaysToSaturation == nil || res.ProjectedAt == nil {
		t.Fatalf("expected projected runway, got %+v", res)
	}
	if !almostEqual(res.SlopePerDay, 5.0, 1e-6) || !almostEqual(res.RSquared, 1.0, 1e-6) {
		t.Fatalf("unexpected regression stats: slope=%v r2=%v", res.SlopePerDay, res.RSquared)
	}
	if *res.DaysToSaturation <= 7 || *res.DaysToSaturation >= 9 {
		t.Fatalf("unexpected days to saturation: %v", *res.DaysToSaturation)
	}

	// CapacityTotal normalization (500/1000 -> 50%).
	absSamples := makeLinearSamples(base, 24, time.Hour, 500.0, 20.0)
	resAbs := EstimateCapacityRunway(ForecastRequest{
		Metric:        "pool_gib",
		Samples:       absSamples,
		CapacityTotal: 1000.0,
	})
	if resAbs.Status != StatusProjected || !almostEqual(resAbs.SlopePerDay, 2.0, 1e-6) {
		t.Fatalf("expected normalized 2%%/day slope, got %+v", resAbs)
	}

	// Already saturated.
	satSamples := makeLinearSamples(base, 24, time.Hour, 85.0, 1.0)
	resSat := EstimateCapacityRunway(ForecastRequest{Metric: "full", Samples: satSamples})
	if resSat.Status != StatusSaturated || resSat.DaysToSaturation == nil || *resSat.DaysToSaturation != 0 {
		t.Fatalf("expected saturated with 0 days, got %+v", resSat)
	}

	// Falling trend.
	fallSamples := makeLinearSamples(base, 24, time.Hour, 60.0, -2.0)
	resFall := EstimateCapacityRunway(ForecastRequest{Metric: "falling", Samples: fallSamples})
	if resFall.Status != StatusStableOrFalling || resFall.DaysToSaturation != nil {
		t.Fatalf("expected stable_or_falling, got %+v", resFall)
	}

	// Tiny slope beyond maxProjectedDays should still yield DaysToSaturation without overflowing ProjectedAt.
	tinySamples := makeLinearSamples(base, 24, time.Hour, 40.0, 0.0001)
	resTiny := EstimateCapacityRunway(ForecastRequest{Metric: "tiny", Samples: tinySamples})
	if resTiny.Status != StatusProjected || resTiny.DaysToSaturation == nil || resTiny.ProjectedAt != nil {
		t.Fatalf("expected projected without ProjectedAt overflow, got %+v", resTiny)
	}
}

func TestRankPlacementTOPSISAndModes(t *testing.T) {
	nodes := []CRSNode{
		{ID: "node1", Hostname: "node1", Online: true, GuestCount: 8, CPUCores: 16, CPUAllocated: 14, CPULoadPct: 80, MemoryTotalGiB: 64, MemoryAllocatedGiB: 56, MemoryUsedGiB: 50, DiskFreeRatio: 0.2, NetworkLoadPct: 70},
		{ID: "node2", Hostname: "node2", Online: true, GuestCount: 2, CPUCores: 16, CPUAllocated: 4, CPULoadPct: 20, MemoryTotalGiB: 64, MemoryAllocatedGiB: 16, MemoryUsedGiB: 12, DiskFreeRatio: 0.8, NetworkLoadPct: 10},
		{ID: "node3", Hostname: "node3", Online: true, Maintenance: true, GuestCount: 0, CPUCores: 16, MemoryTotalGiB: 64, DiskFreeRatio: 0.9},
		{ID: "sve4", Hostname: "sve4", Online: false, MemoryTotalGiB: 64},
	}
	wl := CRSWorkload{ID: "vm-101", Name: "app", VCPUs: 2, MemoryGiB: 4}

	for _, mode := range []CRSMode{CRSModeBasic, CRSModeStatic, CRSModeDynamic} {
		res, err := RankPlacement(nodes, wl, CRSConfig{Mode: mode})
		if err != nil {
			t.Fatalf("mode %s returned unexpected error: %v", mode, err)
		}
		if res.RecommendedNodeID != "node2" {
			t.Fatalf("mode %s expected node2, got %+v", mode, res)
		}
		if !res.Imbalanced || res.ClusterImbalancePct < 30 {
			t.Fatalf("mode %s expected imbalanced cluster, got %+v", mode, res)
		}
	}

	// Unknown mode fails cleanly.
	if _, err := RankPlacement(nodes, wl, CRSConfig{Mode: "quantum"}); err == nil {
		t.Fatal("expected error for unknown CRS mode")
	}

	// Identical eligible nodes tie honestly at 0.5 with deterministic ID order.
	tied := []CRSNode{
		{ID: "node-b", Online: true, CPUCores: 8, CPULoadPct: 30, MemoryTotalGiB: 32, MemoryUsedGiB: 8, DiskFreeRatio: 0.5, NetworkLoadPct: 10},
		{ID: "node-a", Online: true, CPUCores: 8, CPULoadPct: 30, MemoryTotalGiB: 32, MemoryUsedGiB: 8, DiskFreeRatio: 0.5, NetworkLoadPct: 10},
	}
	tieRes, err := RankPlacement(tied, wl, CRSConfig{Mode: CRSModeDynamic})
	if err != nil || tieRes.RecommendedNodeID != "node-a" || !almostEqual(tieRes.Candidates[0].Score, 0.5, 1e-9) {
		t.Fatalf("unexpected tie result: %+v err=%v", tieRes, err)
	}

	// Single eligible node via exclusion.
	singleRes, err := RankPlacement(tied, CRSWorkload{ID: "vm-1", MemoryGiB: 4, ExcludeNodeIDs: []string{"node-a"}}, CRSConfig{})
	if err != nil || singleRes.RecommendedNodeID != "node-b" || singleRes.Candidates[0].Score != 1.0 {
		t.Fatalf("unexpected single eligible result: %+v err=%v", singleRes, err)
	}

	// Anti-flap tracker.
	tracker := NewImbalanceTracker(30, 3)
	if trig, s := tracker.Step(35); trig || s != 1 {
		t.Fatalf("round 1 expected false/1, got %v/%d", trig, s)
	}
	if trig, s := tracker.Step(math.NaN()); trig || s != 0 {
		t.Fatalf("NaN expected reset false/0, got %v/%d", trig, s)
	}
	_, _ = tracker.Step(40)
	_, _ = tracker.Step(42)
	if trig, s := tracker.Step(45); !trig || s != 3 {
		t.Fatalf("round 3 expected trigger true/3, got %v/%d", trig, s)
	}
}

func TestContentionAndEvacuation(t *testing.T) {
	c := ComputeContention(HostCapacity{
		ID:                   "node1",
		Hostname:             "node1",
		Online:               true,
		PhysicalCPUs:         16,
		AllocatedVCPUs:       48,
		LoadAvg1m:            12,
		PSICPUSomePct:        25,
		IOWaitPct:            10,
		CPUStealPct:          5,
		CPUReadyPct:          4,
		PhysicalMemGiB:       64,
		GuestRSSGiB:          50,
		ZFSARCGiB:            12,
		HostReserveGiB:       8,
		AllocatedMemGiB:      80,
		DiskTotalGiB:         500,
		DiskUsedGiB:          200,
		DiskThinAllocatedGiB: 900,
	})
	if c.EffectiveMemHeadroomGiB != -6 || c.Severity != "critical" {
		t.Fatalf("unexpected contention score: %+v", c)
	}

	// Zero / NaN capacity must not produce NaN/Inf.
	zero := ComputeContention(HostCapacity{ID: "z", PhysicalCPUs: math.NaN(), PhysicalMemGiB: 0})
	if math.IsNaN(zero.CPUContentionScore) || math.IsInf(zero.MemOvercommitRatio, 0) {
		t.Fatalf("non-finite contention output: %+v", zero)
	}

	nodes := []HostCapacity{
		{ID: "n1", Hostname: "n1", Online: true, PhysicalCPUs: 16, AllocatedVCPUs: 8, PhysicalMemGiB: 64, GuestRSSGiB: 16, HostReserveGiB: 4, DiskTotalGiB: 200, DiskUsedGiB: 50},
		{ID: "n2", Hostname: "n2", Online: true, PhysicalCPUs: 16, AllocatedVCPUs: 8, PhysicalMemGiB: 64, GuestRSSGiB: 16, HostReserveGiB: 4, DiskTotalGiB: 200, DiskUsedGiB: 50},
		{ID: "n3", Hostname: "n3", Online: true, PhysicalCPUs: 16, AllocatedVCPUs: 8, PhysicalMemGiB: 64, GuestRSSGiB: 16, HostReserveGiB: 4, DiskTotalGiB: 200, DiskUsedGiB: 50},
	}
	guests := []GuestPlacement{
		{ID: "g1", NodeID: "n1", Running: true, HA: true, VCPUs: 4, MemoryGiB: 16, DiskGiB: 40},
		{ID: "g2", NodeID: "n2", Running: true, HA: false, VCPUs: 4, MemoryGiB: 16, DiskGiB: 40},
		{ID: "g3", NodeID: "n3", Running: true, HA: true, VCPUs: 4, MemoryGiB: 16, DiskGiB: 40},
	}
	n1 := SimulateEvacuation(nodes, guests, 1)
	if !n1.Feasible || n1.ScenariosEvaluated != 3 {
		t.Fatalf("expected feasible N+1 across 3 scenarios, got %+v", n1)
	}

	// N+2 with heavy HA memory demand must fail with memory bottleneck.
	heavyGuests := []GuestPlacement{
		{ID: "h1", NodeID: "n1", Running: true, HA: true, VCPUs: 4, MemoryGiB: 30},
		{ID: "h2", NodeID: "n2", Running: true, HA: true, VCPUs: 4, MemoryGiB: 30},
		{ID: "h3", NodeID: "n3", Running: true, HA: false, VCPUs: 4, MemoryGiB: 30},
	}
	n2 := SimulateEvacuation(nodes, heavyGuests, 2)
	if n2.Feasible || n2.WorstScenario == nil || n2.WorstScenario.Bottleneck != "memory" {
		t.Fatalf("expected infeasible N+2 memory bottleneck, got %+v", n2)
	}
	// HA-only skips h3 (non-HA), so losing n1+n2 still has to place h1+h2 = 60 GiB -> still fails; losing n2+n3 only places h2=30 -> ok.
	n2HA := SimulateHAEvacuation(nodes, heavyGuests, 2)
	if n2HA.Feasible {
		t.Fatalf("expected HA N+2 still infeasible for h1+h2=60 GiB, got %+v", n2HA)
	}
	// Invalid failure counts.
	if inv := SimulateEvacuation(nodes, guests, 3); inv.Feasible || inv.Reason != "insufficient_online_nodes" {
		t.Fatalf("expected insufficient_online_nodes, got %+v", inv)
	}
	if inv := SimulateEvacuation(nodes, guests, 0); inv.Feasible || inv.Reason != "invalid_failure_count" {
		t.Fatalf("expected invalid_failure_count, got %+v", inv)
	}
}

func TestEvaluateRootCauseHints(t *testing.T) {
	if got := EvaluateRootCauseHints(TelemetrySignals{}); len(got) != 0 {
		t.Fatalf("expected 0 hints on empty signals, got %+v", got)
	}
	// NaN/Inf must be ignored cleanly.
	if got := EvaluateRootCauseHints(TelemetrySignals{VMCPUPct: math.NaN(), DiskAwaitMs: math.Inf(1)}); len(got) != 0 {
		t.Fatalf("expected 0 hints for NaN/Inf, got %+v", got)
	}

	// Explicit 0% PG cache hit ratio MUST fire, while nil MUST NOT.
	zeroHit := 0.0
	negHead := -2.5
	hints := EvaluateRootCauseHints(TelemetrySignals{
		VMCPUPct:             88,
		LoadPerCore:          2.1,
		PSIIOFullPct:         18,
		DiskAwaitMs:          95,
		DiskQueueDepth:       12,
		HTTPP99Ms:            900,
		PGIdleInTx:           9,
		PGCacheHitRatioPct:   &zeroHit,
		EffectiveHeadroomGiB: &negHead,
		CorosyncRTTMs:        35,
		NICName:              "ens224",
		NICTxDrops:           42,
		ChronyOffsetMs:       -150,
	})
	codes := make(map[string]bool, len(hints))
	for _, h := range hints {
		codes[h.RuleCode] = true
	}
	for _, want := range []string{
		"STORAGE_IO_SATURATION_NOT_CPU",
		"PG_IDLE_IN_TRANSACTION_STALL",
		"PG_LOW_CACHE_HIT_RATIO",
		"COROSYNC_KNET_NIC_CONGESTION",
		"MEMORY_OVERCOMMIT_PRESSURE",
		"TIME_SYNC_DRIFT_HIGH",
	} {
		if !codes[want] {
			t.Fatalf("missing expected rule %s in %+v", want, hints)
		}
	}
	if codes["COMPUTE_CPU_SATURATION"] || codes["STORAGE_IO_LATENCY_HIGH"] {
		t.Fatalf("correlated IO-vs-CPU rule should suppress standalone rules: %+v", hints)
	}
	// Verify critical hints precede warning hints.
	for i := 1; i < len(hints); i++ {
		if severityRank(hints[i].Severity) < severityRank(hints[i-1].Severity) {
			t.Fatalf("hints not sorted by severity: %+v", hints)
		}
	}
}

func TestClassifyRightsizing(t *testing.T) {
	profiles := []GuestUsageProfile{
		{ID: "vm-zombie", Running: true, AllocatedVCPUs: 4, AllocatedMemGiB: 8, AllocatedDiskGiB: 100, SampleCount: 168, ObservedHours: 200, CPUP95Pct: 0.2, MemP95Pct: 12, NetKBpsP95: 0.5, DiskKBpsP95: 1.0},
		{ID: "vm-not-yet-zombie", Running: true, AllocatedVCPUs: 4, AllocatedMemGiB: 8, AllocatedDiskGiB: 100, SampleCount: 48, ObservedHours: 48, CPUP95Pct: 0.2, MemP95Pct: 12, NetKBpsP95: 0.5, DiskKBpsP95: 1.0},
		{ID: "vm-under", Running: true, AllocatedVCPUs: 4, AllocatedMemGiB: 8, SampleCount: 48, ObservedHours: 48, CPUP95Pct: 92, MemP95Pct: 91},
		{ID: "vm-right", Running: true, AllocatedVCPUs: 4, AllocatedMemGiB: 8, SampleCount: 48, ObservedHours: 48, CPUP95Pct: 55, MemP95Pct: 60},
		{ID: "vm-low-samples", Running: true, AllocatedVCPUs: 2, AllocatedMemGiB: 4, SampleCount: 10, ObservedHours: 10, CPUP95Pct: 5, MemP95Pct: 10},
		{ID: "vm-nan", Running: true, AllocatedVCPUs: 2, AllocatedMemGiB: 4, SampleCount: 48, ObservedHours: 48, CPUP95Pct: math.NaN(), MemP95Pct: 20},
		{ID: "vm-stopped", Running: false, AllocatedVCPUs: 2, AllocatedMemGiB: 4, SampleCount: 48, ObservedHours: 48},
	}

	sum := ClassifyRightsizing(profiles, RightsizingConfig{})
	byID := make(map[string]RightsizingDecision, len(sum.Items))
	for _, item := range sum.Items {
		byID[item.ID] = item
	}
	if byID["vm-zombie"].Classification != ClassIdleZombie || byID["vm-zombie"].ReclaimableVCPUs != 4 || byID["vm-zombie"].ReclaimableDiskGiB != 100 {
		t.Fatalf("unexpected zombie decision: %+v", byID["vm-zombie"])
	}
	if byID["vm-not-yet-zombie"].Classification != ClassOverProvisioned {
		t.Fatalf("under-7d low usage should be over_provisioned, got %+v", byID["vm-not-yet-zombie"])
	}
	if byID["vm-under"].Classification != ClassUnderProvisioned || byID["vm-under"].RecommendedVCPUs != 6 || byID["vm-under"].RecommendedMemGiB != 10 {
		t.Fatalf("unexpected under_provisioned decision: %+v", byID["vm-under"])
	}
	if byID["vm-right"].Classification != ClassRightSized {
		t.Fatalf("unexpected right_sized decision: %+v", byID["vm-right"])
	}
	if byID["vm-low-samples"].Classification != ClassInsufficientData || byID["vm-nan"].Classification != ClassInsufficientData || byID["vm-stopped"].Classification != ClassInsufficientData {
		t.Fatalf("expected insufficient_data entries, got %+v", sum.Counts)
	}
	if sum.ReclaimableVCPUs != 7 {
		t.Fatalf("expected 4 (zombie) + 3 (over_provisioned) = 7 reclaimable vCPUs, got %d", sum.ReclaimableVCPUs)
	}
}

func TestAggregateShowback(t *testing.T) {
	records := []UsageRecord{
		{Pool: "prod", Tenant: "acme", GuestID: "vm-1", VCPUHours: 24, GiBRAMHours: 96, GiBStorageMonth: 100, EgressGiB: 10},
		{Pool: "prod", Tenant: "acme", GuestID: "vm-1", VCPUHours: 24, GiBRAMHours: 96, GiBStorageMonth: 0, EgressGiB: 5},
		{Pool: "", Tenant: "", GuestID: "ct-2", VCPUHours: 12, GiBRAMHours: 24, GiBStorageMonth: 20, EgressGiB: 2},
		{Pool: "bad", Tenant: "bad", GuestID: "vm-neg", VCPUHours: -1, GiBRAMHours: 10},
		{Pool: "bad", Tenant: "bad", GuestID: "vm-nan", VCPUHours: math.NaN(), GiBRAMHours: 10},
	}

	// Pure usage mode (no rates).
	pure := AggregateShowback(records, RateCard{Currency: "USD"})
	if pure.CostEnabled || pure.Currency != "" || pure.SkippedInvalid != 2 {
		t.Fatalf("unexpected pure showback header: %+v", pure)
	}
	if pure.GrandTotal.VCPUHours != 60 || pure.GrandTotal.GuestCount != 2 {
		t.Fatalf("unexpected grand total: %+v", pure.GrandTotal)
	}
	if pure.ByPool["prod"].GuestCount != 1 || pure.ByPool["prod"].VCPUHours != 48 {
		t.Fatalf("unexpected prod pool bucket: %+v", pure.ByPool["prod"])
	}
	if pure.ByPool["unassigned"].VCPUHours != 12 || pure.ByTenant["unassigned"].EgressGiB != 2 {
		t.Fatalf("unexpected unassigned bucket: %+v / %+v", pure.ByPool["unassigned"], pure.ByTenant["unassigned"])
	}

	// Rated mode with one negative rate ignored.
	rated := AggregateShowback(records, RateCard{
		Currency:           "USD",
		PerVCPUHour:        0.1,
		PerGiBRAMHour:      0.01,
		PerGiBStorageMonth: -5,
		PerEgressGiB:       0.5,
	})
	wantCost := 60*0.1 + 216*0.01 + 17*0.5
	if !rated.CostEnabled || rated.Currency != "USD" || !almostEqual(rated.GrandTotal.EstimatedCost, wantCost, 1e-9) {
		t.Fatalf("expected cost %.4f, got %+v", wantCost, rated.GrandTotal)
	}
}
