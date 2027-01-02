package chaos

import (
	"context"
	"errors"
	"math"
	"sync/atomic"
	"testing"
	"time"
)

func TestRunSoakCheckValidation(t *testing.T) {
	noop := func(context.Context) error { return nil }
	ctx := context.Background()

	cases := []struct {
		name string
		cfg  SoakConfig
		fn   func(context.Context) error
	}{
		{"nil fn", SoakConfig{Name: "a", Concurrency: 1, Iterations: 1}, nil},
		{"empty name", SoakConfig{Concurrency: 1, Iterations: 1}, noop},
		{"zero concurrency", SoakConfig{Name: "a", Concurrency: 0, Iterations: 1}, noop},
		{"excess concurrency", SoakConfig{Name: "a", Concurrency: MaxSoakConcurrency + 1, Iterations: 1}, noop},
		{"no duration or iter", SoakConfig{Name: "a", Concurrency: 1}, noop},
		{"excess duration", SoakConfig{Name: "a", Concurrency: 1, Duration: MaxSoakDuration + time.Second}, noop},
		{"excess iterations", SoakConfig{Name: "a", Concurrency: 1, Iterations: MaxSoakIterations + 1}, noop},
		{"nan error rate", SoakConfig{Name: "a", Concurrency: 1, Iterations: 1, MaxErrorRatePct: math.NaN()}, noop},
		{"excess samples", SoakConfig{Name: "a", Concurrency: 1, Iterations: 1, MaxSamples: MaxSoakSamples + 1}, noop},
		{"negative timeout", SoakConfig{Name: "a", Concurrency: 1, Iterations: 1, PerCallTimeout: -time.Millisecond}, noop},
	}
	for _, tc := range cases {
		if _, err := RunSoakCheck(ctx, tc.cfg, tc.fn); err == nil {
			t.Fatalf("case %q expected validation error", tc.name)
		}
	}
}

func TestRunSoakCheckIterationsAndSampleBound(t *testing.T) {
	var calls atomic.Int64
	rep, err := RunSoakCheck(context.Background(), SoakConfig{
		Name:        "bounded-iter",
		Concurrency: 4,
		Iterations:  100,
		MaxSamples:  16,
	}, func(context.Context) error {
		calls.Add(1)
		return nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !rep.Passed || rep.TotalCalls != 100 || calls.Load() != 100 || rep.SamplesRetained != 16 {
		t.Fatalf("unexpected soak report: %+v", rep)
	}
	if rep.MinLatency > rep.P50Latency || rep.P50Latency > rep.P95Latency || rep.P95Latency > rep.P99Latency || rep.P99Latency > rep.MaxLatency {
		t.Fatalf("latency percentiles not monotonic: %+v", rep)
	}
}

func TestRunSoakCheckErrorsPanicAndDuration(t *testing.T) {
	var n atomic.Int64
	rep, err := RunSoakCheck(context.Background(), SoakConfig{
		Name:            "err-and-panic",
		Concurrency:     2,
		Iterations:      10,
		MaxErrorRatePct: 10,
	}, func(context.Context) error {
		idx := n.Add(1)
		if idx == 3 {
			return errors.New("synthetic failure")
		}
		if idx == 7 {
			panic("boom")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rep.Passed || rep.ErrorCalls != 2 || rep.SuccessCalls != 8 || rep.FirstError == "" {
		t.Fatalf("expected failed report with 2 errors, got %+v", rep)
	}

	durRep, err := RunSoakCheck(context.Background(), SoakConfig{
		Name:        "duration-bound",
		Concurrency: 2,
		Duration:    25 * time.Millisecond,
	}, func(context.Context) error {
		time.Sleep(2 * time.Millisecond)
		return nil
	})
	if err != nil || !durRep.Passed || durRep.Canceled || durRep.TotalCalls == 0 {
		t.Fatalf("unexpected duration report: %+v err=%v", durRep, err)
	}
}

func TestRunSoakCheckContextCancellationAndHeapDelta(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	rep, err := RunSoakCheck(ctx, SoakConfig{
		Name:        "canceled",
		Concurrency: 2,
		Iterations:  10,
	}, func(context.Context) error {
		return nil
	})
	if err != nil || rep.Passed || !rep.Canceled || rep.TotalCalls != 0 {
		t.Fatalf("expected canceled empty report, got %+v err=%v", rep, err)
	}

	if d := signedHeapDelta(100, 50); d != -50 {
		t.Fatalf("expected -50 heap delta, got %d", d)
	}
	if d := signedHeapDelta(0, math.MaxUint64); d != math.MaxInt64 {
		t.Fatalf("expected clamped MaxInt64 delta, got %d", d)
	}
}
