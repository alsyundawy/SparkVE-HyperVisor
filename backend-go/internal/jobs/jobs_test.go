package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func waitForTerminal(t *testing.T, m *Manager, id string) Job {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		j, ok, err := m.Get(context.Background(), id)
		if err != nil {
			t.Fatalf("Get failed: %v", err)
		}
		if ok && j.Status.Terminal() {
			return j
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("job %s did not reach terminal state in time", id)
	return Job{}
}

func TestManagerLifecycleLogsProgressAndHook(t *testing.T) {
	var hookMu sync.Mutex
	var events []ProgressEvent
	m := NewManager(Config{
		MaxConcurrency: 2,
		MaxLogsPerJob:  3,
		OnProgress: func(ev ProgressEvent) {
			hookMu.Lock()
			events = append(events, ev)
			hookMu.Unlock()
		},
	})
	defer func() { _ = m.Shutdown(context.Background()) }()

	job, err := m.Submit(context.Background(), "backup:run", "admin", func(_ context.Context, r *Reporter) error {
		r.SetProgress(-10, "starting")
		r.Log("info", "line-1")
		r.Log("warn", "line-2")
		r.Log("info", "line-3")
		r.Log("error", "line-4")
		r.SetProgress(150, "finishing")
		r.SetResult(map[string]any{"bytes": 1024})
		return nil
	})
	if err != nil {
		t.Fatalf("Submit failed: %v", err)
	}
	if job.Status != StatusQueued || !strings.HasPrefix(job.ID, "job-") {
		t.Fatalf("unexpected initial job: %+v", job)
	}

	done := waitForTerminal(t, m, job.ID)
	if done.Status != StatusSucceeded || done.Progress != 100 {
		t.Fatalf("expected succeeded at 100%%, got %+v", done)
	}
	if len(done.Logs) != 3 || done.Logs[0].Message != "line-2" || done.Logs[2].Message != "line-4" {
		t.Fatalf("expected bounded log ring of last 3 entries, got %+v", done.Logs)
	}
	if done.Result["bytes"] != float64(1024) {
		t.Fatalf("unexpected result: %#v", done.Result)
	}
	if done.StartedAt == nil || done.FinishedAt == nil {
		t.Fatalf("expected timestamps populated: %+v", done)
	}

	hookMu.Lock()
	defer hookMu.Unlock()
	if len(events) < 3 || events[0].Kind != "queued" || events[len(events)-1].Kind != "completed" {
		t.Fatalf("unexpected progress events sequence: %d events", len(events))
	}
}

func TestManagerCancelTimeoutAndPanic(t *testing.T) {
	m := NewManager(Config{MaxConcurrency: 2, DefaultTimeout: 2 * time.Second})
	defer func() { _ = m.Shutdown(context.Background()) }()

	// Cancel running job.
	started := make(chan struct{})
	cancelJob, err := m.Submit(context.Background(), "migrate:vm", "op", func(ctx context.Context, _ *Reporter) error {
		close(started)
		<-ctx.Done()
		return ctx.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	<-started
	if err := m.Cancel(cancelJob.ID); err != nil {
		t.Fatalf("Cancel failed: %v", err)
	}
	if got := waitForTerminal(t, m, cancelJob.ID); got.Status != StatusCanceled {
		t.Fatalf("expected canceled status, got %+v", got)
	}
	if err := m.Cancel(cancelJob.ID); !errors.Is(err, ErrAlreadyFinished) {
		t.Fatalf("expected ErrAlreadyFinished, got %v", err)
	}
	if err := m.Cancel("missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}

	// Timeout job.
	toJob, err := m.SubmitWithTimeout(context.Background(), "slow:op", "op", 50*time.Millisecond, func(ctx context.Context, _ *Reporter) error {
		<-ctx.Done()
		return ctx.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := waitForTerminal(t, m, toJob.ID); got.Status != StatusTimedOut {
		t.Fatalf("expected timed_out status, got %+v", got)
	}

	// Panic recovery.
	panicJob, err := m.Submit(context.Background(), "panic:op", "op", func(_ context.Context, _ *Reporter) error {
		panic("boom")
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := waitForTerminal(t, m, panicJob.ID); got.Status != StatusFailed || !strings.Contains(got.Error, "boom") {
		t.Fatalf("expected failed panic capture, got %+v", got)
	}
}

func TestManagerConcurrencyCapQueueFullAndShutdown(t *testing.T) {
	var current, maxSeen atomic.Int32
	m := NewManager(Config{
		MaxConcurrency: 2,
		MaxQueue:       1,
		DefaultTimeout: 5 * time.Second,
	})
	release := make(chan struct{})
	var ids []string
	for i := range 3 {
		j, err := m.Submit(context.Background(), fmt.Sprintf("job-%d", i), "admin", func(_ context.Context, _ *Reporter) error {
			n := current.Add(1)
			for {
				prev := maxSeen.Load()
				if n <= prev || maxSeen.CompareAndSwap(prev, n) {
					break
				}
			}
			defer current.Add(-1)
			<-release
			return nil
		})
		if err != nil {
			t.Fatalf("submit %d failed: %v", i, err)
		}
		ids = append(ids, j.ID)
	}
	if _, err := m.Submit(context.Background(), "overflow", "admin", func(_ context.Context, _ *Reporter) error {
		return nil
	}); !errors.Is(err, ErrQueueFull) {
		t.Fatalf("expected ErrQueueFull, got %v", err)
	}

	close(release)
	if err := m.Shutdown(context.Background()); err != nil {
		t.Fatalf("Shutdown failed: %v", err)
	}
	if maxSeen.Load() > 2 {
		t.Fatalf("exceeded MaxConcurrency=2: observed %d", maxSeen.Load())
	}
	for _, id := range ids {
		j, ok, _ := m.Get(context.Background(), id)
		if !ok || j.Status != StatusSucceeded {
			t.Fatalf("expected job %s succeeded, got ok=%v job=%+v", id, ok, j)
		}
	}
	if _, err := m.Submit(context.Background(), "after-shutdown", "admin", func(_ context.Context, _ *Reporter) error {
		return nil
	}); !errors.Is(err, ErrShuttingDown) {
		t.Fatalf("expected ErrShuttingDown, got %v", err)
	}
}

func TestWriteAcceptedPayload(t *testing.T) {
	now := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	job := Job{ID: "job-abc123", Kind: "vma:import", Status: StatusQueued, Progress: 0, CreatedAt: now}
	rec := httptest.NewRecorder()
	if err := WriteAccepted(rec, job, "/api/jobs/"); err != nil {
		t.Fatalf("WriteAccepted failed: %v", err)
	}
	if rec.Code != http.StatusAccepted {
		t.Fatalf("expected 202, got %d", rec.Code)
	}
	if got := rec.Header().Get("Location"); got != "/api/jobs/job-abc123" {
		t.Fatalf("unexpected Location header: %q", got)
	}
	var payload AcceptedPayload
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode payload: %v", err)
	}
	if payload.JobID != "job-abc123" || payload.StreamURL != "/api/jobs/job-abc123/events" {
		t.Fatalf("unexpected accepted payload: %+v", payload)
	}
}

func TestMemoryStoreEviction(t *testing.T) {
	s := NewMemoryStore(2)
	for i := range 3 {
		_ = s.Save(context.Background(), Job{
			ID:     fmt.Sprintf("job-%d", i),
			Kind:   "test",
			Status: StatusSucceeded,
		})
	}
	list, err := s.List(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].ID != "job-2" || list[1].ID != "job-1" {
		t.Fatalf("unexpected eviction/order result: %+v", list)
	}
}
