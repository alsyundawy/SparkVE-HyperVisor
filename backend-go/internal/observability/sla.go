// Package observability provides SRE SLA/SLO error budgets, burn rates, MTTD/MTTR,
// percentile aggregation, and perceptual heatmap scaling helpers.
package observability

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"net/url"
	"slices"
	"sort"
	"strings"
	"time"
)

const (
	monthlyMinutes      = 43200.0
	rolling30dMinutes   = 30.0 * 24.0 * 60.0 // 720h canonical burn-rate normalization window
	minValidCoveragePct = 95.0
)

// TimeRange defines a closed-open UTC interval [Start, End).
type TimeRange struct {
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
}

// SLAv2Incident records an outage incident attributed to control or data plane.
type SLAv2Incident struct {
	ID             string     `json:"id"`
	Plane          string     `json:"plane"` // control | data
	Service        string     `json:"service"`
	DetectedAt     time.Time  `json:"detectedAt"`
	AcknowledgedAt *time.Time `json:"acknowledgedAt,omitempty"`
	ResolvedAt     *time.Time `json:"resolvedAt,omitempty"`
	RootCause      string     `json:"rootCause,omitempty"`
	PostmortemRef  string     `json:"postmortemRef,omitempty"`
}

// SLAv2Request defines calendar-accurate dual-plane SLA evaluation inputs.
type SLAv2Request struct {
	DocID             string          `json:"docId,omitempty"`
	WindowStart       time.Time       `json:"windowStart"`
	WindowEnd         time.Time       `json:"windowEnd"`
	TargetSLOPct      float64         `json:"targetSloPct"`
	CoveragePct       float64         `json:"coveragePct"`
	MaintenanceWindow []TimeRange     `json:"maintenanceWindows,omitempty"`
	Incidents         []SLAv2Incident `json:"incidents,omitempty"`
	ErrorRate5mPct    float64         `json:"errorRate5mPct"`
	ErrorRate30mPct   float64         `json:"errorRate30mPct"`
	ErrorRate1hPct    float64         `json:"errorRate1hPct"`
	ErrorRate6hPct    float64         `json:"errorRate6hPct"`
	ErrorRate3dPct    float64         `json:"errorRate3dPct"`
	LatencySamplesMs  []float64       `json:"latencySamplesMs,omitempty"`
}

// BurnDownPoint plots remaining error budget percentage by calendar day.
type BurnDownPoint struct {
	Day          string  `json:"day"`
	RemainingPct float64 `json:"remainingPct"`
}

// SLAv2Report captures dual-plane raw vs SLA-adjusted uptime, multi-window burn-rate alerts,
// coverage status, burn-down curve, and deterministic canonical JSON SHA-256 fingerprint.
type SLAv2Report struct {
	DocID                string          `json:"docId,omitempty"`
	WindowStart          time.Time       `json:"windowStart"`
	WindowEnd            time.Time       `json:"windowEnd"`
	WindowMinutes        float64         `json:"windowMinutes"`
	TargetSLOPct         float64         `json:"targetSloPct"`
	BudgetMinutes        float64         `json:"budgetMinutes"`
	Rolling30dBudgetMin  float64         `json:"rolling30dBudgetMinutes"`
	CoveragePct          float64         `json:"coveragePct"`
	RawDowntimeMin       float64         `json:"rawDowntimeMin"`
	AdjustedDowntimeMin  float64         `json:"adjustedDowntimeMin"`
	RawUptimePct         float64         `json:"rawUptimePct"`
	SLAAdjustedUptimePct float64         `json:"slaAdjustedUptimePct"`
	ControlPlaneUptime   float64         `json:"controlPlaneUptimePct"`
	DataPlaneUptime      float64         `json:"dataPlaneUptimePct"`
	RemainingBudgetPct   float64         `json:"remainingBudgetPct"`
	BurnRate1h           float64         `json:"burnRate1h"`
	BurnRate5m           float64         `json:"burnRate5m"`
	BurnRate6h           float64         `json:"burnRate6h"`
	BurnRate30m          float64         `json:"burnRate30m"`
	BurnRate3d           float64         `json:"burnRate3d"`
	BurnAlert            string          `json:"burnAlert"` // ok | ticket | warning | critical
	Status               string          `json:"status"`    // COMPLIANT | AT_RISK | BREACHED | INSUFFICIENT_DATA
	MTTDMin              *float64        `json:"mttdMin,omitempty"`
	MTTRMin              *float64        `json:"mttrMin,omitempty"`
	P50Ms                float64         `json:"p50Ms"`
	P95Ms                float64         `json:"p95Ms"`
	P99Ms                float64         `json:"p99Ms"`
	BurnDown             []BurnDownPoint `json:"burnDown,omitempty"`
	FingerprintSHA256    string          `json:"fingerprintSha256"`
}

// IncidentWindow records timestamps used to compute MTTD and MTTR in minutes.
type IncidentWindow struct {
	DetectedAt     time.Time  `json:"detectedAt"`
	AcknowledgedAt *time.Time `json:"acknowledgedAt,omitempty"`
	ResolvedAt     *time.Time `json:"resolvedAt,omitempty"`
}

// SLARequest supplies probe, incident, error-rate, latency, and heatmap inputs for SLA evaluation.
type SLARequest struct {
	TargetSLOPct        float64          `json:"targetSloPct"`
	ProbeDowntimeMin    float64          `json:"probeDowntimeMin"`
	IncidentDowntimeMin float64          `json:"incidentDowntimeMin"`
	ErrorRate1hPct      float64          `json:"errorRate1hPct"`
	ErrorRate6hPct      float64          `json:"errorRate6hPct"`
	MaintenanceActive   bool             `json:"maintenanceActive"`
	Incidents           []IncidentWindow `json:"incidents,omitempty"`
	LatencySamplesMs    []float64        `json:"latencySamplesMs,omitempty"`
	HeatmapCounts       []int            `json:"heatmapCounts,omitempty"`
}

// SLAResummary contains computed monthly error budget, burn-rate alerts, MTTD/MTTR, percentiles,
// and log-scaled heatmap intensities.
type SLAResummary struct {
	TargetSLOPct          float64   `json:"targetSloPct"`
	ErrorBudgetMin        float64   `json:"errorBudgetMin"`
	ConsumedMin           float64   `json:"consumedMin"`
	RemainingPct          float64   `json:"remainingPct"`
	BurnRate1h            float64   `json:"burnRate1h"`
	BurnRate6h            float64   `json:"burnRate6h"`
	AlertSeverity         string    `json:"alertSeverity"`
	SuppressedMaintenance bool      `json:"suppressedMaintenance"`
	MTTDMin               *float64  `json:"mttdMin,omitempty"`
	MTTRMin               *float64  `json:"mttrMin,omitempty"`
	P50Ms                 float64   `json:"p50Ms"`
	P95Ms                 float64   `json:"p95Ms"`
	P99Ms                 float64   `json:"p99Ms"`
	HeatmapScale          []float64 `json:"heatmapScale,omitempty"`
}

// ComputeSLASummary calculates monthly error budgets, multi-window SRE burn rates,
// incident MTTD/MTTR, nearest-rank latency percentiles, and perceptual log1p heatmap scaling.
func ComputeSLASummary(req SLARequest) (SLAResummary, error) {
	if isInvalidFloat(req.TargetSLOPct) || req.TargetSLOPct <= 0 || req.TargetSLOPct >= 100 {
		return SLAResummary{}, errors.New("targetSloPct must be strictly between 0 and 100")
	}
	if isInvalidFloat(req.ProbeDowntimeMin) || req.ProbeDowntimeMin < 0 ||
		isInvalidFloat(req.IncidentDowntimeMin) || req.IncidentDowntimeMin < 0 {
		return SLAResummary{}, errors.New("downtime minutes must be finite and non-negative")
	}
	if isInvalidFloat(req.ErrorRate1hPct) || req.ErrorRate1hPct < 0 ||
		isInvalidFloat(req.ErrorRate6hPct) || req.ErrorRate6hPct < 0 {
		return SLAResummary{}, errors.New("error rates must be finite and non-negative")
	}

	allowedErrPct := 100.0 - req.TargetSLOPct
	budgetMin := monthlyMinutes * allowedErrPct / 100.0
	consumedMin := math.Max(req.ProbeDowntimeMin, req.IncidentDowntimeMin)
	remainingPct := 0.0
	if budgetMin > 0 {
		remainingPct = ((budgetMin - consumedMin) / budgetMin) * 100.0
	}
	if remainingPct < 0 {
		remainingPct = 0
	} else if remainingPct > 100 {
		remainingPct = 100
	}

	burn1h := round2(req.ErrorRate1hPct / allowedErrPct)
	burn6h := round2(req.ErrorRate6hPct / allowedErrPct)

	severity := "ok"
	switch {
	case burn1h >= 14.4:
		severity = "critical"
	case burn6h >= 6.0:
		severity = "warning"
	}
	suppressed := false
	if req.MaintenanceActive && severity != "ok" {
		severity = "ok"
		suppressed = true
	}

	mttd, mttr := computeMTTDMTTR(req.Incidents)
	p50, p95, p99 := computePercentiles(req.LatencySamplesMs)
	scale := computeHeatmapScale(req.HeatmapCounts)

	return SLAResummary{
		TargetSLOPct:          req.TargetSLOPct,
		ErrorBudgetMin:        round2(budgetMin),
		ConsumedMin:           round2(consumedMin),
		RemainingPct:          round2(remainingPct),
		BurnRate1h:            burn1h,
		BurnRate6h:            burn6h,
		AlertSeverity:         severity,
		SuppressedMaintenance: suppressed,
		MTTDMin:               mttd,
		MTTRMin:               mttr,
		P50Ms:                 p50,
		P95Ms:                 p95,
		P99Ms:                 p99,
		HeatmapScale:          scale,
	}, nil
}

func computeMTTDMTTR(incidents []IncidentWindow) (mttd, mttr *float64) {
	var ackSum, resSum float64
	var ackCount, resCount int
	for _, inc := range incidents {
		if inc.DetectedAt.IsZero() {
			continue
		}
		if inc.AcknowledgedAt != nil && !inc.AcknowledgedAt.Before(inc.DetectedAt) {
			ackSum += inc.AcknowledgedAt.Sub(inc.DetectedAt).Minutes()
			ackCount++
		}
		if inc.ResolvedAt != nil && !inc.ResolvedAt.Before(inc.DetectedAt) {
			resSum += inc.ResolvedAt.Sub(inc.DetectedAt).Minutes()
			resCount++
		}
	}
	if ackCount > 0 {
		v := round1(ackSum / float64(ackCount))
		mttd = &v
	}
	if resCount > 0 {
		v := round1(resSum / float64(resCount))
		mttr = &v
	}
	return mttd, mttr
}

func computePercentiles(samples []float64) (p50, p95, p99 float64) {
	clean := make([]float64, 0, len(samples))
	for _, v := range samples {
		if !isInvalidFloat(v) && v >= 0 {
			clean = append(clean, v)
		}
	}
	if len(clean) == 0 {
		return 0, 0, 0
	}
	slices.Sort(clean)
	return nearestRank(clean, 50), nearestRank(clean, 95), nearestRank(clean, 99)
}

func nearestRank(sorted []float64, pct float64) float64 {
	n := len(sorted)
	idx := int(math.Ceil((pct/100.0)*float64(n))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= n {
		idx = n - 1
	}
	return round2(sorted[idx])
}

func computeHeatmapScale(counts []int) []float64 {
	if len(counts) == 0 {
		return nil
	}
	maxCount := 0
	for _, c := range counts {
		if c > maxCount {
			maxCount = c
		}
	}
	out := make([]float64, len(counts))
	if maxCount <= 0 {
		return out
	}
	denom := math.Log1p(float64(maxCount))
	for i, c := range counts {
		if c <= 0 {
			out[i] = 0
			continue
		}
		ratio := math.Log1p(float64(c)) / denom
		if ratio < 0.06 {
			ratio = 0.06
		}
		if ratio > 1.0 {
			ratio = 1.0
		}
		out[i] = round3(ratio)
	}
	return out
}

func isInvalidFloat(v float64) bool {
	return math.IsNaN(v) || math.IsInf(v, 0)
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

func round3(v float64) float64 {
	return math.Round(v*1000) / 1000
}

// ValidatePostmortemRef allows only empty, single-slash relative paths (no "//"), or https:// URLs.
func ValidatePostmortemRef(ref string) error {
	trimmed := strings.TrimSpace(ref)
	if trimmed == "" {
		return nil
	}
	if strings.ContainsAny(trimmed, "\r\n\x00\\") {
		return errors.New("postmortemRef contains forbidden characters")
	}
	if strings.HasPrefix(trimmed, "/") && !strings.HasPrefix(trimmed, "//") {
		return nil
	}
	u, err := url.Parse(trimmed)
	if err != nil || !strings.EqualFold(u.Scheme, "https") || u.Host == "" {
		return errors.New("postmortemRef must be a relative path or https:// URL")
	}
	return nil
}

func mergeIntervals(raw []TimeRange) []TimeRange {
	if len(raw) == 0 {
		return nil
	}
	sorted := make([]TimeRange, len(raw))
	copy(sorted, raw)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].Start.Equal(sorted[j].Start) {
			return sorted[i].End.Before(sorted[j].End)
		}
		return sorted[i].Start.Before(sorted[j].Start)
	})
	out := []TimeRange{sorted[0]}
	for _, cur := range sorted[1:] {
		last := &out[len(out)-1]
		if !cur.Start.After(last.End) {
			if cur.End.After(last.End) {
				last.End = cur.End
			}
		} else {
			out = append(out, cur)
		}
	}
	return out
}

func clipInterval(iv TimeRange, start, end time.Time) (TimeRange, bool) {
	s, e := iv.Start, iv.End
	if s.Before(start) {
		s = start
	}
	if e.After(end) {
		e = end
	}
	if !e.After(s) {
		return TimeRange{}, false
	}
	return TimeRange{Start: s, End: e}, true
}

func totalIntervalMinutes(merged []TimeRange) float64 {
	var mins float64
	for _, iv := range merged {
		if iv.End.After(iv.Start) {
			mins += iv.End.Sub(iv.Start).Minutes()
		}
	}
	return mins
}

func subtractIntervals(base, exclude []TimeRange) []TimeRange {
	if len(base) == 0 || len(exclude) == 0 {
		return base
	}
	out := make([]TimeRange, 0, len(base))
	for _, b := range base {
		cur := []TimeRange{b}
		for _, ex := range exclude {
			next := make([]TimeRange, 0, len(cur))
			for _, seg := range cur {
				if !ex.End.After(seg.Start) || !ex.Start.Before(seg.End) {
					next = append(next, seg)
					continue
				}
				if ex.Start.After(seg.Start) {
					next = append(next, TimeRange{Start: seg.Start, End: ex.Start})
				}
				if ex.End.Before(seg.End) {
					next = append(next, TimeRange{Start: ex.End, End: seg.End})
				}
			}
			cur = next
			if len(cur) == 0 {
				break
			}
		}
		out = append(out, cur...)
	}
	return out
}

// ComputeReportFingerprint hashes the canonical JSON of a report with FingerprintSHA256 cleared.
func ComputeReportFingerprint(rep SLAv2Report) (string, error) {
	rep.FingerprintSHA256 = ""
	raw, err := json.Marshal(rep)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

// ComputeSLAv2 computes calendar-accurate dual-plane uptime, maintenance exclusions,
// multi-window burn-rate alerts normalized to a 30-day rolling budget, and SHA-256 fingerprint.
func ComputeSLAv2(req SLAv2Request) (SLAv2Report, error) {
	if req.WindowStart.IsZero() || req.WindowEnd.IsZero() || !req.WindowEnd.After(req.WindowStart) {
		return SLAv2Report{}, errors.New("windowEnd must be after windowStart")
	}
	if isInvalidFloat(req.TargetSLOPct) || req.TargetSLOPct <= 0 || req.TargetSLOPct >= 100 {
		return SLAv2Report{}, errors.New("targetSloPct must be strictly between 0 and 100")
	}
	if isInvalidFloat(req.CoveragePct) || req.CoveragePct < 0 || req.CoveragePct > 100 {
		return SLAv2Report{}, errors.New("coveragePct must be between 0 and 100")
	}
	rates := []float64{req.ErrorRate5mPct, req.ErrorRate30mPct, req.ErrorRate1hPct, req.ErrorRate6hPct, req.ErrorRate3dPct}
	for _, r := range rates {
		if isInvalidFloat(r) || r < 0 {
			return SLAv2Report{}, errors.New("error rates must be finite and non-negative")
		}
	}

	ws, we := req.WindowStart.UTC(), req.WindowEnd.UTC()
	winMin := we.Sub(ws).Minutes()
	allowedErrPct := 100.0 - req.TargetSLOPct
	budgetMin := winMin * allowedErrPct / 100.0
	rollingBudgetMin := rolling30dMinutes * allowedErrPct / 100.0

	var allRaw, ctrlRaw, dataRaw []TimeRange
	windows := make([]IncidentWindow, 0, len(req.Incidents))
	for _, inc := range req.Incidents {
		if err := ValidatePostmortemRef(inc.PostmortemRef); err != nil {
			return SLAv2Report{}, err
		}
		end := we
		if inc.ResolvedAt != nil && !inc.ResolvedAt.IsZero() {
			end = inc.ResolvedAt.UTC()
		}
		iv, ok := clipInterval(TimeRange{Start: inc.DetectedAt.UTC(), End: end}, ws, we)
		if ok {
			allRaw = append(allRaw, iv)
			if strings.EqualFold(inc.Plane, "control") {
				ctrlRaw = append(ctrlRaw, iv)
			} else {
				dataRaw = append(dataRaw, iv)
			}
		}
		windows = append(windows, IncidentWindow{
			DetectedAt:     inc.DetectedAt.UTC(),
			AcknowledgedAt: inc.AcknowledgedAt,
			ResolvedAt:     inc.ResolvedAt,
		})
	}

	var maintClipped []TimeRange
	for _, mw := range req.MaintenanceWindow {
		if iv, ok := clipInterval(TimeRange{Start: mw.Start.UTC(), End: mw.End.UTC()}, ws, we); ok {
			maintClipped = append(maintClipped, iv)
		}
	}

	mergedAll := mergeIntervals(allRaw)
	mergedMaint := mergeIntervals(maintClipped)
	mergedCtrl := mergeIntervals(ctrlRaw)
	mergedData := mergeIntervals(dataRaw)
	adjustedAll := subtractIntervals(mergedAll, mergedMaint)
	adjustedCtrl := subtractIntervals(mergedCtrl, mergedMaint)
	adjustedData := subtractIntervals(mergedData, mergedMaint)

	rawDown := totalIntervalMinutes(mergedAll)
	adjDown := totalIntervalMinutes(adjustedAll)
	ctrlDown := totalIntervalMinutes(adjustedCtrl)
	dataDown := totalIntervalMinutes(adjustedData)

	pct := func(down float64) float64 {
		v := ((winMin - down) / winMin) * 100.0
		if v < 0 {
			return 0
		}
		if v > 100 {
			return 100
		}
		return math.Round(v*10000) / 10000
	}

	remainingPct := 100.0
	if budgetMin > 0 {
		remainingPct = ((budgetMin - adjDown) / budgetMin) * 100.0
	}
	if remainingPct < 0 {
		remainingPct = 0
	} else if remainingPct > 100 {
		remainingPct = 100
	}

	// Normalize all burn rates against the canonical 30-day (720h) rolling error budget.
	burn := func(rate float64) float64 { return round2(rate / allowedErrPct) }
	b5m, b30m, b1h, b6h, b3d := burn(req.ErrorRate5mPct), burn(req.ErrorRate30mPct), burn(req.ErrorRate1hPct), burn(req.ErrorRate6hPct), burn(req.ErrorRate3dPct)

	burnAlert := "ok"
	switch {
	case b1h >= 14.4 && b5m >= 14.4:
		burnAlert = "critical"
	case b6h >= 6.0 && b30m >= 6.0:
		burnAlert = "warning"
	case b3d >= 1.0 && b6h >= 1.0:
		burnAlert = "ticket"
	}

	status := "COMPLIANT"
	switch {
	case req.CoveragePct < minValidCoveragePct:
		status = "INSUFFICIENT_DATA"
	case adjDown > budgetMin:
		status = "BREACHED"
	case remainingPct < 25.0 || burnAlert == "critical" || burnAlert == "warning":
		status = "AT_RISK"
	}

	mttd, mttr := computeMTTDMTTR(windows)
	p50, p95, p99 := computePercentiles(req.LatencySamplesMs)

	var burnDown []BurnDownPoint
	dayCursor := time.Date(ws.Year(), ws.Month(), ws.Day(), 0, 0, 0, 0, time.UTC)
	for i := 0; i < 366 && dayCursor.Before(we); i++ {
		dayEnd := dayCursor.Add(24 * time.Hour)
		if dayEnd.After(we) {
			dayEnd = we
		}
		cumAdj := 0.0
		for _, iv := range adjustedAll {
			if c, ok := clipInterval(iv, ws, dayEnd); ok {
				cumAdj += c.End.Sub(c.Start).Minutes()
			}
		}
		rem := 100.0
		if budgetMin > 0 {
			rem = ((budgetMin - cumAdj) / budgetMin) * 100.0
		}
		if rem < 0 {
			rem = 0
		} else if rem > 100 {
			rem = 100
		}
		burnDown = append(burnDown, BurnDownPoint{Day: dayCursor.Format("2006-01-02"), RemainingPct: round2(rem)})
		dayCursor = dayCursor.Add(24 * time.Hour)
	}

	rep := SLAv2Report{
		DocID:                req.DocID,
		WindowStart:          ws,
		WindowEnd:            we,
		WindowMinutes:        round2(winMin),
		TargetSLOPct:         req.TargetSLOPct,
		BudgetMinutes:        round2(budgetMin),
		Rolling30dBudgetMin:  round2(rollingBudgetMin),
		CoveragePct:          round2(req.CoveragePct),
		RawDowntimeMin:       round2(rawDown),
		AdjustedDowntimeMin:  round2(adjDown),
		RawUptimePct:         pct(rawDown),
		SLAAdjustedUptimePct: pct(adjDown),
		ControlPlaneUptime:   pct(ctrlDown),
		DataPlaneUptime:      pct(dataDown),
		RemainingBudgetPct:   round2(remainingPct),
		BurnRate1h:           b1h,
		BurnRate5m:           b5m,
		BurnRate6h:           b6h,
		BurnRate30m:          b30m,
		BurnRate3d:           b3d,
		BurnAlert:            burnAlert,
		Status:               status,
		MTTDMin:              mttd,
		MTTRMin:              mttr,
		P50Ms:                p50,
		P95Ms:                p95,
		P99Ms:                p99,
		BurnDown:             burnDown,
	}
	fp, err := ComputeReportFingerprint(rep)
	if err != nil {
		return SLAv2Report{}, err
	}
	rep.FingerprintSHA256 = fp
	return rep, nil
}
