package backup

import (
	"testing"
	"time"
)

func TestSimulatePrunePreservesProtectedAndISOWeek(t *testing.T) {
	now := time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)
	// 2026-12-31 (Thu) and 2027-01-01 (Fri) share ISO week 2026-W53; 2026-12-27 (Sun) is 2026-W52.
	archives := []PruneArchive{
		{ID: "prot-old", CreatedAt: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC), SizeGB: 10.5, Protected: true},
		{ID: "jan1-2027", CreatedAt: time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC), SizeGB: 5.0},
		{ID: "dec31-2026", CreatedAt: time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC), SizeGB: 4.5},
		{ID: "dec27-2026", CreatedAt: time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC), SizeGB: 6.0},
		{ID: "dec20-2026", CreatedAt: time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC), SizeGB: 3.0},
	}

	decisions := SimulatePrune(archives, PrunePolicy{
		KeepWeekly:          2,
		MaxProtectedBackups: 1,
	}, now)

	byID := make(map[string]PruneDecision, len(decisions))
	for _, d := range decisions {
		byID[d.ID] = d
	}

	if byID["prot-old"].Action != "keep" || byID["prot-old"].Reason != "protected" {
		t.Fatalf("expected protected archive kept regardless of age, got %+v", byID["prot-old"])
	}
	if byID["jan1-2027"].Action != "keep" || byID["dec27-2026"].Action != "keep" {
		t.Fatalf("expected ISO week buckets 2026-W53 and 2026-W52 kept: jan1=%+v dec27=%+v", byID["jan1-2027"], byID["dec27-2026"])
	}
	if byID["dec31-2026"].Action != "remove" || byID["dec31-2026"].Reason != "outside-retention" {
		t.Fatalf("expected dec31-2026 removed as duplicate ISO week 2026-W53, got %+v", byID["dec31-2026"])
	}
	if byID["dec20-2026"].Action != "remove" {
		t.Fatalf("expected dec20-2026 removed outside keepWeekly=2, got %+v", byID["dec20-2026"])
	}

	summary := SimulatePruneSummary(archives, PrunePolicy{KeepWeekly: 2, MaxProtectedBackups: 1}, now)
	if summary.Total != 5 || summary.KeepCount != 3 || summary.RemoveCount != 2 || summary.ProtectedCount != 1 {
		t.Fatalf("unexpected summary counts: %+v", summary)
	}
	if summary.ReclaimableGB != 7.5 || !summary.MaxProtectedReached {
		t.Fatalf("unexpected reclaimable/cap flags: %+v", summary)
	}
}

func TestSimulatePruneMissingTimestampAndNegativePolicy(t *testing.T) {
	archives := []PruneArchive{
		{ID: "no-ts"},
		{ID: "ok-1", CreatedAt: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)},
	}
	decisions := SimulatePrune(archives, PrunePolicy{KeepDaily: -3, KeepLast: 1}, time.Time{})
	byID := make(map[string]PruneDecision, len(decisions))
	for _, d := range decisions {
		byID[d.ID] = d
	}
	if byID["no-ts"].Action != "keep" || byID["no-ts"].Reason != "invalid-timestamp" {
		t.Fatalf("expected missing timestamp preserved safely, got %+v", byID["no-ts"])
	}
	if byID["ok-1"].Action != "keep" {
		t.Fatalf("expected ok-1 retained by keepLast=1, got %+v", byID["ok-1"])
	}
}
