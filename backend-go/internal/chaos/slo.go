// Package chaos computes empirical RTO, RPO, and convergence SLOs from measured drill events (FI-01 / FI-02).
package chaos

import (
	"errors"
	"time"
)

// DrillMeasurement captures real measured timestamps from a controlled lab fault-injection drill.
type DrillMeasurement struct {
	Scenario      string    `json:"scenario"`
	FaultStart    time.Time `json:"faultStart"`
	DetectedAt    time.Time `json:"detectedAt"`
	FencedAt      time.Time `json:"fencedAt"`
	RecoveredAt   time.Time `json:"recoveredAt"`
	LastBackupAt  time.Time `json:"lastBackupAt"`
	IntegrityOK   bool      `json:"integrityOk"`
	MaxRTOSeconds int64     `json:"maxRtoSeconds"`
	MaxRPOSeconds int64     `json:"maxRpoSeconds"`
}

// SLOReport summarizes measured RTO/RPO/detection/fencing intervals and objective compliance.
type SLOReport struct {
	Scenario    string `json:"scenario"`
	DetectionMs int64  `json:"detectionMs"`
	FencingMs   int64  `json:"fencingMs"`
	RTOSeconds  int64  `json:"rtoSeconds"`
	RPOSeconds  int64  `json:"rpoSeconds"`
	IntegrityOK bool   `json:"integrityOk"`
	Passed      bool   `json:"passed"`
}

// Evaluate computes empirical SLO metrics without fabricating missing timestamps.
func Evaluate(m DrillMeasurement) (SLOReport, error) {
	if m.Scenario == "" || m.FaultStart.IsZero() || m.RecoveredAt.IsZero() {
		return SLOReport{}, errors.New("scenario, faultStart, and recoveredAt are required")
	}
	if m.RecoveredAt.Before(m.FaultStart) {
		return SLOReport{}, errors.New("recoveredAt cannot precede faultStart")
	}
	detMs := int64(0)
	if !m.DetectedAt.IsZero() && !m.DetectedAt.Before(m.FaultStart) {
		detMs = m.DetectedAt.Sub(m.FaultStart).Milliseconds()
	}
	fenceMs := int64(0)
	if !m.FencedAt.IsZero() && !m.DetectedAt.IsZero() && !m.FencedAt.Before(m.DetectedAt) {
		fenceMs = m.FencedAt.Sub(m.DetectedAt).Milliseconds()
	}
	rto := int64(m.RecoveredAt.Sub(m.FaultStart).Seconds())
	rpo := int64(0)
	if !m.LastBackupAt.IsZero() && !m.FaultStart.Before(m.LastBackupAt) {
		rpo = int64(m.FaultStart.Sub(m.LastBackupAt).Seconds())
	}
	passed := m.IntegrityOK
	if m.MaxRTOSeconds > 0 && rto > m.MaxRTOSeconds {
		passed = false
	}
	if m.MaxRPOSeconds > 0 && rpo > m.MaxRPOSeconds {
		passed = false
	}
	return SLOReport{
		Scenario:    m.Scenario,
		DetectionMs: detMs,
		FencingMs:   fenceMs,
		RTOSeconds:  rto,
		RPOSeconds:  rpo,
		IntegrityOK: m.IntegrityOK,
		Passed:      passed,
	}, nil
}
