// Package jobs manages durable task state and per-resource locking.
package jobs

import (
	"context"
	"slices"
	"sync"
)

const defaultMaxStoredJobs = 500

// Store defines the persistence contract for async jobs, allowing drop-in PostgreSQL
// backing against the tasks table without changing Manager orchestration.
type Store interface {
	Save(ctx context.Context, job Job) error
	Get(ctx context.Context, id string) (Job, bool, error)
	List(ctx context.Context, limit int) ([]Job, error)
}

// MemoryStore is a bounded, mutex-protected in-memory Store implementation.
type MemoryStore struct {
	mu      sync.RWMutex
	maxSize int
	jobs    map[string]Job
	order   []string
}

// NewMemoryStore creates an in-memory Store retaining up to maxSize jobs.
func NewMemoryStore(maxSize int) *MemoryStore {
	if maxSize <= 0 {
		maxSize = defaultMaxStoredJobs
	}
	return &MemoryStore{
		maxSize: maxSize,
		jobs:    make(map[string]Job),
		order:   make([]string, 0),
	}
}

// Save upserts a deep-cloned copy of job and evicts oldest terminal jobs when over capacity.
func (s *MemoryStore) Save(_ context.Context, job Job) error {
	if job.ID == "" {
		return ErrInvalidJob
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.jobs[job.ID]; !exists {
		s.order = append(s.order, job.ID)
	}
	s.jobs[job.ID] = job.clone()
	s.evictLocked()
	return nil
}

// Get retrieves a deep-cloned copy of the job with id.
func (s *MemoryStore) Get(_ context.Context, id string) (Job, bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	j, ok := s.jobs[id]
	if !ok {
		return Job{}, false, nil
	}
	return j.clone(), true, nil
}

// List returns up to limit deep-cloned jobs ordered newest-first.
func (s *MemoryStore) List(_ context.Context, limit int) ([]Job, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if limit <= 0 || limit > len(s.order) {
		limit = len(s.order)
	}
	out := make([]Job, 0, limit)
	for i := len(s.order) - 1; i >= 0 && len(out) < limit; i-- {
		id := s.order[i]
		if j, ok := s.jobs[id]; ok {
			out = append(out, j.clone())
		}
	}
	return out, nil
}

func (s *MemoryStore) evictLocked() {
	if len(s.order) <= s.maxSize {
		return
	}
	excess := len(s.order) - s.maxSize
	// Prefer evicting oldest terminal jobs so active jobs remain inspectable.
	for i := 0; i < len(s.order) && excess > 0; {
		id := s.order[i]
		j, ok := s.jobs[id]
		if !ok {
			s.order = slices.Delete(s.order, i, i+1)
			continue
		}
		if j.Status.Terminal() {
			delete(s.jobs, id)
			s.order = slices.Delete(s.order, i, i+1)
			excess--
			continue
		}
		i++
	}
	// If all stored entries are still active and capacity is exceeded, evict oldest entries.
	for len(s.order) > s.maxSize {
		id := s.order[0]
		delete(s.jobs, id)
		s.order = s.order[1:]
	}
}
