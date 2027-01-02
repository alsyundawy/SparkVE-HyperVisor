package tsdb

import (
	"testing"
	"time"
)

func TestRingStoreRecordDownsampleAndBound(t *testing.T) {
	store := NewRingStore()
	base := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)

	// Three samples 10s apart coalesce inside 1h's 30s bucket.
	// True arithmetic mean for [10, 10, 100] is 40 (old EMA gave 55).
	store.Record(Sample{Timestamp: base, CPUPct: 10, MemoryPct: 50, NetRxMbps: 0, NetTxMbps: 10})
	store.Record(Sample{Timestamp: base.Add(10 * time.Second), CPUPct: 10, MemoryPct: 60, NetRxMbps: 20, NetTxMbps: 20})
	store.Record(Sample{Timestamp: base.Add(20 * time.Second), CPUPct: 100, MemoryPct: 70, NetRxMbps: 40, NetTxMbps: 30})
	pts, ok := store.Query("1h")
	if !ok || len(pts) != 1 {
		t.Fatalf("expected 1 coalesced sample, got ok=%v pts=%+v", ok, pts)
	}
	got := pts[0]
	if got.Count != 3 || got.CPUPct != 40 || got.CPUMinPct != 10 || got.CPUMaxPct != 100 {
		t.Fatalf("unexpected CPU bucket accumulator: %+v", got)
	}
	if got.MemoryPct != 60 || got.MemoryMinPct != 50 || got.MemoryMaxPct != 70 {
		t.Fatalf("unexpected memory bucket accumulator: %+v", got)
	}
	if got.NetRxMbps != 20 || got.NetRxMinMbps != 0 || got.NetRxMaxMbps != 40 ||
		got.NetTxMbps != 20 || got.NetTxMinMbps != 10 || got.NetTxMaxMbps != 30 {
		t.Fatalf("unexpected network bucket accumulator: %+v", got)
	}

	// 150 distinct 1-minute samples cap 1h buffer at maxPts=120.
	for i := 1; i <= 150; i++ {
		store.Record(Sample{Timestamp: base.Add(time.Duration(i) * time.Minute), CPUPct: float64(i % 100)})
	}
	pts, ok = store.Query("1h")
	if !ok || len(pts) != 120 {
		t.Fatalf("expected 120 capped points for 1h, got ok=%v len=%d", ok, len(pts))
	}
	if _, valid := store.Query("99y"); valid {
		t.Fatal("expected unknown window to return ok=false")
	}
}
