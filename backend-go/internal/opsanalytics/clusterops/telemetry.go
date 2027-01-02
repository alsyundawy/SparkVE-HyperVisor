// Package clusterops implements the OPERATIONS domain collector and analyzer
// for node join/enroll latency, config drift delta, pending patches/CVEs (5m cached),
// rolling upgrade ETA/blast radius, and benchmark regression checks.
package clusterops

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sparkve/sparkved/internal/agent"
	"github.com/sparkve/sparkved/internal/executil"
	"github.com/sparkve/sparkved/internal/opsanalytics"
	"github.com/sparkve/sparkved/internal/reconcile"
	"github.com/sparkve/sparkved/internal/upgrade"
)

const (
	// PatchCacheTTL is the 5-minute TTL for pending package/CVE probes.
	PatchCacheTTL = 5 * time.Minute
	// DefaultBenchmarkRegressionPct flags regressions meeting or exceeding 10%.
	DefaultBenchmarkRegressionPct = 10.0
	maxStateFileBytes             = 1 << 20
)

var (
	joinLatencyRe = regexp.MustCompile(`(?i)(?:enroll_duration_ms|join_latency_ms)\s*[=:]\s*([0-9]+(?:\.[0-9]+)?)`)
	cveIDRe       = regexp.MustCompile(`CVE-\d{4}-\d{4,}`)
)

// JoinEnrollStats captures observed node join/enroll durations in milliseconds.
type JoinEnrollStats struct {
	AvgLatencyMs float64 `json:"avgLatencyMs"`
	MaxLatencyMs float64 `json:"maxLatencyMs"`
	SampleCount  int     `json:"sampleCount"`
}

// ConfigDriftStats summarizes deterministic reconciliation actions between desired and observed state.
type ConfigDriftStats struct {
	ActionCount    int `json:"actionCount"`
	CreateMissing  int `json:"createMissing"`
	StartCount     int `json:"startCount"`
	StopCount      int `json:"stopCount"`
	ResizeCount    int `json:"resizeCount"`
	UnmanagedCount int `json:"unmanagedCount"`
}

// PendingPatchStats captures real pending OS packages and optional CVE count from a 5m-cached hook.
type PendingPatchStats struct {
	PendingPackages int                      `json:"pendingPackages"`
	SecurityUpdates int                      `json:"securityUpdates"`
	CVECount        int                      `json:"cveCount"`
	CVECountKnown   bool                     `json:"cveCountKnown"`
	Packages        []upgrade.PendingPackage `json:"packages,omitempty"`
	CheckedAt       time.Time                `json:"checkedAt"`
}

// RollingUpgradeEstimate captures quorum-safe rolling upgrade order, blast radius, and optional ETA.
type RollingUpgradeEstimate struct {
	Allowed         bool     `json:"allowed"`
	MaxUnavailable  int      `json:"maxUnavailable"`
	NodeCount       int      `json:"nodeCount"`
	NodeOrder       []string `json:"nodeOrder,omitempty"`
	BlastRadiusPct  float64  `json:"blastRadiusPct"`
	PerNodeSec      float64  `json:"perNodeSec,omitempty"`
	EstimatedETASec float64  `json:"estimatedEtaSec,omitempty"`
	ETAAvailable    bool     `json:"etaAvailable"`
	Reason          string   `json:"reason,omitempty"`
}

// BenchmarkSample describes one current vs baseline benchmark measurement.
type BenchmarkSample struct {
	Metric         string  `json:"metric"`
	Current        float64 `json:"current"`
	Baseline       float64 `json:"baseline"`
	HigherIsBetter bool    `json:"higherIsBetter"`
}

// BenchmarkRegression captures computed regression percentage for a single benchmark metric.
type BenchmarkRegression struct {
	Metric        string  `json:"metric"`
	Current       float64 `json:"current"`
	Baseline      float64 `json:"baseline"`
	RegressionPct float64 `json:"regressionPct"`
	Regressed     bool    `json:"regressed"`
}

// PatchCache caches pending package and CVE probe results for PatchCacheTTL (5m).
type PatchCache struct {
	mu      sync.Mutex
	ttl     time.Duration
	val     PendingPatchStats
	valid   bool
	fetched time.Time
}

// NewPatchCache creates a PatchCache with the given TTL (defaults to PatchCacheTTL when <= 0).
func NewPatchCache(ttl time.Duration) *PatchCache {
	if ttl <= 0 {
		ttl = PatchCacheTTL
	}
	return &PatchCache{ttl: ttl}
}

// Get returns a cached PendingPatchStats value when fresh and forceRefresh is false,
// otherwise invokes probe(ctx) and caches successful observations.
func (pc *PatchCache) Get(ctx context.Context, now time.Time, forceRefresh bool, probe func(context.Context) (PendingPatchStats, bool)) (PendingPatchStats, bool) {
	if probe == nil {
		return PendingPatchStats{}, false
	}
	pc.mu.Lock()
	if !forceRefresh && pc.valid && now.Sub(pc.fetched) < pc.ttl {
		out := pc.val
		pc.mu.Unlock()
		return out, true
	}
	pc.mu.Unlock()

	fresh, ok := probe(ctx)
	if !ok {
		return PendingPatchStats{}, false
	}
	if fresh.CheckedAt.IsZero() {
		fresh.CheckedAt = now.UTC()
	}
	pc.mu.Lock()
	pc.val = fresh
	pc.valid = true
	pc.fetched = now
	pc.mu.Unlock()
	return fresh, true
}

// Sources injects real live probes for cluster-ops telemetry.
type Sources struct {
	Mode              func() string
	JoinEnroll        func(ctx context.Context) (JoinEnrollStats, bool)
	ConfigDrift       func(ctx context.Context) (ConfigDriftStats, bool)
	PendingPatches    func(ctx context.Context) (PendingPatchStats, bool)
	ClusterNodes      func(localOnly bool) []upgrade.ClusterNode
	PerNodeUpgradeSec func() float64
	Benchmarks        func(ctx context.Context) ([]BenchmarkSample, bool)
	PatchCacheTTL     time.Duration
	Now               func() time.Time
}

// DefaultSources binds real SparkVE agent, upgrade, reconcile, and bounded read-only CLI probes.
func DefaultSources() Sources {
	return Sources{
		Mode:              func() string { return strings.TrimSpace(os.Getenv("SPARKVE_MODE")) },
		JoinEnroll:        probeJoinEnrollLatency,
		ConfigDrift:       probeConfigDriftFromFile,
		PendingPatches:    probePendingPatchesAndCVEs,
		ClusterNodes:      probeUpgradeClusterNodes,
		PerNodeUpgradeSec: readConfiguredPerNodeUpgradeSec,
		Benchmarks:        probeBenchmarkSamplesFromFile,
		PatchCacheTTL:     PatchCacheTTL,
		Now:               func() time.Time { return time.Now().UTC() },
	}
}

// Collector implements opsanalytics.Collector for opsanalytics.DomainClusterOps.
type Collector struct {
	sources    Sources
	patchCache *PatchCache
}

// NewCollector builds a clusterops Collector filling nil hooks from DefaultSources().
func NewCollector(s Sources) *Collector {
	def := DefaultSources()
	if s.Mode == nil {
		s.Mode = def.Mode
	}
	if s.JoinEnroll == nil {
		s.JoinEnroll = def.JoinEnroll
	}
	if s.ConfigDrift == nil {
		s.ConfigDrift = def.ConfigDrift
	}
	if s.PendingPatches == nil {
		s.PendingPatches = def.PendingPatches
	}
	if s.ClusterNodes == nil {
		s.ClusterNodes = def.ClusterNodes
	}
	if s.PerNodeUpgradeSec == nil {
		s.PerNodeUpgradeSec = def.PerNodeUpgradeSec
	}
	if s.Benchmarks == nil {
		s.Benchmarks = def.Benchmarks
	}
	if s.PatchCacheTTL <= 0 {
		s.PatchCacheTTL = PatchCacheTTL
	}
	if s.Now == nil {
		s.Now = def.Now
	}
	return &Collector{
		sources:    s,
		patchCache: NewPatchCache(s.PatchCacheTTL),
	}
}

var defaultCollector = NewCollector(Sources{})

// CollectClusterOpsTelemetry collects a fail-closed snapshot for opsanalytics.DomainClusterOps.
func CollectClusterOpsTelemetry(ctx context.Context, req opsanalytics.CollectRequest) (opsanalytics.TelemetrySnapshot, error) {
	return defaultCollector.Collect(ctx, req)
}

// Collect gathers live cluster-ops telemetry with zero synthetic fallback values.
func (c *Collector) Collect(ctx context.Context, req opsanalytics.CollectRequest) (opsanalytics.TelemetrySnapshot, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	nodeID := strings.TrimSpace(req.NodeID)
	if nodeID == "" {
		nodeID = "local"
	}
	window := strings.TrimSpace(req.Window)
	if window == "" {
		window = "1h"
	}
	if strings.EqualFold(strings.TrimSpace(c.sources.Mode()), "standalone") {
		return opsanalytics.StandaloneNASnapshot(
			opsanalytics.DomainClusterOps,
			nodeID,
			window,
			"SPARKVE_MODE=standalone; cluster operations analytics not applicable",
		), nil
	}

	now := c.sources.Now().UTC()
	joinStats, joinOK := c.sources.JoinEnroll(ctx)
	driftStats, driftOK := c.sources.ConfigDrift(ctx)
	patchStats, patchOK := c.patchCache.Get(ctx, now, req.ForceRefresh, c.sources.PendingPatches)
	nodes := c.sources.ClusterNodes(req.LocalOnly)
	rolling, rollingOK := ComputeRollingUpgradeEstimate(nodes, c.sources.PerNodeUpgradeSec())
	samples, benchOK := c.sources.Benchmarks(ctx)

	if !joinOK && !driftOK && !patchOK && !rollingOK && !benchOK {
		return opsanalytics.UnavailableSnapshot(
			opsanalytics.DomainClusterOps,
			nodeID,
			window,
			"no cluster-ops telemetry sources available (join latency, drift state, apt/cve, rolling nodes, and benchmark baselines unavailable)",
		), nil
	}

	series := make([]opsanalytics.SeriesPoint, 0, 18)
	summary := make(map[string]any)
	missing := make([]string, 0, 5)

	addMetric := func(name string, val float64, unit string) {
		v := round2(val)
		series = append(series, opsanalytics.SeriesPoint{
			Timestamp: now,
			Metric:    name,
			Value:     &v,
			Unit:      unit,
		})
	}

	if joinOK {
		addMetric("cluster_ops_join_latency_avg_ms", joinStats.AvgLatencyMs, "ms")
		addMetric("cluster_ops_join_latency_max_ms", joinStats.MaxLatencyMs, "ms")
		addMetric("cluster_ops_join_samples", float64(joinStats.SampleCount), "samples")
		summary["joinLatencyAvgMs"] = round2(joinStats.AvgLatencyMs)
		summary["joinLatencyMaxMs"] = round2(joinStats.MaxLatencyMs)
		summary["joinSampleCount"] = joinStats.SampleCount
	} else {
		missing = append(missing, "join_latency")
	}

	if driftOK {
		addMetric("cluster_ops_config_drift_actions", float64(driftStats.ActionCount), "actions")
		addMetric("cluster_ops_config_drift_missing", float64(driftStats.CreateMissing), "vms")
		addMetric("cluster_ops_config_drift_resize", float64(driftStats.ResizeCount), "vms")
		addMetric("cluster_ops_config_drift_unmanaged", float64(driftStats.UnmanagedCount), "vms")
		summary["configDriftActions"] = driftStats.ActionCount
		summary["configDriftMissing"] = driftStats.CreateMissing
		summary["configDriftResize"] = driftStats.ResizeCount
		summary["configDriftUnmanaged"] = driftStats.UnmanagedCount
	} else {
		missing = append(missing, "config_drift")
	}

	if patchOK {
		addMetric("cluster_ops_pending_packages", float64(patchStats.PendingPackages), "packages")
		addMetric("cluster_ops_pending_security_updates", float64(patchStats.SecurityUpdates), "packages")
		summary["pendingPackages"] = patchStats.PendingPackages
		summary["securityUpdates"] = patchStats.SecurityUpdates
		summary["cveCountKnown"] = patchStats.CVECountKnown
		summary["patchesCheckedAt"] = patchStats.CheckedAt.UTC().Format(time.RFC3339)
		if patchStats.CVECountKnown {
			addMetric("cluster_ops_pending_cve_count", float64(patchStats.CVECount), "cves")
			summary["pendingCveCount"] = patchStats.CVECount
		}
	} else {
		missing = append(missing, "pending_patches")
	}

	if rollingOK {
		allowed := 0.0
		if rolling.Allowed {
			allowed = 1.0
		}
		addMetric("cluster_ops_rolling_upgrade_allowed", allowed, "bool")
		addMetric("cluster_ops_rolling_upgrade_max_unavailable", float64(rolling.MaxUnavailable), "nodes")
		addMetric("cluster_ops_rolling_upgrade_blast_radius_pct", rolling.BlastRadiusPct, "%")
		summary["rollingUpgradeAllowed"] = rolling.Allowed
		summary["rollingUpgradeMaxUnavailable"] = rolling.MaxUnavailable
		summary["rollingUpgradeBlastRadiusPct"] = round2(rolling.BlastRadiusPct)
		summary["rollingUpgradeOrder"] = rolling.NodeOrder
		summary["rollingUpgradeEtaAvailable"] = rolling.ETAAvailable
		if rolling.Reason != "" {
			summary["rollingUpgradeReason"] = rolling.Reason
		}
		if rolling.ETAAvailable {
			addMetric("cluster_ops_rolling_upgrade_eta_sec", rolling.EstimatedETASec, "s")
			summary["rollingUpgradeEtaSec"] = round2(rolling.EstimatedETASec)
		}
	} else {
		missing = append(missing, "rolling_upgrade")
	}

	if benchOK && len(samples) > 0 {
		regs := EvaluateBenchmarkRegressions(samples, DefaultBenchmarkRegressionPct)
		regCount := 0
		maxPct := 0.0
		regNames := make([]string, 0)
		for _, r := range regs {
			if r.RegressionPct > maxPct {
				maxPct = r.RegressionPct
			}
			if r.Regressed {
				regCount++
				regNames = append(regNames, r.Metric)
			}
		}
		addMetric("cluster_ops_benchmark_regressions", float64(regCount), "benchmarks")
		addMetric("cluster_ops_benchmark_max_regression_pct", maxPct, "%")
		summary["benchmarkRegressions"] = regCount
		summary["benchmarkMaxRegressionPct"] = round2(maxPct)
		if len(regNames) > 0 {
			summary["regressedBenchmarks"] = regNames
		}
	} else {
		missing = append(missing, "benchmarks")
	}

	avail := opsanalytics.AvailabilityAvailable
	reason := ""
	if len(missing) > 0 {
		avail = opsanalytics.AvailabilityDegraded
		reason = "partial telemetry; missing sources: " + strings.Join(missing, ", ")
	}
	return opsanalytics.TelemetrySnapshot{
		Domain:        opsanalytics.DomainClusterOps,
		NodeID:        nodeID,
		Window:        window,
		SchemaVersion: opsanalytics.SchemaVersionV1,
		Availability:  avail,
		Reason:        reason,
		CollectedAt:   now,
		Series:        series,
		Summary:       summary,
	}, nil
}

// ComputeConfigDrift wraps internal/reconcile.Plan to count real desired-vs-observed drift actions.
func ComputeConfigDrift(desired []reconcile.DesiredSpec, observed []reconcile.ObservedState) ConfigDriftStats {
	actions := reconcile.Plan(desired, observed)
	stats := ConfigDriftStats{ActionCount: len(actions)}
	for _, a := range actions {
		switch a.Kind {
		case reconcile.ActionCreateMissing:
			stats.CreateMissing++
		case reconcile.ActionStart:
			stats.StartCount++
		case reconcile.ActionStop:
			stats.StopCount++
		case reconcile.ActionResize:
			stats.ResizeCount++
		case reconcile.ActionReportUnknown:
			stats.UnmanagedCount++
		}
	}
	return stats
}

// ComputeRollingUpgradeEstimate builds a quorum-safe rolling plan and blast radius.
// EstimatedETASec is computed only when perNodeSec > 0 (never guessed).
func ComputeRollingUpgradeEstimate(nodes []upgrade.ClusterNode, perNodeSec float64) (RollingUpgradeEstimate, bool) {
	if len(nodes) == 0 {
		return RollingUpgradeEstimate{}, false
	}
	plan := upgrade.BuildRollingPlan(nodes)
	blast := (float64(plan.MaxUnavailable) / float64(len(nodes))) * 100.0
	if blast > 100 {
		blast = 100
	}
	est := RollingUpgradeEstimate{
		Allowed:        plan.Allowed,
		MaxUnavailable: plan.MaxUnavailable,
		NodeCount:      len(nodes),
		NodeOrder:      plan.Order,
		BlastRadiusPct: blast,
		Reason:         plan.Reason,
	}
	if perNodeSec > 0 {
		est.PerNodeSec = perNodeSec
		est.EstimatedETASec = float64(len(nodes)) * perNodeSec
		est.ETAAvailable = true
	}
	return est, true
}

// EvaluateBenchmarkRegressions compares current vs baseline values using maxRegressionPct.
func EvaluateBenchmarkRegressions(samples []BenchmarkSample, maxRegressionPct float64) []BenchmarkRegression {
	if maxRegressionPct <= 0 {
		maxRegressionPct = DefaultBenchmarkRegressionPct
	}
	out := make([]BenchmarkRegression, 0, len(samples))
	for _, s := range samples {
		if s.Baseline <= 0 {
			continue
		}
		var regPct float64
		if s.HigherIsBetter {
			regPct = ((s.Baseline - s.Current) / s.Baseline) * 100.0
		} else {
			regPct = ((s.Current - s.Baseline) / s.Baseline) * 100.0
		}
		if regPct < 0 {
			regPct = 0
		}
		out = append(out, BenchmarkRegression{
			Metric:        s.Metric,
			Current:       s.Current,
			Baseline:      s.Baseline,
			RegressionPct: round2(regPct),
			Regressed:     regPct >= maxRegressionPct,
		})
	}
	return out
}

// ParseJoinLatencyJournal extracts real join/enroll latency samples (ms) from journal text.
func ParseJoinLatencyJournal(raw string) (JoinEnrollStats, bool) {
	var sum, maxVal float64
	count := 0
	for _, m := range joinLatencyRe.FindAllStringSubmatch(raw, -1) {
		if len(m) < 2 {
			continue
		}
		v, err := strconv.ParseFloat(m[1], 64)
		if err != nil || v < 0 {
			continue
		}
		sum += v
		if count == 0 || v > maxVal {
			maxVal = v
		}
		count++
	}
	if count == 0 {
		return JoinEnrollStats{}, false
	}
	return JoinEnrollStats{
		AvgLatencyMs: sum / float64(count),
		MaxLatencyMs: maxVal,
		SampleCount:  count,
	}, true
}

// CountUniqueCVEs counts distinct CVE-YYYY-NNNN+ identifiers in probe output.
func CountUniqueCVEs(raw string) int {
	matches := cveIDRe.FindAllString(strings.ToUpper(raw), -1)
	if len(matches) == 0 {
		return 0
	}
	seen := make(map[string]bool, len(matches))
	for _, id := range matches {
		seen[id] = true
	}
	return len(seen)
}

func probeJoinEnrollLatency(ctx context.Context) (JoinEnrollStats, bool) {
	out, err := executil.RunBoundedProbeErr(ctx, 3*time.Second, "journalctl", "-u", "sparkved", "-n", "500", "--no-pager", "-q")
	if err != nil || strings.TrimSpace(out) == "" {
		return JoinEnrollStats{}, false
	}
	return ParseJoinLatencyJournal(out)
}

func probeConfigDriftFromFile(_ context.Context) (ConfigDriftStats, bool) {
	path := strings.TrimSpace(os.Getenv("SPARKVE_RECONCILE_STATE_FILE"))
	if path == "" {
		return ConfigDriftStats{}, false
	}
	raw, err := readBoundedJSONFile(path)
	if err != nil {
		return ConfigDriftStats{}, false
	}
	var payload struct {
		Desired  []reconcile.DesiredSpec   `json:"desired"`
		Observed []reconcile.ObservedState `json:"observed"`
	}
	if json.Unmarshal(raw, &payload) != nil {
		return ConfigDriftStats{}, false
	}
	return ComputeConfigDrift(payload.Desired, payload.Observed), true
}

func probePendingPatchesAndCVEs(ctx context.Context) (PendingPatchStats, bool) {
	pkgs, err := upgrade.ProbePendingPackages(ctx)
	if err != nil {
		return PendingPatchStats{}, false
	}
	sec := 0
	for _, p := range pkgs {
		if strings.Contains(strings.ToLower(p.Archive), "security") {
			sec++
		}
	}
	stats := PendingPatchStats{
		PendingPackages: len(pkgs),
		SecurityUpdates: sec,
		Packages:        pkgs,
		CheckedAt:       time.Now().UTC(),
	}
	if cveOut, cveErr := executil.RunBoundedProbeErr(ctx, 5*time.Second, "debsecan", "--format=simple"); cveErr == nil {
		stats.CVECount = CountUniqueCVEs(cveOut)
		stats.CVECountKnown = true
	}
	return stats, true
}

func probeUpgradeClusterNodes(localOnly bool) []upgrade.ClusterNode {
	quorum := agent.ProbeCorosyncQuorum()
	disc := agent.DiscoverHost()
	var nodes []upgrade.ClusterNode
	if disc.Hostname != "" {
		nodes = append(nodes, upgrade.ClusterNode{
			ID:       disc.Hostname,
			IsLeader: false,
			Quorate:  quorum.Available && quorum.Quorate,
		})
	}
	if !localOnly {
		seen := make(map[string]bool, 1)
		if disc.Hostname != "" {
			seen[strings.ToLower(disc.Hostname)] = true
		}
		for _, p := range agent.ProbePeerNodes() {
			id := strings.TrimSpace(p.Hostname)
			if id == "" {
				id = strings.TrimSpace(p.ID)
			}
			key := strings.ToLower(id)
			if id == "" || seen[key] {
				continue
			}
			seen[key] = true
			nodes = append(nodes, upgrade.ClusterNode{
				ID:       id,
				IsLeader: strings.EqualFold(p.Role, "leader"),
				Quorate:  strings.EqualFold(p.HAState, "quorate") || strings.EqualFold(p.Status, "online"),
			})
		}
	}
	if !quorum.Available && len(nodes) <= 1 {
		return nil
	}
	return nodes
}

func readConfiguredPerNodeUpgradeSec() float64 {
	raw := strings.TrimSpace(os.Getenv("SPARKVE_UPGRADE_NODE_SEC"))
	if raw == "" {
		return 0
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil || v <= 0 {
		return 0
	}
	return v
}

func probeBenchmarkSamplesFromFile(_ context.Context) ([]BenchmarkSample, bool) {
	path := strings.TrimSpace(os.Getenv("SPARKVE_BENCHMARK_BASELINE_FILE"))
	if path == "" {
		return nil, false
	}
	raw, err := readBoundedJSONFile(path)
	if err != nil {
		return nil, false
	}
	var samples []BenchmarkSample
	if json.Unmarshal(raw, &samples) != nil || len(samples) == 0 {
		return nil, false
	}
	return samples, true
}

func readBoundedJSONFile(rawPath string) ([]byte, error) {
	s := strings.TrimSpace(rawPath)
	if s == "" || strings.ContainsRune(s, 0) || strings.Contains(s, "..") {
		return nil, errors.New("invalid state file path")
	}
	cleaned := filepath.Clean(s)
	if !filepath.IsAbs(cleaned) {
		return nil, errors.New("state file path must be absolute")
	}
	root, err := os.OpenRoot(filepath.Dir(cleaned))
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	f, err := root.Open(filepath.Base(cleaned))
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil, errors.New("state file must be a regular file")
	}
	data, err := io.ReadAll(io.LimitReader(f, maxStateFileBytes+1))
	if err != nil || int64(len(data)) > maxStateFileBytes {
		return nil, errors.New("state file read failed or exceeded limit")
	}
	return data, nil
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}
