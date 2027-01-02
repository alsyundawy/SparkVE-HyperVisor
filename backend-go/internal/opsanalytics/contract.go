// Package opsanalytics defines the shared telemetry snapshot, analytics report,
// collector registry, singleflight coalescing, and anti-loop contracts across
// SparkVE-HyperVisor's 9 OPERATIONS domains.
package opsanalytics

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

// SchemaVersionV1 is the canonical contract schema version for telemetry snapshots and reports.
const SchemaVersionV1 = "1.0.0"

const (
	defaultWindow         = "1h"
	defaultNodeID         = "local"
	defaultCollectTimeout = 15 * time.Second
)

// AvailabilityState reports real subsystem/domain telemetry availability without synthetic fallback.
type AvailabilityState string

const (
	// AvailabilityAvailable indicates full live telemetry was collected.
	AvailabilityAvailable AvailabilityState = "available"
	// AvailabilityDegraded indicates partial live telemetry was collected with warnings or missing probes.
	AvailabilityDegraded AvailabilityState = "degraded"
	// AvailabilityUnavailable indicates live telemetry could not be collected (fail-closed).
	AvailabilityUnavailable AvailabilityState = "unavailable"
	// AvailabilityStandaloneNA indicates the domain is not applicable on a standalone single-host node.
	AvailabilityStandaloneNA AvailabilityState = "standalone_na"
)

// IsValid reports whether s is one of the canonical availability states.
func (s AvailabilityState) IsValid() bool {
	switch s {
	case AvailabilityAvailable, AvailabilityDegraded, AvailabilityUnavailable, AvailabilityStandaloneNA:
		return true
	default:
		return false
	}
}

// Domain identifies one of the 9 OPERATIONS analytics domains.
type Domain string

const (
	// DomainCluster covers cluster quorum, nodes, and host capacity analytics.
	DomainCluster Domain = "cluster"
	// DomainClusterOps covers HA, fencing, DRS, upgrades, and reconciliation (pkg clusterops).
	DomainClusterOps Domain = "cluster-ops"
	// DomainDocker covers Docker Engine / Swarm runtime telemetry.
	DomainDocker Domain = "docker"
	// DomainPodman covers Podman rootful/rootless runtime telemetry.
	DomainPodman Domain = "podman"
	// DomainVagrant covers Vagrant VM lifecycle telemetry.
	DomainVagrant Domain = "vagrant"
	// DomainKubernetes covers Kubernetes / k3s runtime telemetry.
	DomainKubernetes Domain = "kubernetes"
	// DomainMigration covers live/offline VM migration telemetry and preflight metrics.
	DomainMigration Domain = "migration"
	// DomainVMware covers VMware vSphere / govc / virt-v2v integration telemetry.
	DomainVMware Domain = "vmware"
	// DomainProxmox covers Proxmox VE / VMA integration telemetry.
	DomainProxmox Domain = "proxmox"
)

// DomainInfo describes static metadata for an OPERATIONS analytics domain.
type DomainInfo struct {
	Domain                Domain `json:"domain"`
	Package               string `json:"package"`
	Label                 string `json:"label"`
	Description           string `json:"description"`
	SupportsClusterFanOut bool   `json:"supportsClusterFanOut"`
}

// staticDomainRegistry defines all 9 canonical OPERATIONS domains.
var staticDomainRegistry = map[Domain]DomainInfo{
	DomainCluster: {
		Domain:                DomainCluster,
		Package:               "cluster",
		Label:                 "Cluster",
		Description:           "Cluster membership, quorum health, and aggregated host capacity telemetry.",
		SupportsClusterFanOut: true,
	},
	DomainClusterOps: {
		Domain:                DomainClusterOps,
		Package:               "clusterops",
		Label:                 "Cluster Operations",
		Description:           "HA admission, fencing readiness, DRS advice, rolling upgrades, and drift reconciliation.",
		SupportsClusterFanOut: true,
	},
	DomainDocker: {
		Domain:                DomainDocker,
		Package:               "docker",
		Label:                 "Docker",
		Description:           "Docker Engine and Swarm container runtime telemetry.",
		SupportsClusterFanOut: true,
	},
	DomainPodman: {
		Domain:                DomainPodman,
		Package:               "podman",
		Label:                 "Podman",
		Description:           "Podman container runtime telemetry.",
		SupportsClusterFanOut: true,
	},
	DomainVagrant: {
		Domain:                DomainVagrant,
		Package:               "vagrant",
		Label:                 "Vagrant",
		Description:           "Vagrant managed VM environment telemetry.",
		SupportsClusterFanOut: true,
	},
	DomainKubernetes: {
		Domain:                DomainKubernetes,
		Package:               "kubernetes",
		Label:                 "Kubernetes",
		Description:           "Kubernetes / k3s node and workload CLI telemetry.",
		SupportsClusterFanOut: true,
	},
	DomainMigration: {
		Domain:                DomainMigration,
		Package:               "migration",
		Label:                 "Migration",
		Description:           "Live and offline migration throughput, downtime, and preflight telemetry.",
		SupportsClusterFanOut: true,
	},
	DomainVMware: {
		Domain:                DomainVMware,
		Package:               "vmware",
		Label:                 "VMware",
		Description:           "VMware vSphere / govc / virt-v2v integration telemetry.",
		SupportsClusterFanOut: false,
	},
	DomainProxmox: {
		Domain:                DomainProxmox,
		Package:               "proxmox",
		Label:                 "Proxmox",
		Description:           "Proxmox VE / VMA import and integration telemetry.",
		SupportsClusterFanOut: false,
	},
}

// DomainRegistry returns a defensive copy of the static 9-domain OPERATIONS registry map.
func DomainRegistry() map[Domain]DomainInfo {
	out := make(map[Domain]DomainInfo, len(staticDomainRegistry))
	for k, v := range staticDomainRegistry {
		out[k] = v
	}
	return out
}

// AllDomains returns all 9 canonical OPERATIONS domains in deterministic sorted order.
func AllDomains() []Domain {
	out := make([]Domain, 0, len(staticDomainRegistry))
	for k := range staticDomainRegistry {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// LookupDomain retrieves static metadata for d if it is one of the 9 OPERATIONS domains.
func LookupDomain(d Domain) (DomainInfo, bool) {
	info, ok := staticDomainRegistry[d]
	return info, ok
}

// IsValidDomain reports whether d is registered in the static 9-domain OPERATIONS registry.
func IsValidDomain(d Domain) bool {
	_, ok := staticDomainRegistry[d]
	return ok
}

// SeriesPoint represents a single observed metric sample.
// Value is a pointer so missing observations serialize as null rather than synthetic zeros.
type SeriesPoint struct {
	Timestamp time.Time         `json:"timestamp"`
	Metric    string            `json:"metric"`
	Value     *float64          `json:"value"`
	Unit      string            `json:"unit,omitempty"`
	Labels    map[string]string `json:"labels,omitempty"`
}

// TelemetrySnapshot holds normalized, fail-closed telemetry collected for one OPERATIONS domain.
type TelemetrySnapshot struct {
	Domain        Domain            `json:"domain"`
	NodeID        string            `json:"nodeId"`
	Window        string            `json:"window"`
	SchemaVersion string            `json:"schemaVersion"`
	Availability  AvailabilityState `json:"availability"`
	Reason        string            `json:"reason,omitempty"`
	CollectedAt   time.Time         `json:"collectedAt"`
	Series        []SeriesPoint     `json:"series"`
	Summary       map[string]any    `json:"summary"`
}

// AnalyticsFinding reports a single deterministic finding derived from observed telemetry.
type AnalyticsFinding struct {
	ID             string   `json:"id"`
	Severity       string   `json:"severity"` // info | warning | critical
	Code           string   `json:"code"`
	Title          string   `json:"title"`
	Detail         string   `json:"detail"`
	Metric         string   `json:"metric,omitempty"`
	Observed       *float64 `json:"observed,omitempty"`
	Threshold      *float64 `json:"threshold,omitempty"`
	Recommendation string   `json:"recommendation,omitempty"`
}

// AnalyticsReport contains deterministic findings and summary metadata derived from a snapshot.
type AnalyticsReport struct {
	Domain        Domain             `json:"domain"`
	NodeID        string             `json:"nodeId"`
	Window        string             `json:"window"`
	SchemaVersion string             `json:"schemaVersion"`
	Availability  AvailabilityState  `json:"availability"`
	Reason        string             `json:"reason,omitempty"`
	GeneratedAt   time.Time          `json:"generatedAt"`
	Findings      []AnalyticsFinding `json:"findings"`
	Summary       map[string]any     `json:"summary"`
}

// CollectRequest specifies target domain, node scope, window, and anti-loop flags for collection.
type CollectRequest struct {
	Domain       Domain    `json:"domain"`
	NodeID       string    `json:"nodeId,omitempty"`
	Window       string    `json:"window,omitempty"`
	LocalOnly    bool      `json:"localOnly,omitempty"`
	ForceRefresh bool      `json:"forceRefresh,omitempty"`
	Since        time.Time `json:"since,omitempty"`
	Until        time.Time `json:"until,omitempty"`
}

// Collector collects live domain telemetry and performs deterministic analysis on a snapshot.
type Collector interface {
	Collect(ctx context.Context, req CollectRequest) (TelemetrySnapshot, error)
	Analyze(snap TelemetrySnapshot) (AnalyticsReport, error)
}

var (
	// ErrUnknownDomain is returned when referencing a domain outside the 9 OPERATIONS domains.
	ErrUnknownDomain = errors.New("opsanalytics: unknown domain")
	// ErrNilCollector is returned when attempting to register a nil collector.
	ErrNilCollector = errors.New("opsanalytics: collector must not be nil")
	// ErrDuplicateCollector is returned when registering a collector for an already-registered domain.
	ErrDuplicateCollector = errors.New("opsanalytics: collector already registered")
)

// Registry manages domain collectors and coalesces concurrent collections via singleflight
// outside the registry mutex.
type Registry struct {
	mu             sync.RWMutex
	collectors     map[Domain]Collector
	sf             singleflight.Group
	collectTimeout time.Duration
}

// NewRegistry returns an empty Collector registry using the default collect timeout.
func NewRegistry() *Registry {
	return &Registry{
		collectors:     make(map[Domain]Collector, len(staticDomainRegistry)),
		collectTimeout: defaultCollectTimeout,
	}
}

// Register binds a Collector to one of the 9 static OPERATIONS domains.
func (r *Registry) Register(domain Domain, c Collector) error {
	if !IsValidDomain(domain) {
		return fmt.Errorf("%w: %q", ErrUnknownDomain, domain)
	}
	if c == nil {
		return ErrNilCollector
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.collectors[domain]; exists {
		return fmt.Errorf("%w: %q", ErrDuplicateCollector, domain)
	}
	r.collectors[domain] = c
	return nil
}

// Get returns the collector registered for domain, if any.
func (r *Registry) Get(domain Domain) (Collector, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	c, ok := r.collectors[domain]
	return c, ok
}

// RegisteredDomains returns currently registered domain IDs in deterministic sorted order.
func (r *Registry) RegisteredDomains() []Domain {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Domain, 0, len(r.collectors))
	for d := range r.collectors {
		out = append(out, d)
	}
	slices.Sort(out)
	return out
}

// Collect invokes the registered collector for req.Domain, coalescing identical in-flight
// requests via singleflight outside the registry mutex. Missing or failing collectors fail closed
// with UnavailableSnapshot and zero synthetic values.
func (r *Registry) Collect(ctx context.Context, req CollectRequest) (TelemetrySnapshot, error) {
	req = normalizeRequest(req)
	if !IsValidDomain(req.Domain) {
		err := fmt.Errorf("%w: %q", ErrUnknownDomain, req.Domain)
		return UnavailableSnapshot(req.Domain, req.NodeID, req.Window, err.Error()), err
	}
	if ctx == nil {
		ctx = context.Background()
	}

	// Look up collector under RLock and release before singleflight or collector I/O.
	c, ok := r.Get(req.Domain)
	if !ok {
		return UnavailableSnapshot(req.Domain, req.NodeID, req.Window, "collector not registered for domain"), nil
	}

	if req.ForceRefresh {
		return r.execCollect(ctx, c, req)
	}

	key := fmt.Sprintf("%s|%s|%s|%t", req.Domain, req.NodeID, req.Window, req.LocalOnly)
	ch := r.sf.DoChan(key, func() (any, error) {
		timeout := r.collectTimeout
		if timeout <= 0 {
			timeout = defaultCollectTimeout
		}
		// Detach caller cancellation so one disconnected peer cannot abort coalesced waiters.
		cCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
		defer cancel()
		return r.execCollect(cCtx, c, req)
	})

	select {
	case res := <-ch:
		snap, _ := res.Val.(TelemetrySnapshot)
		if res.Err != nil {
			return UnavailableSnapshot(req.Domain, req.NodeID, req.Window, res.Err.Error()), res.Err
		}
		return snap, nil
	case <-ctx.Done():
		return UnavailableSnapshot(req.Domain, req.NodeID, req.Window, ctx.Err().Error()), ctx.Err()
	}
}

func (r *Registry) execCollect(ctx context.Context, c Collector, req CollectRequest) (TelemetrySnapshot, error) {
	snap, err := c.Collect(ctx, req)
	if err != nil {
		return UnavailableSnapshot(req.Domain, req.NodeID, req.Window, err.Error()), err
	}
	return normalizeSnapshot(snap, req), nil
}

// Analyze collects a snapshot and delegates deterministic analysis to the registered collector.
func (r *Registry) Analyze(ctx context.Context, req CollectRequest) (TelemetrySnapshot, AnalyticsReport, error) {
	req = normalizeRequest(req)
	snap, err := r.Collect(ctx, req)
	if err != nil {
		return snap, UnavailableReport(req.Domain, req.NodeID, req.Window, err.Error()), err
	}
	c, ok := r.Get(req.Domain)
	if !ok {
		return snap, UnavailableReport(req.Domain, req.NodeID, req.Window, snap.Reason), nil
	}
	report, err := c.Analyze(snap)
	if err != nil {
		return snap, UnavailableReport(req.Domain, req.NodeID, req.Window, err.Error()), err
	}
	return snap, normalizeReport(report, snap), nil
}

// UnavailableSnapshot constructs a fail-closed snapshot containing zero synthetic data.
func UnavailableSnapshot(domain Domain, nodeID, window, reason string) TelemetrySnapshot {
	return buildEmptySnapshot(domain, nodeID, window, AvailabilityUnavailable, reason)
}

// StandaloneNASnapshot constructs a snapshot indicating a domain does not apply to standalone hosts.
func StandaloneNASnapshot(domain Domain, nodeID, window, reason string) TelemetrySnapshot {
	return buildEmptySnapshot(domain, nodeID, window, AvailabilityStandaloneNA, reason)
}

// UnavailableReport constructs a fail-closed analytics report containing zero synthetic findings.
func UnavailableReport(domain Domain, nodeID, window, reason string) AnalyticsReport {
	if strings.TrimSpace(nodeID) == "" {
		nodeID = defaultNodeID
	}
	if strings.TrimSpace(window) == "" {
		window = defaultWindow
	}
	if strings.TrimSpace(reason) == "" {
		reason = "analytics unavailable"
	}
	return AnalyticsReport{
		Domain:        domain,
		NodeID:        strings.TrimSpace(nodeID),
		Window:        strings.TrimSpace(window),
		SchemaVersion: SchemaVersionV1,
		Availability:  AvailabilityUnavailable,
		Reason:        strings.TrimSpace(reason),
		GeneratedAt:   time.Now().UTC(),
		Findings:      []AnalyticsFinding{},
		Summary:       map[string]any{},
	}
}

// IsLocalOnlyRequest reports whether the inbound HTTP request carries ?local=1 to prevent
// recursive peer-to-peer analytics fan-out across cluster hosts.
func IsLocalOnlyRequest(r *http.Request) bool {
	if r == nil || r.URL == nil {
		return false
	}
	return strings.TrimSpace(r.URL.Query().Get("local")) == "1"
}

// WithLocalOnlyQuery appends or overwrites ?local=1 on rawURL for outbound peer polling.
func WithLocalOnlyQuery(rawURL string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return "", fmt.Errorf("opsanalytics: invalid peer URL: %w", err)
	}
	if u.Scheme == "" || u.Host == "" {
		return "", errors.New("opsanalytics: peer URL must include scheme and host")
	}
	q := u.Query()
	q.Set("local", "1")
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func buildEmptySnapshot(domain Domain, nodeID, window string, state AvailabilityState, reason string) TelemetrySnapshot {
	if strings.TrimSpace(nodeID) == "" {
		nodeID = defaultNodeID
	}
	if strings.TrimSpace(window) == "" {
		window = defaultWindow
	}
	if strings.TrimSpace(reason) == "" {
		reason = "telemetry unavailable"
	}
	return TelemetrySnapshot{
		Domain:        domain,
		NodeID:        strings.TrimSpace(nodeID),
		Window:        strings.TrimSpace(window),
		SchemaVersion: SchemaVersionV1,
		Availability:  state,
		Reason:        strings.TrimSpace(reason),
		CollectedAt:   time.Now().UTC(),
		Series:        []SeriesPoint{},
		Summary:       map[string]any{},
	}
}

func normalizeRequest(req CollectRequest) CollectRequest {
	req.Domain = Domain(strings.TrimSpace(string(req.Domain)))
	req.NodeID = strings.TrimSpace(req.NodeID)
	if req.NodeID == "" {
		req.NodeID = defaultNodeID
	}
	req.Window = strings.TrimSpace(req.Window)
	if req.Window == "" {
		req.Window = defaultWindow
	}
	return req
}

func normalizeSnapshot(snap TelemetrySnapshot, req CollectRequest) TelemetrySnapshot {
	if snap.Domain == "" {
		snap.Domain = req.Domain
	}
	if snap.NodeID == "" {
		snap.NodeID = req.NodeID
	}
	if snap.Window == "" {
		snap.Window = req.Window
	}
	if snap.SchemaVersion == "" {
		snap.SchemaVersion = SchemaVersionV1
	}
	if !snap.Availability.IsValid() {
		snap.Availability = AvailabilityUnavailable
	}
	if snap.CollectedAt.IsZero() {
		snap.CollectedAt = time.Now().UTC()
	} else {
		snap.CollectedAt = snap.CollectedAt.UTC()
	}
	if snap.Series == nil {
		snap.Series = []SeriesPoint{}
	}
	if snap.Summary == nil {
		snap.Summary = map[string]any{}
	}
	return snap
}

func normalizeReport(rep AnalyticsReport, snap TelemetrySnapshot) AnalyticsReport {
	if rep.Domain == "" {
		rep.Domain = snap.Domain
	}
	if rep.NodeID == "" {
		rep.NodeID = snap.NodeID
	}
	if rep.Window == "" {
		rep.Window = snap.Window
	}
	if rep.SchemaVersion == "" {
		rep.SchemaVersion = SchemaVersionV1
	}
	if !rep.Availability.IsValid() {
		rep.Availability = snap.Availability
	}
	if rep.GeneratedAt.IsZero() {
		rep.GeneratedAt = time.Now().UTC()
	} else {
		rep.GeneratedAt = rep.GeneratedAt.UTC()
	}
	if rep.Findings == nil {
		rep.Findings = []AnalyticsFinding{}
	}
	if rep.Summary == nil {
		rep.Summary = map[string]any{}
	}
	return rep
}
