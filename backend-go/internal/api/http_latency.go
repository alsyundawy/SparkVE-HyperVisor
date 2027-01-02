// Package api — bounded per-route HTTP latency histogram tracker keyed by route template.
package api

import (
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/sparkve/sparkved/internal/metrics"
)

const (
	// DefaultMaxLatencyRoutes caps distinct route templates tracked in memory.
	DefaultMaxLatencyRoutes = 128
	// DefaultLatencySampleCap caps retained latency samples per route template.
	DefaultLatencySampleCap = 256
	overflowRouteLabel      = "_other"
	maxRouteLabelLen        = 160
	slaWindowMinutes        = 4320  // 3 days of 1-minute buckets
	slaAllowedErrRatio      = 0.001 // 99.9% SLO error budget (0.1%)
)

type slaMinuteBucket struct {
	minute    int64
	total     uint64
	status5xx uint64
}

// RouteLatencyStats summarizes request count, status classes, and latency percentiles for one route template.
type RouteLatencyStats struct {
	Route     string  `json:"route"`
	Count     uint64  `json:"count"`
	Status2xx uint64  `json:"status2xx"`
	Status4xx uint64  `json:"status4xx"`
	Status5xx uint64  `json:"status5xx"`
	P50Ms     float64 `json:"p50Ms"`
	P95Ms     float64 `json:"p95Ms"`
	P99Ms     float64 `json:"p99Ms"`
}

type routeLatencyBucket struct {
	count     uint64
	status2xx uint64
	status4xx uint64
	status5xx uint64
	samples   []float64
	next      int
	filled    bool
}

// HTTPLatencyTracker tracks bounded per-route latency rings without raw-ID cardinality blowup.
type HTTPLatencyTracker struct {
	mu        sync.RWMutex
	maxRoutes int
	sampleCap int
	routes    map[string]*routeLatencyBucket
	slaRing   [slaWindowMinutes]slaMinuteBucket
}

// NewHTTPLatencyTracker constructs a thread-safe bounded latency ring tracker.
func NewHTTPLatencyTracker(maxRoutes, sampleCap int) *HTTPLatencyTracker {
	if maxRoutes <= 0 {
		maxRoutes = DefaultMaxLatencyRoutes
	}
	if sampleCap <= 0 {
		sampleCap = DefaultLatencySampleCap
	}
	return &HTTPLatencyTracker{
		maxRoutes: maxRoutes,
		sampleCap: sampleCap,
		routes:    make(map[string]*routeLatencyBucket),
	}
}

func normalizeLatencyRoute(route string) string {
	cleaned := strings.TrimSpace(route)
	if cleaned == "" || len(cleaned) > maxRouteLabelLen {
		return overflowRouteLabel
	}
	return cleaned
}

// Record adds a single HTTP request observation under its route template (or "_other" on overflow).
func (t *HTTPLatencyTracker) Record(route string, status int, dur time.Duration) {
	t.RecordAt(route, status, dur, time.Now().UTC())
}

// RecordAt adds a single HTTP request observation attributed to now's UTC minute bucket.
func (t *HTTPLatencyTracker) RecordAt(route string, status int, dur time.Duration, now time.Time) {
	if t == nil {
		return
	}
	key := normalizeLatencyRoute(route)
	ms := float64(dur) / float64(time.Millisecond)
	if ms < 0 || math.IsNaN(ms) || math.IsInf(ms, 0) {
		ms = 0
	}

	t.mu.Lock()
	defer t.mu.Unlock()
	b, exists := t.routes[key]
	if !exists {
		_, hasOther := t.routes[overflowRouteLabel]
		reserveForOther := key != overflowRouteLabel && !hasOther && t.maxRoutes > 1 && len(t.routes) >= t.maxRoutes-1
		if len(t.routes) >= t.maxRoutes || reserveForOther {
			key = overflowRouteLabel
			b, exists = t.routes[key]
		}
		if !exists {
			b = &routeLatencyBucket{
				samples: make([]float64, t.sampleCap),
			}
			t.routes[key] = b
		}
	}

	b.count++
	switch {
	case status >= 200 && status < 300:
		b.status2xx++
	case status >= 400 && status < 500:
		b.status4xx++
	case status >= 500 && status < 600:
		b.status5xx++
	}
	b.samples[b.next] = ms
	b.next++
	if b.next >= t.sampleCap {
		b.next = 0
		b.filled = true
	}

	if minuteIdx := now.UTC().Unix() / 60; minuteIdx >= 0 {
		slot := &t.slaRing[minuteIdx%slaWindowMinutes]
		if slot.minute != minuteIdx {
			slot.minute = minuteIdx
			slot.total = 0
			slot.status5xx = 0
		}
		slot.total++
		if status >= 500 && status < 600 {
			slot.status5xx++
		}
	}
}

// ControlPlaneSLASnapshot computes rolling control-plane SLA error budget and burn rates
// from real observed HTTP status codes (99.9% SLO). Returns nil when zero samples exist.
func (t *HTTPLatencyTracker) ControlPlaneSLASnapshot(now time.Time) *metrics.SLAMetrics {
	if t == nil {
		return nil
	}
	curMin := now.UTC().Unix() / 60
	if curMin < 0 {
		return nil
	}
	var tot5m, err5m uint64
	var tot30m, err30m uint64
	var tot1h, err1h uint64
	var tot6h, err6h uint64
	var tot3d, err3d uint64

	t.mu.RLock()
	for i := range t.slaRing {
		b := t.slaRing[i]
		if b.total == 0 || b.minute > curMin {
			continue
		}
		ageMin := curMin - b.minute
		if ageMin >= slaWindowMinutes {
			continue
		}
		tot3d += b.total
		err3d += b.status5xx
		if ageMin < 360 {
			tot6h += b.total
			err6h += b.status5xx
		}
		if ageMin < 60 {
			tot1h += b.total
			err1h += b.status5xx
		}
		if ageMin < 30 {
			tot30m += b.total
			err30m += b.status5xx
		}
		if ageMin < 5 {
			tot5m += b.total
			err5m += b.status5xx
		}
	}
	t.mu.RUnlock()

	if tot3d == 0 {
		return nil
	}
	errRatio := float64(err3d) / float64(tot3d)
	remRatio := math.Max(0, math.Min(1, 1.0-(errRatio/slaAllowedErrRatio)))
	burnPtr := func(tot, errs uint64) *float64 {
		if tot == 0 {
			return nil
		}
		v := (float64(errs) / float64(tot)) / slaAllowedErrRatio
		return &v
	}
	return &metrics.SLAMetrics{
		Plane:                     "control",
		ErrorBudgetRemainingRatio: remRatio,
		BurnRate5m:                burnPtr(tot5m, err5m),
		BurnRate30m:               burnPtr(tot30m, err30m),
		BurnRate1h:                burnPtr(tot1h, err1h),
		BurnRate6h:                burnPtr(tot6h, err6h),
		BurnRate3d:                burnPtr(tot3d, err3d),
	}
}

func percentileMs(sorted []float64, p float64) float64 {
	n := len(sorted)
	if n == 0 {
		return 0
	}
	idx := int(math.Ceil(p*float64(n))) - 1
	if idx < 0 {
		idx = 0
	} else if idx >= n {
		idx = n - 1
	}
	return math.Round(sorted[idx]*1000) / 1000
}

// Snapshot returns a sorted point-in-time summary for every tracked route template.
func (t *HTTPLatencyTracker) Snapshot() []RouteLatencyStats {
	if t == nil {
		return []RouteLatencyStats{}
	}
	type rawSnapshot struct {
		stats   RouteLatencyStats
		samples []float64
	}
	t.mu.RLock()
	items := make([]rawSnapshot, 0, len(t.routes))
	for route, b := range t.routes {
		var copied []float64
		if b.filled {
			copied = make([]float64, len(b.samples))
			copy(copied, b.samples)
		} else if b.next > 0 {
			copied = make([]float64, b.next)
			copy(copied, b.samples[:b.next])
		}
		items = append(items, rawSnapshot{
			stats: RouteLatencyStats{
				Route:     route,
				Count:     b.count,
				Status2xx: b.status2xx,
				Status4xx: b.status4xx,
				Status5xx: b.status5xx,
			},
			samples: copied,
		})
	}
	t.mu.RUnlock()

	out := make([]RouteLatencyStats, 0, len(items))
	for _, item := range items {
		sort.Float64s(item.samples)
		item.stats.P50Ms = percentileMs(item.samples, 0.50)
		item.stats.P95Ms = percentileMs(item.samples, 0.95)
		item.stats.P99Ms = percentileMs(item.samples, 0.99)
		out = append(out, item.stats)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Route < out[j].Route
	})
	return out
}

// HTTPLatencyTracker returns the HTTPLatencyTracker attached to s, if any.
func (s *Store) HTTPLatencyTracker() *HTTPLatencyTracker {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.httpLatency
}
