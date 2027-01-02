package observability

import (
	"math"
	"testing"
	"time"
)

func TestComputeSLAv2DualPlaneAndMaintenance(t *testing.T) {
	start := time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC) // 28-day Feb (40,320 min)
	end := start.AddDate(0, 1, 0)
	mwStart := start.Add(10 * time.Hour)
	mwEnd := mwStart.Add(2 * time.Hour)

	inc1Ack := start.Add(10*time.Hour + 5*time.Minute)
	inc1Res := start.Add(11 * time.Hour) // fully inside maintenance
	inc2Start := start.Add(24 * time.Hour)
	inc2Res := inc2Start.Add(30 * time.Minute)
	inc3Start := start.Add(24*time.Hour + 15*time.Minute) // overlaps inc2 by 15m
	inc3Res := inc3Start.Add(30 * time.Minute)            // union = 45m total

	rep, err := ComputeSLAv2(SLAv2Request{
		WindowStart:       start,
		WindowEnd:         end,
		TargetSLOPct:      99.9,
		CoveragePct:       99.5,
		MaintenanceWindow: []TimeRange{{Start: mwStart, End: mwEnd}},
		Incidents: []SLAv2Incident{
			{ID: "i1", Plane: "data", Service: "storage", DetectedAt: mwStart, AcknowledgedAt: &inc1Ack, ResolvedAt: &inc1Res},
			{ID: "i2", Plane: "control", Service: "api", DetectedAt: inc2Start, ResolvedAt: &inc2Res},
			{ID: "i3", Plane: "control", Service: "api", DetectedAt: inc3Start, ResolvedAt: &inc3Res},
		},
		ErrorRate5mPct:  2.0,
		ErrorRate1hPct:  2.0,
		ErrorRate30mPct: 0.1,
		ErrorRate6hPct:  0.1,
		ErrorRate3dPct:  0.05,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rep.WindowMinutes != 40320 {
		t.Fatalf("expected Feb 2027 40320 min, got %v", rep.WindowMinutes)
	}
	// Raw downtime = 60m (mw) + 45m (union inc2+inc3) = 105m.
	if math.Abs(rep.RawDowntimeMin-105) > 0.01 {
		t.Fatalf("expected raw downtime 105m, got %v", rep.RawDowntimeMin)
	}
	// SLA-adjusted excludes 60m maintenance => 45m.
	if math.Abs(rep.AdjustedDowntimeMin-45) > 0.01 {
		t.Fatalf("expected adjusted downtime 45m, got %v", rep.AdjustedDowntimeMin)
	}
	if rep.Status != "BREACHED" {
		t.Fatalf("expected BREACHED (45m > 40.32m budget), got %s", rep.Status)
	}
	if rep.BurnAlert != "critical" {
		t.Fatalf("expected critical multi-window burn alert, got %s", rep.BurnAlert)
	}
	if len(rep.FingerprintSHA256) != 64 {
		t.Fatalf("expected 64-char sha256 fingerprint, got %q", rep.FingerprintSHA256)
	}
}

func TestComputeSLAv2InsufficientCoverageAndOpenIncident(t *testing.T) {
	start := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	end := start.Add(24 * time.Hour)
	openAt := start.Add(23 * time.Hour)
	rep, err := ComputeSLAv2(SLAv2Request{
		WindowStart:  start,
		WindowEnd:    end,
		TargetSLOPct: 99.9,
		CoveragePct:  80.0,
		Incidents: []SLAv2Incident{
			{ID: "open", Plane: "data", Service: "vm", DetectedAt: openAt, ResolvedAt: nil},
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rep.Status != "INSUFFICIENT_DATA" {
		t.Fatalf("expected INSUFFICIENT_DATA, got %s", rep.Status)
	}
	if math.Abs(rep.RawDowntimeMin-60) > 0.01 {
		t.Fatalf("expected open incident capped at windowEnd (60m), got %v", rep.RawDowntimeMin)
	}
}

func TestValidatePostmortemRef(t *testing.T) {
	valid := []string{"", "/docs/postmortems/2027-01.md", "https://status.example.com/pm/1"}
	for _, v := range valid {
		if err := ValidatePostmortemRef(v); err != nil {
			t.Fatalf("expected %q valid, got %v", v, err)
		}
	}
	invalid := []string{"javascript:alert(1)", "data:text/html,hi", "//evil.example/pm", "http://insecure.example/pm"}
	for _, v := range invalid {
		if err := ValidatePostmortemRef(v); err == nil {
			t.Fatalf("expected %q rejected", v)
		}
	}
}
