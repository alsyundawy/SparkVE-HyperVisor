// Package analytics provides pure-Go, zero-synthetic-data capacity forecasting,
// multi-criteria placement scoring (TOPSIS), contention and evacuation simulation,
// deterministic root-cause correlation, VM/CT rightsizing, and showback aggregation.
package analytics

import (
	"math"
	"sort"
	"time"
)

const (
	// MinForecastSamples is the minimum number of valid finite samples required before
	// projecting saturation runway. Below this count, EstimateCapacityRunway reports
	// StatusInsufficientData with nil DaysToSaturation.
	MinForecastSamples = 24

	// DefaultSaturationPercent is the default utilization ceiling used for runway estimates.
	DefaultSaturationPercent = 85.0

	// DefaultEWMAAlpha is the default exponential smoothing factor in (0, 1].
	DefaultEWMAAlpha = 0.3

	// StatusInsufficientData indicates fewer than MinForecastSamples were provided.
	StatusInsufficientData = "insufficient_data"
	// StatusSaturated indicates the current smoothed value already meets the ceiling.
	StatusSaturated = "saturated"
	// StatusStableOrFalling indicates non-positive slope with no projected saturation.
	StatusStableOrFalling = "stable_or_falling"
	// StatusProjected indicates a finite projected saturation horizon.
	StatusProjected = "projected"

	// minMeaningfulSlopePerDay guards against floating-point noise producing absurd
	// multi-millennia projections on flat series.
	minMeaningfulSlopePerDay = 1e-9

	// maxProjectedDays caps ProjectedAt below time.Duration's ~292-year limit.
	maxProjectedDays = 36500.0
)

// SamplePoint represents a single observed telemetry measurement at Timestamp.
type SamplePoint struct {
	Timestamp time.Time `json:"timestamp"`
	Value     float64   `json:"value"`
}

// ForecastRequest configures linear regression + EWMA saturation runway estimation.
// When CapacityTotal is > 0, each sample Value is normalized to (Value / CapacityTotal) * 100.
// When CapacityTotal is 0, sample Values are treated directly as percentages (0..100).
type ForecastRequest struct {
	Metric              string        `json:"metric"`
	Samples             []SamplePoint `json:"samples"`
	SaturationThreshold float64       `json:"saturationThreshold,omitempty"`
	EWMAAlpha           float64       `json:"ewmaAlpha,omitempty"`
	CapacityTotal       float64       `json:"capacityTotal,omitempty"`
}

// ForecastResult summarizes observed runway statistics without fabricating missing data.
type ForecastResult struct {
	Metric              string     `json:"metric"`
	Status              string     `json:"status"`
	SampleCount         int        `json:"sampleCount"`
	FilteredInvalid     int        `json:"filteredInvalid"`
	CurrentValue        float64    `json:"currentValue"`
	EWMAValue           float64    `json:"ewmaValue"`
	SlopePerDay         float64    `json:"slopePerDay"`
	Intercept           float64    `json:"intercept"`
	RSquared            float64    `json:"rSquared"`
	SaturationThreshold float64    `json:"saturationThreshold"`
	DaysToSaturation    *float64   `json:"daysToSaturation,omitempty"`
	ProjectedAt         *time.Time `json:"projectedAt,omitempty"`
	Reason              string     `json:"reason,omitempty"`
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func clampFloat(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// EstimateCapacityRunway computes days until reaching SaturationThreshold (default 85%)
// using ordinary least-squares linear regression for trend slope and EWMA for smoothed
// current utilization. Fewer than MinForecastSamples valid finite observations return
// StatusInsufficientData with nil DaysToSaturation.
func EstimateCapacityRunway(req ForecastRequest) ForecastResult {
	threshold := req.SaturationThreshold
	if threshold == 0 {
		threshold = DefaultSaturationPercent
	}
	alpha := req.EWMAAlpha
	if alpha == 0 {
		alpha = DefaultEWMAAlpha
	}

	res := ForecastResult{
		Metric:              req.Metric,
		Status:              StatusInsufficientData,
		SaturationThreshold: threshold,
	}

	if !isFinite(threshold) || threshold < 0 || threshold > 100 {
		res.Reason = "invalid_saturation_threshold"
		return res
	}
	if !isFinite(alpha) || alpha <= 0 || alpha > 1 {
		res.Reason = "invalid_ewma_alpha"
		return res
	}
	if !isFinite(req.CapacityTotal) || req.CapacityTotal < 0 {
		res.Reason = "invalid_capacity_total"
		return res
	}

	valid := make([]SamplePoint, 0, len(req.Samples))
	for _, s := range req.Samples {
		if s.Timestamp.IsZero() || !isFinite(s.Value) {
			res.FilteredInvalid++
			continue
		}
		v := s.Value
		if req.CapacityTotal > 0 {
			v = (v / req.CapacityTotal) * 100.0
			if !isFinite(v) {
				res.FilteredInvalid++
				continue
			}
		}
		valid = append(valid, SamplePoint{Timestamp: s.Timestamp.UTC(), Value: v})
	}
	res.SampleCount = len(valid)
	if len(valid) < MinForecastSamples {
		res.Reason = "fewer_than_24_valid_samples"
		return res
	}

	sort.SliceStable(valid, func(i, j int) bool {
		return valid[i].Timestamp.Before(valid[j].Timestamp)
	})

	t0 := valid[0].Timestamp
	n := float64(len(valid))
	var sumX, sumY float64
	xs := make([]float64, len(valid))
	for i, s := range valid {
		x := s.Timestamp.Sub(t0).Hours() / 24.0
		xs[i] = x
		sumX += x
		sumY += s.Value
	}
	meanX := sumX / n
	meanY := sumY / n

	var sxx, sxy, syy float64
	for i, s := range valid {
		dx := xs[i] - meanX
		dy := s.Value - meanY
		sxx += dx * dx
		sxy += dx * dy
		syy += dy * dy
	}
	if !isFinite(sxx) || !isFinite(sxy) || !isFinite(syy) || sxx <= 0 {
		res.Reason = "degenerate_time_span"
		return res
	}

	slope := sxy / sxx
	intercept := meanY - slope*meanX
	if !isFinite(slope) || !isFinite(intercept) {
		res.Reason = "non_finite_regression"
		return res
	}

	var r2 float64
	if syy > 0 {
		r2 = clampFloat((sxy*sxy)/(sxx*syy), 0, 1)
		if !isFinite(r2) {
			r2 = 0
		}
	}

	ewma := valid[0].Value
	for i := 1; i < len(valid); i++ {
		ewma = alpha*valid[i].Value + (1.0-alpha)*ewma
	}
	last := valid[len(valid)-1]
	res.CurrentValue = last.Value
	res.EWMAValue = ewma
	res.SlopePerDay = slope
	res.Intercept = intercept
	res.RSquared = r2

	if last.Value >= threshold {
		zero := 0.0
		projected := last.Timestamp
		res.Status = StatusSaturated
		res.DaysToSaturation = &zero
		res.ProjectedAt = &projected
		return res
	}

	if slope <= minMeaningfulSlopePerDay {
		res.Status = StatusStableOrFalling
		res.Reason = "non_increasing_trend"
		return res
	}

	remaining := threshold - ewma
	if remaining <= 0 {
		zero := 0.0
		projected := last.Timestamp
		res.Status = StatusProjected
		res.DaysToSaturation = &zero
		res.ProjectedAt = &projected
		return res
	}

	days := remaining / slope
	if !isFinite(days) || days < 0 {
		res.Status = StatusStableOrFalling
		res.Reason = "non_finite_projection"
		return res
	}

	res.Status = StatusProjected
	res.DaysToSaturation = &days
	if days <= maxProjectedDays {
		projected := last.Timestamp.Add(time.Duration(days * 24.0 * float64(time.Hour)))
		res.ProjectedAt = &projected
	}
	return res
}
