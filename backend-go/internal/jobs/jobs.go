// Package jobs provides a bounded, race-free async job execution engine with
// pluggable persistence, cancellation, timeouts, structured log rings, HTTP 202
// accepted payload helpers, and SSE-friendly progress callbacks.
package jobs

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Status represents the lifecycle state of an async job.
type Status string

const (
	// StatusQueued indicates the job is accepted and awaiting a worker slot.
	StatusQueued Status = "queued"
	// StatusRunning indicates a worker is actively executing the job.
	StatusRunning Status = "running"
	// StatusSucceeded indicates the job completed with nil error.
	StatusSucceeded Status = "succeeded"
	// StatusFailed indicates the job returned an error or panicked.
	StatusFailed Status = "failed"
	// StatusCanceled indicates the job was canceled before finishing.
	StatusCanceled Status = "canceled"
	// StatusTimedOut indicates the job exceeded its execution deadline.
	StatusTimedOut Status = "timed_out"
)

// Terminal reports whether s is a final, non-transitioning job state.
func (s Status) Terminal() bool {
	switch s {
	case StatusSucceeded, StatusFailed, StatusCanceled, StatusTimedOut:
		return true
	default:
		return false
	}
}

const (
	defaultConcurrency = 4
	defaultMaxQueue    = 64
	defaultTimeout     = 5 * time.Minute
	defaultMaxLogs     = 128
	maxLogMessageBytes = 2048
	saveTimeout        = 5 * time.Second
)

var (
	// ErrShuttingDown is returned when submitting work after Shutdown has begun.
	ErrShuttingDown = errors.New("jobs: manager is shutting down")
	// ErrQueueFull is returned when active + queued jobs reach the configured cap.
	ErrQueueFull = errors.New("jobs: queue capacity reached")
	// ErrNotFound is returned when canceling an unknown job ID.
	ErrNotFound = errors.New("jobs: job not found")
	// ErrAlreadyFinished is returned when canceling a job already in a terminal state.
	ErrAlreadyFinished = errors.New("jobs: job already finished")
	// ErrInvalidJob is returned when a job specification is incomplete or invalid.
	ErrInvalidJob = errors.New("jobs: invalid job specification")
)

// LogEntry captures one bounded structured log line emitted by a running job.
type LogEntry struct {
	Timestamp time.Time `json:"timestamp"`
	Level     string    `json:"level"`
	Message   string    `json:"message"`
}

// Job represents an immutable snapshot of an async job's state, progress, logs, and result.
type Job struct {
	ID         string         `json:"id"`
	Kind       string         `json:"kind"`
	Actor      string         `json:"actor"`
	Status     Status         `json:"status"`
	Progress   int            `json:"progress"`
	Message    string         `json:"message,omitempty"`
	Result     map[string]any `json:"result,omitempty"`
	Error      string         `json:"error,omitempty"`
	Logs       []LogEntry     `json:"logs"`
	CreatedAt  time.Time      `json:"createdAt"`
	StartedAt  *time.Time     `json:"startedAt,omitempty"`
	FinishedAt *time.Time     `json:"finishedAt,omitempty"`
	DeadlineAt *time.Time     `json:"deadlineAt,omitempty"`
}

func (j Job) clone() Job {
	cp := j
	if j.Logs != nil {
		cp.Logs = make([]LogEntry, len(j.Logs))
		copy(cp.Logs, j.Logs)
	} else {
		cp.Logs = []LogEntry{}
	}
	if j.Result != nil {
		cp.Result = cloneResultMap(j.Result)
	}
	cp.StartedAt = cloneTimePtr(j.StartedAt)
	cp.FinishedAt = cloneTimePtr(j.FinishedAt)
	cp.DeadlineAt = cloneTimePtr(j.DeadlineAt)
	return cp
}

func cloneTimePtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	v := t.UTC()
	return &v
}

func cloneResultMap(src map[string]any) map[string]any {
	if src == nil {
		return nil
	}
	raw, err := json.Marshal(src)
	if err != nil {
		cp := make(map[string]any, len(src))
		for k, v := range src {
			cp[k] = v
		}
		return cp
	}
	var dst map[string]any
	if err := json.Unmarshal(raw, &dst); err != nil {
		cp := make(map[string]any, len(src))
		for k, v := range src {
			cp[k] = v
		}
		return cp
	}
	return dst
}

// AcceptedPayload is the canonical HTTP 202 Accepted response body for async jobs.
type AcceptedPayload struct {
	JobID      string    `json:"jobId"`
	Kind       string    `json:"kind"`
	Status     Status    `json:"status"`
	Progress   int       `json:"progress"`
	StatusURL  string    `json:"statusUrl"`
	StreamURL  string    `json:"streamUrl,omitempty"`
	AcceptedAt time.Time `json:"acceptedAt"`
}

// NewAcceptedPayload builds a 202 response payload referencing status and SSE event URLs.
func NewAcceptedPayload(job Job, basePath string) AcceptedPayload {
	cleanBase := strings.TrimRight(strings.TrimSpace(basePath), "/")
	if cleanBase == "" {
		cleanBase = "/api/jobs"
	}
	escapedID := url.PathEscape(job.ID)
	statusURL := cleanBase + "/" + escapedID
	return AcceptedPayload{
		JobID:      job.ID,
		Kind:       job.Kind,
		Status:     job.Status,
		Progress:   job.Progress,
		StatusURL:  statusURL,
		StreamURL:  statusURL + "/events",
		AcceptedAt: job.CreatedAt.UTC(),
	}
}

// WriteAccepted writes an HTTP 202 Accepted JSON response with a Location header pointing to the job.
func WriteAccepted(w http.ResponseWriter, job Job, basePath string) error {
	payload := NewAcceptedPayload(job, basePath)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Location", payload.StatusURL)
	w.WriteHeader(http.StatusAccepted)
	return json.NewEncoder(w).Encode(payload)
}

// ProgressEvent is emitted to Config.OnProgress on job lifecycle transitions, progress, and logs.
type ProgressEvent struct {
	Kind string    `json:"kind"` // queued | started | progress | log | completed
	Job  Job       `json:"job"`
	At   time.Time `json:"at"`
}

// ProgressHook receives cloned job lifecycle events (invoked outside Manager locks) for SSE fan-out.
type ProgressHook func(ev ProgressEvent)

// Reporter allows a running TaskFunc to emit clamped progress updates, structured logs, and results.
type Reporter struct {
	manager *Manager
	entry   *jobEntry
}

// SetProgress updates job progress (clamped to 0..100) and optional status message.
func (r *Reporter) SetProgress(pct int, message string) {
	if pct < 0 {
		pct = 0
	} else if pct > 100 {
		pct = 100
	}
	msg := truncateBytes(strings.TrimSpace(message), maxLogMessageBytes)
	r.manager.updateEntry(r.entry, "progress", func(j *Job, _ time.Time) {
		j.Progress = pct
		if msg != "" {
			j.Message = msg
		}
	})
}

// Log appends a bounded structured log entry to the job's ring buffer.
func (r *Reporter) Log(level, message string) {
	lvl := strings.ToLower(strings.TrimSpace(level))
	switch lvl {
	case "debug", "info", "warn", "error":
	default:
		lvl = "info"
	}
	msg := truncateBytes(strings.TrimSpace(message), maxLogMessageBytes)
	if msg == "" {
		return
	}
	r.manager.updateEntry(r.entry, "log", func(j *Job, now time.Time) {
		j.Logs = append(j.Logs, LogEntry{
			Timestamp: now,
			Level:     lvl,
			Message:   msg,
		})
		if len(j.Logs) > r.manager.maxLogsPerJob {
			j.Logs = append([]LogEntry(nil), j.Logs[len(j.Logs)-r.manager.maxLogsPerJob:]...)
		}
	})
}

// SetResult attaches structured output metadata to the job.
func (r *Reporter) SetResult(result map[string]any) {
	cloned := cloneResultMap(result)
	r.manager.updateEntry(r.entry, "progress", func(j *Job, _ time.Time) {
		j.Result = cloned
	})
}

// TaskFunc executes bounded asynchronous work under ctx and emits progress via reporter.
type TaskFunc func(ctx context.Context, reporter *Reporter) error

// Config configures a Manager instance.
type Config struct {
	Store          Store
	MaxConcurrency int
	MaxQueue       int
	DefaultTimeout time.Duration
	MaxLogsPerJob  int
	OnProgress     ProgressHook
	Clock          func() time.Time
}

type jobEntry struct {
	saveMu sync.Mutex // Lock order: saveMu -> Manager.mu (never reversed).
	cancel context.CancelFunc
	job    Job
}

// Manager coordinates bounded async execution, per-job cancellation, persistence, and progress hooks.
type Manager struct {
	store          Store
	sem            chan struct{}
	maxCapacity    int
	defaultTimeout time.Duration
	maxLogsPerJob  int
	onProgress     ProgressHook
	clock          func() time.Time

	baseCtx    context.Context
	baseCancel context.CancelFunc
	wg         sync.WaitGroup

	mu           sync.Mutex
	shuttingDown bool
	active       map[string]*jobEntry
}

// NewManager initializes an async job Manager with bounded concurrency and queue caps.
func NewManager(cfg Config) *Manager {
	concurrency := cfg.MaxConcurrency
	if concurrency <= 0 {
		concurrency = defaultConcurrency
	}
	maxQueue := cfg.MaxQueue
	if maxQueue <= 0 {
		maxQueue = defaultMaxQueue
	}
	timeout := cfg.DefaultTimeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	maxLogs := cfg.MaxLogsPerJob
	if maxLogs <= 0 {
		maxLogs = defaultMaxLogs
	}
	store := cfg.Store
	if store == nil {
		store = NewMemoryStore(defaultMaxStoredJobs)
	}
	clock := cfg.Clock
	if clock == nil {
		clock = func() time.Time { return time.Now().UTC() }
	}
	baseCtx, baseCancel := context.WithCancel(context.Background())
	return &Manager{
		store:          store,
		sem:            make(chan struct{}, concurrency),
		maxCapacity:    concurrency + maxQueue,
		defaultTimeout: timeout,
		maxLogsPerJob:  maxLogs,
		onProgress:     cfg.OnProgress,
		clock:          clock,
		baseCtx:        baseCtx,
		baseCancel:     baseCancel,
		active:         make(map[string]*jobEntry),
	}
}

// Submit enqueues fn with the Manager's default timeout.
func (m *Manager) Submit(ctx context.Context, kind, actor string, fn TaskFunc) (Job, error) {
	return m.SubmitWithTimeout(ctx, kind, actor, 0, fn)
}

// SubmitWithTimeout validates, persists, and schedules fn under a bounded worker semaphore
// and per-job timeout. The returned job reflects the initial queued snapshot.
func (m *Manager) SubmitWithTimeout(ctx context.Context, kind, actor string, timeout time.Duration, fn TaskFunc) (Job, error) {
	kind = strings.TrimSpace(kind)
	if kind == "" || fn == nil {
		return Job{}, ErrInvalidJob
	}
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return Job{}, err
		}
	}
	if timeout <= 0 {
		timeout = m.defaultTimeout
	}
	id, err := newJobID()
	if err != nil {
		return Job{}, fmt.Errorf("jobs: generate id: %w", err)
	}
	actor = strings.TrimSpace(actor)
	if actor == "" {
		actor = "system"
	}

	now := m.clock().UTC()
	deadline := now.Add(timeout)
	jobCtx, cancel := context.WithTimeout(m.baseCtx, timeout)
	entry := &jobEntry{
		cancel: cancel,
		job: Job{
			ID:         id,
			Kind:       kind,
			Actor:      actor,
			Status:     StatusQueued,
			Progress:   0,
			Logs:       []LogEntry{},
			CreatedAt:  now,
			DeadlineAt: &deadline,
		},
	}

	m.mu.Lock()
	if m.shuttingDown {
		m.mu.Unlock()
		cancel()
		return Job{}, ErrShuttingDown
	}
	if len(m.active) >= m.maxCapacity {
		m.mu.Unlock()
		cancel()
		return Job{}, ErrQueueFull
	}
	m.active[id] = entry
	m.wg.Add(1)
	m.mu.Unlock()

	entry.saveMu.Lock()
	m.mu.Lock()
	snap := entry.job.clone()
	m.mu.Unlock()
	m.persistAndEmit(snap, "queued", now)
	entry.saveMu.Unlock()

	go m.run(jobCtx, entry, fn)
	return snap, nil
}

func (m *Manager) run(jobCtx context.Context, entry *jobEntry, fn TaskFunc) {
	defer m.wg.Done()
	defer entry.cancel()

	// Wait for a worker slot or abort cleanly if canceled/timed out while queued.
	select {
	case m.sem <- struct{}{}:
		defer func() { <-m.sem }()
	case <-jobCtx.Done():
		m.finalize(entry, statusFromCtx(jobCtx.Err()), jobCtx.Err().Error(), false)
		return
	}

	m.updateEntry(entry, "started", func(j *Job, now time.Time) {
		j.Status = StatusRunning
		started := now
		j.StartedAt = &started
	})

	reporter := &Reporter{manager: m, entry: entry}
	var taskErr error
	panicked := false
	func() {
		defer func() {
			if rec := recover(); rec != nil {
				panicked = true
				taskErr = fmt.Errorf("job panic: %v", rec)
			}
		}()
		taskErr = fn(jobCtx, reporter)
	}()

	switch {
	case panicked:
		m.finalize(entry, StatusFailed, taskErr.Error(), false)
	case errors.Is(taskErr, context.DeadlineExceeded) || errors.Is(jobCtx.Err(), context.DeadlineExceeded):
		errMsg := context.DeadlineExceeded.Error()
		if taskErr != nil {
			errMsg = taskErr.Error()
		}
		m.finalize(entry, StatusTimedOut, errMsg, false)
	case errors.Is(taskErr, context.Canceled) || errors.Is(jobCtx.Err(), context.Canceled):
		errMsg := context.Canceled.Error()
		if taskErr != nil {
			errMsg = taskErr.Error()
		}
		m.finalize(entry, StatusCanceled, errMsg, false)
	case taskErr != nil:
		m.finalize(entry, StatusFailed, taskErr.Error(), false)
	default:
		m.finalize(entry, StatusSucceeded, "", true)
	}
}

func (m *Manager) finalize(entry *jobEntry, status Status, errMsg string, forceCompleteProgress bool) {
	errMsg = truncateBytes(strings.TrimSpace(errMsg), maxLogMessageBytes)
	entry.saveMu.Lock()
	defer entry.saveMu.Unlock()

	now := m.clock().UTC()
	m.mu.Lock()
	finished := now
	entry.job.Status = status
	entry.job.FinishedAt = &finished
	if errMsg != "" {
		entry.job.Error = errMsg
	}
	if forceCompleteProgress {
		entry.job.Progress = 100
	}
	delete(m.active, entry.job.ID)
	snap := entry.job.clone()
	m.mu.Unlock()

	m.persistAndEmit(snap, "completed", now)
}

func (m *Manager) updateEntry(entry *jobEntry, eventKind string, mutate func(j *Job, now time.Time)) {
	entry.saveMu.Lock()
	defer entry.saveMu.Unlock()

	now := m.clock().UTC()
	m.mu.Lock()
	if entry.job.Status.Terminal() {
		m.mu.Unlock()
		return
	}
	mutate(&entry.job, now)
	snap := entry.job.clone()
	m.mu.Unlock()

	m.persistAndEmit(snap, eventKind, now)
}

func (m *Manager) persistAndEmit(snap Job, eventKind string, at time.Time) {
	sCtx, cancel := context.WithTimeout(context.Background(), saveTimeout)
	_ = m.store.Save(sCtx, snap)
	cancel()
	if m.onProgress != nil {
		m.onProgress(ProgressEvent{
			Kind: eventKind,
			Job:  snap,
			At:   at,
		})
	}
}

// Cancel requests cancellation of an active or queued job.
func (m *Manager) Cancel(id string) error {
	m.mu.Lock()
	entry, ok := m.active[id]
	var cancel context.CancelFunc
	if ok {
		cancel = entry.cancel
	}
	m.mu.Unlock()
	if cancel != nil {
		cancel()
		return nil
	}
	sCtx, sCancel := context.WithTimeout(context.Background(), saveTimeout)
	defer sCancel()
	j, found, err := m.store.Get(sCtx, id)
	if err != nil {
		return err
	}
	if !found {
		return ErrNotFound
	}
	if j.Status.Terminal() {
		return ErrAlreadyFinished
	}
	return ErrNotFound
}

// Get returns a cloned snapshot of job id from the configured Store.
func (m *Manager) Get(ctx context.Context, id string) (Job, bool, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	return m.store.Get(ctx, id)
}

// List returns up to limit cloned jobs ordered newest-first from the configured Store.
func (m *Manager) List(ctx context.Context, limit int) ([]Job, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	return m.store.List(ctx, limit)
}

// Shutdown stops accepting new jobs and waits for in-flight jobs to finish until ctx expires,
// after which remaining jobs are canceled.
func (m *Manager) Shutdown(ctx context.Context) error {
	m.mu.Lock()
	m.shuttingDown = true
	m.mu.Unlock()

	if ctx == nil {
		ctx = context.Background()
	}
	done := make(chan struct{})
	go func() {
		m.wg.Wait()
		close(done)
	}()

	select {
	case <-done:
		m.baseCancel()
		return nil
	case <-ctx.Done():
		m.baseCancel()
		return ctx.Err()
	}
}

func statusFromCtx(err error) Status {
	if errors.Is(err, context.DeadlineExceeded) {
		return StatusTimedOut
	}
	return StatusCanceled
}

func newJobID() (string, error) {
	var raw [12]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return "job-" + hex.EncodeToString(raw[:]), nil
}

func truncateBytes(s string, maxBytes int) string {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s
	}
	return s[:maxBytes]
}
