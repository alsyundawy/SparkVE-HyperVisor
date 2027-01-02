package api

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

func TestPriorityLimiterBoundsAndHeadroom(t *testing.T) {
	t.Setenv("SPARKVE_BULK_MAX_CONCURRENT", "")
	if got := NewPriorityLimiterFromEnv().MaxBulk(); got != DefaultBulkMaxConcurrent {
		t.Fatalf("expected default bulk limit %d, got %d", DefaultBulkMaxConcurrent, got)
	}
	t.Setenv("SPARKVE_BULK_MAX_CONCURRENT", "2")
	if got := NewPriorityLimiterFromEnv().MaxBulk(); got != MinBulkMaxConcurrent {
		t.Fatalf("expected clamped min bulk limit %d, got %d", MinBulkMaxConcurrent, got)
	}

	lim := NewPriorityLimiter(4)
	started := make(chan struct{}, 4)
	release := make(chan struct{})
	backend := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isBulkPath(r.URL.Path) {
			started <- struct{}{}
			<-release
		}
		w.WriteHeader(http.StatusOK)
	})
	wrapped := lim.Wrap(backend)

	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req := httptest.NewRequest(http.MethodPost, "/api/backups/swtpm/package", nil)
			rec := httptest.NewRecorder()
			wrapped.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Errorf("in-flight bulk request returned %d, want 200", rec.Code)
			}
		}()
	}
	for range 4 {
		<-started
	}

	// 5th bulk request across every bulk prefix must shed immediately with RFC 9457 503.
	for _, bulkPath := range []string{
		"/api/images/upload",
		"/api/backups/bkp-1/run",
		"/api/ops/summary",
		"/api/integrations/proxmox/vma/inspect",
	} {
		req := httptest.NewRequest(http.MethodPost, bulkPath, nil)
		rec := httptest.NewRecorder()
		wrapped.ServeHTTP(rec, req)
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("expected 503 load shed for %s, got %d", bulkPath, rec.Code)
		}
		if rec.Header().Get("Retry-After") != "2" {
			t.Fatalf("expected Retry-After: 2 for %s, got %q", bulkPath, rec.Header().Get("Retry-After"))
		}
		if !bytes.Contains(rec.Body.Bytes(), []byte(`"code":"LOAD_SHED_BULK"`)) {
			t.Fatalf("expected LOAD_SHED_BULK problem code for %s, got %s", bulkPath, rec.Body.String())
		}
	}

	// Priority and regular paths must bypass bulk saturation completely.
	for _, prioPath := range []string{
		"/api/health",
		"/api/metrics",
		"/api/cluster/fence/plan",
		"/api/cluster/maintenance",
		"/api/cluster/nodes/node1/maintenance",
		"/api/nodes/node1/maintenance",
		"/api/instances",
	} {
		req := httptest.NewRequest(http.MethodGet, prioPath, nil)
		rec := httptest.NewRecorder()
		wrapped.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 bypass for %s while bulk saturated, got %d", prioPath, rec.Code)
		}
	}

	close(release)
	wg.Wait()

	// After slots drain, bulk traffic succeeds again.
	req := httptest.NewRequest(http.MethodPost, "/api/images/upload", nil)
	rec := httptest.NewRecorder()
	wrapped.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 after bulk slots released, got %d", rec.Code)
	}
}
