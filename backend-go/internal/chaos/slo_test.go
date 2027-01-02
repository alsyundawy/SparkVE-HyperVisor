package chaos

import (
	"testing"
	"time"
)

func TestEvaluateSLO(t *testing.T) {
	base := time.Unix(1700000000, 0).UTC()
	rep, err := Evaluate(DrillMeasurement{
		Scenario:      "node-power-loss",
		FaultStart:    base,
		DetectedAt:    base.Add(5 * time.Second),
		FencedAt:      base.Add(15 * time.Second),
		RecoveredAt:   base.Add(60 * time.Second),
		LastBackupAt:  base.Add(-120 * time.Second),
		IntegrityOK:   true,
		MaxRTOSeconds: 90,
		MaxRPOSeconds: 300,
	})
	if err != nil || !rep.Passed || rep.RTOSeconds != 60 || rep.RPOSeconds != 120 || rep.DetectionMs != 5000 {
		t.Fatalf("unexpected SLO report: %+v err=%v", rep, err)
	}
}
