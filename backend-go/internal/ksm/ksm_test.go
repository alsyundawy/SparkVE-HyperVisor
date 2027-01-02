package ksm

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestComputeAdaptiveKSM(t *testing.T) {
	const total uint64 = 64 * 1024 * 1024 * 1024 // 64 GiB

	idle := ComputeAdaptiveKSM(total, total/2, 50, 20)
	if idle.Run != 0 || idle.PagesToScan != DefaultMinPagesToScan || idle.SleepMillisecs != DefaultSleepMillisecs {
		t.Fatalf("expected idle KSM policy, got %+v", idle)
	}

	atThreshold := ComputeAdaptiveKSM(total, total/5, 20, 20)
	if atThreshold.Run != 0 {
		t.Fatalf("expected KSM idle at exact threshold, got %+v", atThreshold)
	}

	low := ComputeAdaptiveKSM(total, total/10, 10, 20)
	if low.Run != 1 || low.PagesToScan <= DefaultMinPagesToScan || low.PagesToScan >= DefaultMaxPagesToScan || low.SleepMillisecs != DefaultSleepMillisecs {
		t.Fatalf("expected proportional active KSM policy, got %+v", low)
	}

	critical := ComputeAdaptiveKSM(total, 0, 0, 20)
	if critical.Run != 1 || critical.PagesToScan != DefaultMaxPagesToScan || critical.SleepMillisecs != MinSleepMillisecs {
		t.Fatalf("expected max-boost KSM policy at 0%% free, got %+v", critical)
	}

	derived := ComputeAdaptiveKSM(total, total/20, math.NaN(), 0)
	if derived.Run != 1 || derived.ThresholdPct != DefaultThresholdPct || derived.FreePct < 4.9 || derived.FreePct > 5.1 {
		t.Fatalf("expected derived freePct and default threshold, got %+v", derived)
	}

	zeroTotal := ComputeAdaptiveKSM(0, 0, 0, 20)
	if zeroTotal.Run != 0 {
		t.Fatalf("expected disabled KSM when totalBytes=0, got %+v", zeroTotal)
	}
}

func TestStepAdaptivePages(t *testing.T) {
	if got := StepAdaptivePages(DefaultMinPagesToScan, 5, 20); got != DefaultMinPagesToScan+DefaultBoostPages {
		t.Fatalf("expected boost to %d, got %d", DefaultMinPagesToScan+DefaultBoostPages, got)
	}
	if got := StepAdaptivePages(DefaultMaxPagesToScan, 5, 20); got != DefaultMaxPagesToScan {
		t.Fatalf("expected clamped max %d, got %d", DefaultMaxPagesToScan, got)
	}
	if got := StepAdaptivePages(200, 30, 20); got != 150 {
		t.Fatalf("expected decay to 150, got %d", got)
	}
	if got := StepAdaptivePages(DefaultMinPagesToScan, 30, 20); got != DefaultMinPagesToScan {
		t.Fatalf("expected clamped min %d, got %d", DefaultMinPagesToScan, got)
	}
}

func TestValidateAndBuildWritePlan(t *testing.T) {
	plan, err := BuildWritePlan(1, 256, 20)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(plan) != 3 || plan[0].File != "pages_to_scan" || plan[1].File != "sleep_millisecs" || plan[2].File != "run" {
		t.Fatalf("unexpected plan ordering: %+v", plan)
	}

	stopPlan, err := BuildWritePlan(0, 0, 0)
	if err != nil || len(stopPlan) != 1 || stopPlan[0].File != "run" || stopPlan[0].Value != "0" {
		t.Fatalf("unexpected stop plan: %v %+v", err, stopPlan)
	}

	bad := []struct{ run, pages, sleep int }{
		{-1, 64, 20},
		{3, 64, 20},
		{1, -5, 20},
		{1, MaxPagesToScan + 1, 20},
		{1, 64, MinSleepMillisecs - 1},
		{1, 64, MaxSleepMillisecs + 1},
	}
	for _, tc := range bad {
		if _, err := BuildWritePlan(tc.run, tc.pages, tc.sleep); err == nil {
			t.Fatalf("expected error for %+v", tc)
		}
	}
}

func TestReadAndApplyKSMOpenRoot(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"run":                "0\n",
		"pages_to_scan":      "100\n",
		"sleep_millisecs":    "20\n",
		"pages_shared":       "12\n",
		"pages_sharing":      "48\n",
		"pages_unshared":     "200\n",
		"pages_volatile":     "5\n",
		"full_scans":         "3\n",
		"merge_across_nodes": "1\n",
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}

	stats, err := ReadKSMStats(dir)
	if err != nil {
		t.Fatalf("ReadKSMStats: %v", err)
	}
	if !stats.Available || stats.PagesShared != 12 || stats.PagesSharing != 48 || stats.MergeAcrossNodes == nil || *stats.MergeAcrossNodes != 1 {
		t.Fatalf("unexpected stats: %+v", stats)
	}

	if _, err := ApplyKSM(dir, 1, 512, 15); err != nil {
		t.Fatalf("ApplyKSM: %v", err)
	}
	updated, err := ReadKSMStats(dir)
	if err != nil || updated.Run != 1 || updated.PagesToScan != 512 || updated.SleepMillisecs != 15 {
		t.Fatalf("unexpected updated stats: %v %+v", err, updated)
	}

	// Verify symlink escape outside root is rejected by os.OpenRoot.
	outside := filepath.Join(t.TempDir(), "run")
	if err := os.WriteFile(outside, []byte("0\n"), 0o600); err != nil {
		t.Fatalf("write outside: %v", err)
	}
	if err := os.Remove(filepath.Join(dir, "run")); err != nil {
		t.Fatalf("remove run: %v", err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "run")); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	if _, err := ApplyKSM(dir, 1, 64, 20); err == nil {
		t.Fatal("expected symlink escape to be rejected by os.OpenRoot")
	}
	b, _ := os.ReadFile(outside)
	if strings.TrimSpace(string(b)) != "0" {
		t.Fatalf("outside file was modified: %q", string(b))
	}
}
