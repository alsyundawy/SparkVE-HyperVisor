package opsanalytics

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type stubCollector struct {
	collectFn func(ctx context.Context, req CollectRequest) (TelemetrySnapshot, error)
	analyzeFn func(snap TelemetrySnapshot) (AnalyticsReport, error)
}

func (s stubCollector) Collect(ctx context.Context, req CollectRequest) (TelemetrySnapshot, error) {
	return s.collectFn(ctx, req)
}

func (s stubCollector) Analyze(snap TelemetrySnapshot) (AnalyticsReport, error) {
	if s.analyzeFn == nil {
		return AnalyticsReport{
			Domain:       snap.Domain,
			Availability: snap.Availability,
			Findings:     []AnalyticsFinding{},
			Summary:      map[string]any{"seriesCount": len(snap.Series)},
		}, nil
	}
	return s.analyzeFn(snap)
}

func TestDomainRegistryHasAllNineDomains(t *testing.T) {
	expected := []Domain{
		DomainCluster,
		DomainClusterOps,
		DomainDocker,
		DomainPodman,
		DomainVagrant,
		DomainKubernetes,
		DomainMigration,
		DomainVMware,
		DomainProxmox,
	}
	reg := DomainRegistry()
	if len(reg) != 9 {
		t.Fatalf("expected 9 operations domains, got %d", len(reg))
	}
	for _, d := range expected {
		info, ok := LookupDomain(d)
		if !ok || !IsValidDomain(d) {
			t.Fatalf("missing domain %q in registry", d)
		}
		if info.Package == "" || info.Label == "" {
			t.Fatalf("incomplete metadata for domain %q: %+v", d, info)
		}
	}
	if reg[DomainClusterOps].Package != "clusterops" {
		t.Fatalf("expected cluster-ops package to be clusterops, got %q", reg[DomainClusterOps].Package)
	}
	// Mutating the returned copy must not affect the static registry.
	delete(reg, DomainCluster)
	if !IsValidDomain(DomainCluster) {
		t.Fatal("deleting from returned registry copy mutated static registry")
	}
	if len(AllDomains()) != 9 {
		t.Fatalf("expected 9 sorted domains, got %d", len(AllDomains()))
	}
	if IsValidDomain("nonexistent") {
		t.Fatal("expected unknown domain to be invalid")
	}
}

func TestAvailabilityStatesAndUnavailableSnapshot(t *testing.T) {
	for _, s := range []AvailabilityState{
		AvailabilityAvailable,
		AvailabilityDegraded,
		AvailabilityUnavailable,
		AvailabilityStandaloneNA,
	} {
		if !s.IsValid() {
			t.Fatalf("expected availability state %q to be valid", s)
		}
	}
	if AvailabilityState("fake").IsValid() {
		t.Fatal("expected arbitrary availability state to be invalid")
	}

	snap := UnavailableSnapshot(DomainDocker, "", "", "docker binary missing")
	if snap.Availability != AvailabilityUnavailable {
		t.Fatalf("expected unavailable, got %q", snap.Availability)
	}
	if snap.SchemaVersion != SchemaVersionV1 {
		t.Fatalf("expected schema %q, got %q", SchemaVersionV1, snap.SchemaVersion)
	}
	if snap.NodeID != "local" || snap.Window != "1h" {
		t.Fatalf("expected normalized defaults, got node=%q window=%q", snap.NodeID, snap.Window)
	}
	if snap.Series == nil || len(snap.Series) != 0 {
		t.Fatalf("expected empty non-nil series, got %#v", snap.Series)
	}
	if snap.Summary == nil || len(snap.Summary) != 0 {
		t.Fatalf("expected empty non-nil summary, got %#v", snap.Summary)
	}
	if snap.Reason != "docker binary missing" {
		t.Fatalf("unexpected reason: %q", snap.Reason)
	}
}

func TestRegistryRegistrationValidation(t *testing.T) {
	r := NewRegistry()
	stub := stubCollector{
		collectFn: func(_ context.Context, req CollectRequest) (TelemetrySnapshot, error) {
			return UnavailableSnapshot(req.Domain, req.NodeID, req.Window, "stub"), nil
		},
	}
	if err := r.Register("unknown", stub); !errors.Is(err, ErrUnknownDomain) {
		t.Fatalf("expected ErrUnknownDomain, got %v", err)
	}
	if err := r.Register(DomainCluster, nil); !errors.Is(err, ErrNilCollector) {
		t.Fatalf("expected ErrNilCollector, got %v", err)
	}
	if err := r.Register(DomainCluster, stub); err != nil {
		t.Fatalf("register failed: %v", err)
	}
	if err := r.Register(DomainCluster, stub); !errors.Is(err, ErrDuplicateCollector) {
		t.Fatalf("expected ErrDuplicateCollector, got %v", err)
	}
}

func TestRegistrySingleflightCoalescingAndIsolation(t *testing.T) {
	r := NewRegistry()
	var calls atomic.Int32
	val := 42.5
	started := make(chan struct{}, 8)
	release := make(chan struct{})

	err := r.Register(DomainCluster, stubCollector{
		collectFn: func(_ context.Context, req CollectRequest) (TelemetrySnapshot, error) {
			calls.Add(1)
			started <- struct{}{}
			<-release
			return TelemetrySnapshot{
				Domain:       req.Domain,
				NodeID:       req.NodeID,
				Window:       req.Window,
				Availability: AvailabilityAvailable,
				Series: []SeriesPoint{
					{Timestamp: time.Now().UTC(), Metric: "cpu_pct", Value: &val, Unit: "%"},
				},
			}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	const waiters = 5
	results := make([]TelemetrySnapshot, waiters)
	errs := make([]error, waiters)
	var wg sync.WaitGroup
	wg.Add(waiters)
	for i := range waiters {
		go func(idx int) {
			defer wg.Done()
			results[idx], errs[idx] = r.Collect(context.Background(), CollectRequest{
				Domain: DomainCluster,
				NodeID: "node-1",
				Window: "1h",
			})
		}(i)
	}
	<-started
	time.Sleep(25 * time.Millisecond)
	close(release)
	wg.Wait()

	if got := calls.Load(); got != 1 {
		t.Fatalf("expected 1 coalesced collector invocation, got %d", got)
	}
	for i := range waiters {
		if errs[i] != nil {
			t.Fatalf("waiter %d failed: %v", i, errs[i])
		}
		if results[i].Availability != AvailabilityAvailable || len(results[i].Series) != 1 {
			t.Fatalf("waiter %d got unexpected snapshot: %+v", i, results[i])
		}
	}
}

func TestRegistryUnregisteredAndCallerCancel(t *testing.T) {
	r := NewRegistry()
	snap, err := r.Collect(context.Background(), CollectRequest{Domain: DomainPodman})
	if err != nil {
		t.Fatalf("expected nil error for unregistered domain fail-closed snapshot, got %v", err)
	}
	if snap.Availability != AvailabilityUnavailable || len(snap.Series) != 0 {
		t.Fatalf("expected unavailable empty snapshot, got %+v", snap)
	}

	release := make(chan struct{})
	err = r.Register(DomainDocker, stubCollector{
		collectFn: func(_ context.Context, req CollectRequest) (TelemetrySnapshot, error) {
			<-release
			return TelemetrySnapshot{Domain: req.Domain, Availability: AvailabilityAvailable}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	canceledCtx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	peerCh := make(chan TelemetrySnapshot, 1)
	peerErrCh := make(chan error, 1)
	go func() {
		s, e := r.Collect(context.Background(), CollectRequest{Domain: DomainDocker})
		peerCh <- s
		peerErrCh <- e
	}()

	time.Sleep(5 * time.Millisecond)
	_, cErr := r.Collect(canceledCtx, CollectRequest{Domain: DomainDocker})
	if !errors.Is(cErr, context.DeadlineExceeded) {
		t.Fatalf("expected caller timeout error, got %v", cErr)
	}

	close(release)
	if pErr := <-peerErrCh; pErr != nil {
		t.Fatalf("expected coalesced peer to succeed despite caller cancel, got %v", pErr)
	}
	if pSnap := <-peerCh; pSnap.Availability != AvailabilityAvailable {
		t.Fatalf("expected available peer snapshot, got %+v", pSnap)
	}
}

func TestLocalOnlyAntiLoopHelpers(t *testing.T) {
	req1 := httptest.NewRequest(http.MethodGet, "/api/ops/cluster?local=1", nil)
	req2 := httptest.NewRequest(http.MethodGet, "/api/ops/cluster?local=0", nil)
	req3 := httptest.NewRequest(http.MethodGet, "/api/ops/cluster", nil)
	if !IsLocalOnlyRequest(req1) {
		t.Fatal("expected ?local=1 to be detected")
	}
	if IsLocalOnlyRequest(req2) || IsLocalOnlyRequest(req3) || IsLocalOnlyRequest(nil) {
		t.Fatal("expected non-local requests to return false")
	}

	out, err := WithLocalOnlyQuery("https://node-2.internal:8443/api/ops/cluster?window=6h")
	if err != nil {
		t.Fatalf("WithLocalOnlyQuery failed: %v", err)
	}
	if out != "https://node-2.internal:8443/api/ops/cluster?local=1&window=6h" {
		t.Fatalf("unexpected URL with local=1: %q", out)
	}
	if _, err := WithLocalOnlyQuery("/relative-only"); err == nil {
		t.Fatal("expected relative URL without scheme/host to fail")
	}
}
