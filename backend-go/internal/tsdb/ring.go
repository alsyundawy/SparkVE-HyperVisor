// Package tsdb stores bounded, real host telemetry history across 1h, 24h, 7d, and 30d windows.
// Zero points are fabricated: queries return strictly observed samples.
package tsdb

import (
	"sync"
	"time"
)

// Sample represents one real observed utilization reading or downsampled bucket summary.
// cpuPct, memoryPct, netRxMbps, and netTxMbps hold the true arithmetic mean across the bucket;
// count, min, and max fields preserve observed spikes and troughs without EMA bias.
type Sample struct {
	Timestamp    time.Time `json:"timestamp"`
	CPUPct       float64   `json:"cpuPct"`
	MemoryPct    float64   `json:"memoryPct"`
	NetRxMbps    float64   `json:"netRxMbps"`
	NetTxMbps    float64   `json:"netTxMbps"`
	Count        int       `json:"count,omitempty"`
	CPUMinPct    float64   `json:"cpuMinPct"`
	CPUMaxPct    float64   `json:"cpuMaxPct"`
	MemoryMinPct float64   `json:"memoryMinPct"`
	MemoryMaxPct float64   `json:"memoryMaxPct"`
	NetRxMinMbps float64   `json:"netRxMinMbps"`
	NetRxMaxMbps float64   `json:"netRxMaxMbps"`
	NetTxMinMbps float64   `json:"netTxMinMbps"`
	NetTxMaxMbps float64   `json:"netTxMaxMbps"`
}

type metricAcc struct {
	sum float64
	min float64
	max float64
}

func newMetricAcc(v float64) metricAcc {
	return metricAcc{sum: v, min: v, max: v}
}

func (a *metricAcc) add(v float64) {
	a.sum += v
	if v < a.min {
		a.min = v
	}
	if v > a.max {
		a.max = v
	}
}

type bucketSlot struct {
	ts    time.Time
	count int
	cpu   metricAcc
	mem   metricAcc
	rx    metricAcc
	tx    metricAcc
}

func (sl bucketSlot) toSample() Sample {
	n := float64(sl.count)
	return Sample{
		Timestamp:    sl.ts,
		CPUPct:       sl.cpu.sum / n,
		MemoryPct:    sl.mem.sum / n,
		NetRxMbps:    sl.rx.sum / n,
		NetTxMbps:    sl.tx.sum / n,
		Count:        sl.count,
		CPUMinPct:    sl.cpu.min,
		CPUMaxPct:    sl.cpu.max,
		MemoryMinPct: sl.mem.min,
		MemoryMaxPct: sl.mem.max,
		NetRxMinMbps: sl.rx.min,
		NetRxMaxMbps: sl.rx.max,
		NetTxMinMbps: sl.tx.min,
		NetTxMaxMbps: sl.tx.max,
	}
}

type bucket struct {
	interval time.Duration
	maxPts   int
	slots    []bucketSlot
}

func (b *bucket) record(s Sample) {
	if len(b.slots) == 0 || s.Timestamp.Sub(b.slots[len(b.slots)-1].ts) >= b.interval {
		b.slots = append(b.slots, bucketSlot{
			ts:    s.Timestamp,
			count: 1,
			cpu:   newMetricAcc(s.CPUPct),
			mem:   newMetricAcc(s.MemoryPct),
			rx:    newMetricAcc(s.NetRxMbps),
			tx:    newMetricAcc(s.NetTxMbps),
		})
		if len(b.slots) > b.maxPts {
			copy(b.slots, b.slots[len(b.slots)-b.maxPts:])
			b.slots = b.slots[:b.maxPts]
		}
		return
	}
	last := &b.slots[len(b.slots)-1]
	last.count++
	last.cpu.add(s.CPUPct)
	last.mem.add(s.MemoryPct)
	last.rx.add(s.NetRxMbps)
	last.tx.add(s.NetTxMbps)
}

// RingStore maintains thread-safe downsampled windows for 1h, 24h, 7d, and 30d.
type RingStore struct {
	mu      sync.RWMutex
	windows map[string]*bucket
}

// NewRingStore creates an empty bounded historical telemetry store.
func NewRingStore() *RingStore {
	return &RingStore{
		windows: map[string]*bucket{
			"1h":  {interval: 30 * time.Second, maxPts: 120, slots: make([]bucketSlot, 0, 120)},
			"24h": {interval: 5 * time.Minute, maxPts: 288, slots: make([]bucketSlot, 0, 288)},
			"7d":  {interval: 30 * time.Minute, maxPts: 336, slots: make([]bucketSlot, 0, 336)},
			"30d": {interval: 2 * time.Hour, maxPts: 360, slots: make([]bucketSlot, 0, 360)},
		},
	}
}

// Record appends a real observed sample across all retention windows.
func (r *RingStore) Record(s Sample) {
	if s.Timestamp.IsZero() {
		s.Timestamp = time.Now().UTC()
	} else {
		s.Timestamp = s.Timestamp.UTC()
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, b := range r.windows {
		b.record(s)
	}
}

// Query returns a copy of observed samples for window ("1h", "24h", "7d", or "30d").
func (r *RingStore) Query(window string) ([]Sample, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	b, ok := r.windows[window]
	if !ok {
		return nil, false
	}
	out := make([]Sample, len(b.slots))
	for i, sl := range b.slots {
		out[i] = sl.toSample()
	}
	return out, true
}
