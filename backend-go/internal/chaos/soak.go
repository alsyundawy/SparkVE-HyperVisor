// Package chaos provides bounded fault-injection and concurrent soak harnesses.
package chaos

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"runtime"
	"sort"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// MaxSoakConcurrency caps concurrent soak worker goroutines.
	MaxSoakConcurrency = 128
	// MaxSoakDuration caps the maximum wall-clock duration for a soak execution.
	MaxSoakDuration = 5 * time.Minute
	// MaxSoakIterations caps total iterations executed across workers.
	MaxSoakIterations = 1_000_000
	// DefaultSoakSamples is the default latency ring sample count.
	DefaultSoakSamples = 4096
	// MaxSoakSamples caps the retained latency sample slice size.
	MaxSoakSamples  = 16384
	maxErrorTextLen = 256
)

// SoakConfig configures a bounded concurrent load/soak harness execution.
type SoakConfig struct {
	Name              string        `json:"name"`
	Concurrency       int           `json:"concurrency"`
	Duration          time.Duration `json:"duration,omitempty"`
	Iterations        int           `json:"iterations,omitempty"`
	PerCallTimeout    time.Duration `json:"perCallTimeout,omitempty"`
	MaxErrorRatePct   float64       `json:"maxErrorRatePct,omitempty"`
	MaxP99Latency     time.Duration `json:"maxP99Latency,omitempty"`
	MaxHeapDeltaBytes int64         `json:"maxHeapDeltaBytes,omitempty"`
	MaxSamples        int           `json:"maxSamples,omitempty"`
}

// SoakReport captures empirical latency, error, throughput, goroutine, and heap metrics.
type SoakReport struct {
	Name                string        `json:"name"`
	StartedAt           time.Time     `json:"startedAt"`
	FinishedAt          time.Time     `json:"finishedAt"`
	Elapsed             time.Duration `json:"elapsed"`
	Concurrency         int           `json:"concurrency"`
	TotalCalls          int64         `json:"totalCalls"`
	SuccessCalls        int64         `json:"successCalls"`
	ErrorCalls          int64         `json:"errorCalls"`
	ErrorRatePct        float64       `json:"errorRatePct"`
	ThroughputRPS       float64       `json:"throughputRps"`
	MinLatency          time.Duration `json:"minLatency"`
	AvgLatency          time.Duration `json:"avgLatency"`
	P50Latency          time.Duration `json:"p50Latency"`
	P95Latency          time.Duration `json:"p95Latency"`
	P99Latency          time.Duration `json:"p99Latency"`
	MaxLatency          time.Duration `json:"maxLatency"`
	SamplesRetained     int           `json:"samplesRetained"`
	HeapAllocStartBytes uint64        `json:"heapAllocStartBytes"`
	HeapAllocEndBytes   uint64        `json:"heapAllocEndBytes"`
	HeapDeltaBytes      int64         `json:"heapDeltaBytes"`
	GoroutinesStart     int           `json:"goroutinesStart"`
	GoroutinesEnd       int           `json:"goroutinesEnd"`
	FirstError          string        `json:"firstError,omitempty"`
	Canceled            bool          `json:"canceled,omitempty"`
	Passed              bool          `json:"passed"`
	FailureReasons      []string      `json:"failureReasons,omitempty"`
}

type boundedLatencyRecorder struct {
	mu      sync.Mutex
	maxCap  int
	samples []time.Duration
	rng     *rand.Rand
	count   int64
	sumNs   int64
	minDur  time.Duration
	maxDur  time.Duration
}

func newBoundedLatencyRecorder(maxSamples int) *boundedLatencyRecorder {
	return &boundedLatencyRecorder{
		maxCap:  maxSamples,
		samples: make([]time.Duration, 0, min(maxSamples, 256)),
		// Fixed seed keeps percentile reservoir sampling deterministic across runs (not security-sensitive).
		// #nosec G404 -- non-cryptographic PRNG for deterministic Algorithm R reservoir sampling.
		rng: rand.New(rand.NewPCG(0x53706172, 0x6b564531)),
	}
}

func (r *boundedLatencyRecorder) record(d time.Duration) {
	if d < 0 {
		d = 0
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.count++
	r.sumNs += d.Nanoseconds()
	if r.count == 1 || d < r.minDur {
		r.minDur = d
	}
	if r.count == 1 || d > r.maxDur {
		r.maxDur = d
	}
	if len(r.samples) < r.maxCap {
		r.samples = append(r.samples, d)
		return
	}
	// Vitter's Algorithm R keeps sample memory bounded at maxCap without bias.
	j := r.rng.Int64N(r.count)
	if j < int64(len(r.samples)) {
		r.samples[j] = d
	}
}

func percentileDuration(sorted []time.Duration, p float64) time.Duration {
	if len(sorted) == 0 {
		return 0
	}
	idx := int(math.Ceil(p*float64(len(sorted)))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	return sorted[idx]
}

func signedHeapDelta(start, end uint64) int64 {
	if end >= start {
		diff := end - start
		if diff > math.MaxInt64 {
			return math.MaxInt64
		}
		return int64(diff)
	}
	diff := start - end
	if diff > math.MaxInt64 {
		return math.MinInt64
	}
	return -int64(diff)
}

func truncateText(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen]
}

func invokeSafe(ctx context.Context, fn func(context.Context) error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	return fn(ctx)
}

func validateSoakConfig(ctx context.Context, cfg SoakConfig, fn func(context.Context) error) (int, error) {
	if ctx == nil {
		return 0, errors.New("context is required")
	}
	if fn == nil {
		return 0, errors.New("soak function is required")
	}
	if cfg.Name == "" {
		return 0, errors.New("soak check name is required")
	}
	if cfg.Concurrency <= 0 || cfg.Concurrency > MaxSoakConcurrency {
		return 0, fmt.Errorf("concurrency must be in [1, %d]", MaxSoakConcurrency)
	}
	if cfg.Duration < 0 || cfg.Duration > MaxSoakDuration {
		return 0, fmt.Errorf("duration must be in [0, %s]", MaxSoakDuration)
	}
	if cfg.Iterations < 0 || cfg.Iterations > MaxSoakIterations {
		return 0, fmt.Errorf("iterations must be in [0, %d]", MaxSoakIterations)
	}
	if cfg.Duration == 0 && cfg.Iterations == 0 {
		return 0, errors.New("at least one of duration or iterations is required")
	}
	if cfg.PerCallTimeout < 0 {
		return 0, errors.New("perCallTimeout cannot be negative")
	}
	if math.IsNaN(cfg.MaxErrorRatePct) || math.IsInf(cfg.MaxErrorRatePct, 0) || cfg.MaxErrorRatePct < 0 || cfg.MaxErrorRatePct > 100 {
		return 0, errors.New("maxErrorRatePct must be finite and in [0, 100]")
	}
	if cfg.MaxP99Latency < 0 {
		return 0, errors.New("maxP99Latency cannot be negative")
	}
	if cfg.MaxHeapDeltaBytes < 0 {
		return 0, errors.New("maxHeapDeltaBytes cannot be negative")
	}
	maxSamples := cfg.MaxSamples
	if maxSamples == 0 {
		maxSamples = DefaultSoakSamples
	}
	if maxSamples < 0 || maxSamples > MaxSoakSamples {
		return 0, fmt.Errorf("maxSamples must be in [1, %d]", MaxSoakSamples)
	}
	return maxSamples, nil
}

// RunSoakCheck executes fn concurrently under strict concurrency, duration/iteration,
// and latency-sample memory bounds, returning empirical latency, error, goroutine,
// and heap statistics without fabricating any measurements.
func RunSoakCheck(ctx context.Context, cfg SoakConfig, fn func(context.Context) error) (SoakReport, error) {
	maxSamples, err := validateSoakConfig(ctx, cfg, fn)
	if err != nil {
		return SoakReport{}, err
	}

	runCtx := ctx
	var cancelRun context.CancelFunc
	if cfg.Duration > 0 {
		runCtx, cancelRun = context.WithTimeout(ctx, cfg.Duration)
		defer cancelRun()
	}

	if cfg.MaxHeapDeltaBytes > 0 {
		runtime.GC()
	}
	var startMem runtime.MemStats
	runtime.ReadMemStats(&startMem)
	startGoroutines := runtime.NumGoroutine()
	startedAt := time.Now().UTC()
	startMono := time.Now()

	rec := newBoundedLatencyRecorder(maxSamples)
	var (
		claimed    atomic.Int64
		totalCalls atomic.Int64
		okCalls    atomic.Int64
		errCalls   atomic.Int64
		firstErrMu sync.Mutex
		firstErr   string
		wg         sync.WaitGroup
	)

	worker := func() {
		defer wg.Done()
		for {
			if runCtx.Err() != nil {
				return
			}
			if cfg.Iterations > 0 {
				if claimed.Add(1) > int64(cfg.Iterations) {
					return
				}
			}
			callCtx := runCtx
			var callCancel context.CancelFunc
			if cfg.PerCallTimeout > 0 {
				callCtx, callCancel = context.WithTimeout(runCtx, cfg.PerCallTimeout)
			}
			t0 := time.Now()
			callErr := invokeSafe(callCtx, fn)
			elapsed := time.Since(t0)
			if callCancel != nil {
				callCancel()
			}
			rec.record(elapsed)
			totalCalls.Add(1)
			if callErr != nil {
				errCalls.Add(1)
				firstErrMu.Lock()
				if firstErr == "" {
					firstErr = truncateText(callErr.Error(), maxErrorTextLen)
				}
				firstErrMu.Unlock()
			} else {
				okCalls.Add(1)
			}
		}
	}

	wg.Add(cfg.Concurrency)
	for range cfg.Concurrency {
		go worker()
	}
	wg.Wait()

	elapsed := time.Since(startMono)
	finishedAt := time.Now().UTC()
	if cfg.MaxHeapDeltaBytes > 0 {
		runtime.GC()
	}
	var endMem runtime.MemStats
	runtime.ReadMemStats(&endMem)
	endGoroutines := runtime.NumGoroutine()

	total := totalCalls.Load()
	errs := errCalls.Load()
	oks := okCalls.Load()
	canceled := ctx.Err() != nil

	var errRate float64
	if total > 0 {
		errRate = (float64(errs) / float64(total)) * 100.0
	}
	var rps float64
	if elapsed > 0 {
		v := float64(total) / elapsed.Seconds()
		if !math.IsNaN(v) && !math.IsInf(v, 0) {
			rps = v
		}
	}

	rec.mu.Lock()
	samples := make([]time.Duration, len(rec.samples))
	copy(samples, rec.samples)
	count := rec.count
	sumNs := rec.sumNs
	minLat := rec.minDur
	maxLat := rec.maxDur
	rec.mu.Unlock()

	sort.Slice(samples, func(i, j int) bool { return samples[i] < samples[j] })
	var avgLat time.Duration
	if count > 0 {
		avgLat = time.Duration(sumNs / count)
	}
	heapDelta := signedHeapDelta(startMem.HeapAlloc, endMem.HeapAlloc)

	report := SoakReport{
		Name:                cfg.Name,
		StartedAt:           startedAt,
		FinishedAt:          finishedAt,
		Elapsed:             elapsed,
		Concurrency:         cfg.Concurrency,
		TotalCalls:          total,
		SuccessCalls:        oks,
		ErrorCalls:          errs,
		ErrorRatePct:        errRate,
		ThroughputRPS:       rps,
		MinLatency:          minLat,
		AvgLatency:          avgLat,
		P50Latency:          percentileDuration(samples, 0.50),
		P95Latency:          percentileDuration(samples, 0.95),
		P99Latency:          percentileDuration(samples, 0.99),
		MaxLatency:          maxLat,
		SamplesRetained:     len(samples),
		HeapAllocStartBytes: startMem.HeapAlloc,
		HeapAllocEndBytes:   endMem.HeapAlloc,
		HeapDeltaBytes:      heapDelta,
		GoroutinesStart:     startGoroutines,
		GoroutinesEnd:       endGoroutines,
		FirstError:          firstErr,
		Canceled:            canceled,
	}

	reasons := make([]string, 0)
	if canceled {
		reasons = append(reasons, "context canceled before completion")
	}
	if total == 0 {
		reasons = append(reasons, "zero calls executed")
	}
	if errRate > cfg.MaxErrorRatePct {
		reasons = append(reasons, fmt.Sprintf("error rate %.2f%% exceeds limit %.2f%%", errRate, cfg.MaxErrorRatePct))
	}
	if cfg.MaxP99Latency > 0 && report.P99Latency > cfg.MaxP99Latency {
		reasons = append(reasons, fmt.Sprintf("p99 latency %s exceeds limit %s", report.P99Latency, cfg.MaxP99Latency))
	}
	if cfg.MaxHeapDeltaBytes > 0 && report.HeapDeltaBytes > cfg.MaxHeapDeltaBytes {
		reasons = append(reasons, fmt.Sprintf("heap delta %d bytes exceeds limit %d bytes", report.HeapDeltaBytes, cfg.MaxHeapDeltaBytes))
	}
	report.FailureReasons = reasons
	report.Passed = len(reasons) == 0
	return report, nil
}
