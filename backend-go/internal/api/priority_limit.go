// Package api — priority load-shedding middleware protecting health, fencing,
// maintenance, and metrics endpoints from saturation by bulk uploads/backups/ops requests.
package api

import (
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
)

const (
	// DefaultBulkMaxConcurrent is the default concurrency cap for bulk/heavy API paths.
	DefaultBulkMaxConcurrent = 32
	// MinBulkMaxConcurrent is the minimum allowed bulk concurrency cap to avoid accidental lockout.
	MinBulkMaxConcurrent = 4
)

// PriorityLimiter enforces non-blocking concurrency shedding on bulk routes while keeping
// priority control-plane paths unrestricted.
type PriorityLimiter struct {
	sem     chan struct{}
	maxBulk int
}

// NewPriorityLimiter constructs a PriorityLimiter with the requested bulk concurrency cap.
// Values <= 0 use DefaultBulkMaxConcurrent; values in 1..MinBulkMaxConcurrent-1 clamp to MinBulkMaxConcurrent.
func NewPriorityLimiter(maxBulk int) *PriorityLimiter {
	if maxBulk <= 0 {
		maxBulk = DefaultBulkMaxConcurrent
	} else if maxBulk < MinBulkMaxConcurrent {
		maxBulk = MinBulkMaxConcurrent
	}
	return &PriorityLimiter{
		sem:     make(chan struct{}, maxBulk),
		maxBulk: maxBulk,
	}
}

// NewPriorityLimiterFromEnv reads SPARKVE_BULK_MAX_CONCURRENT and builds a PriorityLimiter.
func NewPriorityLimiterFromEnv() *PriorityLimiter {
	raw := strings.TrimSpace(os.Getenv("SPARKVE_BULK_MAX_CONCURRENT"))
	if raw == "" {
		return NewPriorityLimiter(DefaultBulkMaxConcurrent)
	}
	parsed, err := strconv.Atoi(raw)
	if err != nil || parsed <= 0 {
		return NewPriorityLimiter(DefaultBulkMaxConcurrent)
	}
	return NewPriorityLimiter(parsed)
}

// MaxBulk returns the effective bounded concurrency limit for bulk paths.
func (pl *PriorityLimiter) MaxBulk() int {
	if pl == nil {
		return 0
	}
	return pl.maxBulk
}

func isPriorityPath(p string) bool {
	if p == "/api/health" || p == "/api/metrics" || p == "/api/cluster/maintenance" {
		return true
	}
	if strings.HasPrefix(p, "/api/cluster/fence/") {
		return true
	}
	if strings.HasPrefix(p, "/api/cluster/nodes/") && strings.HasSuffix(p, "/maintenance") {
		return true
	}
	if strings.HasPrefix(p, "/api/nodes/") && strings.HasSuffix(p, "/maintenance") {
		return true
	}
	return false
}

func isBulkPath(p string) bool {
	if p == "/api/images/upload" || p == "/api/backups" {
		return true
	}
	return strings.HasPrefix(p, "/api/backups/") ||
		strings.HasPrefix(p, "/api/ops/") ||
		strings.HasPrefix(p, "/api/integrations/proxmox/vma/")
}

// Wrap wraps next with non-blocking load shedding for bulk endpoints.
func (pl *PriorityLimiter) Wrap(next http.Handler) http.Handler {
	if pl == nil || pl.sem == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqPath := "/"
		if r.URL != nil && r.URL.Path != "" {
			reqPath = path.Clean(r.URL.Path)
		}
		if isPriorityPath(reqPath) {
			next.ServeHTTP(w, r)
			return
		}
		if !isBulkPath(reqPath) {
			next.ServeHTTP(w, r)
			return
		}
		select {
		case pl.sem <- struct{}{}:
			defer func() { <-pl.sem }()
			next.ServeHTTP(w, r)
		default:
			w.Header().Set("Retry-After", "2")
			writeProblem(w, r, http.StatusServiceUnavailable, "LOAD_SHED_BULK", "Bulk endpoint concurrency limit reached; retry shortly.")
		}
	})
}
