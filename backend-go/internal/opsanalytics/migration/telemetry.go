// Package migration implements the OPERATIONS domain collector and performance
// analyzer for live, storage, and offline VM migration telemetry.
package migration

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/sparkve/sparkved/internal/opsanalytics"
)

const (
	maxJobSummaries = 32
	// dirtyRateRatioThreshold flags dirty-page rates consuming >= 80% of transfer throughput.
	dirtyRateRatioThreshold = 0.80
	// linkUtilizationThreshold flags transfers running near declared network or storage limits.
	linkUtilizationThreshold = 0.85
)

// Job captures observed telemetry for a single active or historical migration job.
// Optional numeric observations use pointers so absent probes are never coerced to zero.
type Job struct {
	ID                   string     `json:"id"`
	VMID                 string     `json:"vmId"`
	VMName               string     `json:"vmName,omitempty"`
	SourceNode           string     `json:"sourceNode,omitempty"`
	TargetNode           string     `json:"targetNode,omitempty"`
	Mode                 string     `json:"mode"`  // live | offline | storage | rbd
	State                string     `json:"state"` // active | completed | aborted | failed | queued
	ProgressPct          *float64   `json:"progressPct,omitempty"`
	TotalBytes           uint64     `json:"totalBytes,omitempty"`
	TransferredBytes     uint64     `json:"transferredBytes,omitempty"`
	RemainingBytes       uint64     `json:"remainingBytes,omitempty"`
	ThroughputMBps       *float64   `json:"throughputMbps,omitempty"`
	DirtyRateMBps        *float64   `json:"dirtyRateMbps,omitempty"`
	PreCopyIterations    *int       `json:"preCopyIterations,omitempty"`
	SwitchoverDowntimeMs *float64   `json:"switchoverDowntimeMs,omitempty"`
	DurationSeconds      *float64   `json:"durationSeconds,omitempty"`
	NetworkBandwidthMBps *float64   `json:"networkBandwidthMbps,omitempty"`
	DiskWriteMBps        *float64   `json:"diskWriteMbps,omitempty"`
	FailureReason        string     `json:"failureReason,omitempty"`
	StartedAt            time.Time  `json:"startedAt,omitempty"`
	CompletedAt          *time.Time `json:"completedAt,omitempty"`
}

// Payload is the raw snapshot returned by an injectable migration telemetry source.
// Jobs must be non-nil to indicate a live query succeeded (an empty non-nil slice means zero jobs).
type Payload struct {
	Jobs                []Job    `json:"jobs"`
	LinkCapacityMBps    *float64 `json:"linkCapacityMbps,omitempty"`
	StorageCapacityMBps *float64 `json:"storageCapacityMbps,omitempty"`
	Partial             bool     `json:"partial,omitempty"`
	Warnings            []string `json:"warnings,omitempty"`
}

// ProbeFunc fetches real migration job telemetry from libvirt/QEMU/RBD or persisted job records.
type ProbeFunc func(ctx context.Context) (Payload, error)

// Sources injects live migration telemetry hooks so unit tests run deterministically
// without mocking or fabricating production metrics.
type Sources struct {
	Probe ProbeFunc
	Now   func() time.Time
}

// ErrNotConfigured is returned by DefaultSources until a live migration source is wired.
var ErrNotConfigured = errors.New("migration telemetry source not configured")

// DefaultSources returns fail-closed defaults that report unavailable telemetry.
func DefaultSources() Sources {
	return Sources{
		Probe: func(_ context.Context) (Payload, error) {
			return Payload{}, ErrNotConfigured
		},
		Now: func() time.Time { return time.Now().UTC() },
	}
}

// Collector implements opsanalytics.Collector for opsanalytics.DomainMigration.
type Collector struct {
	sources Sources
}

var _ opsanalytics.Collector = (*Collector)(nil)

// NewCollector builds a migration Collector using s, filling nil hooks from DefaultSources().
func NewCollector(s Sources) *Collector {
	def := DefaultSources()
	if s.Probe == nil {
		s.Probe = def.Probe
	}
	if s.Now == nil {
		s.Now = def.Now
	}
	return &Collector{sources: s}
}

var defaultCollector = NewCollector(Sources{})

// CollectMigrationTelemetry collects a fail-closed snapshot for opsanalytics.DomainMigration.
func CollectMigrationTelemetry(ctx context.Context, req opsanalytics.CollectRequest) (opsanalytics.TelemetrySnapshot, error) {
	return defaultCollector.Collect(ctx, req)
}

func finiteFloat(v *float64) (float64, bool) {
	if v == nil || math.IsNaN(*v) || math.IsInf(*v, 0) {
		return 0, false
	}
	return *v, true
}

func finiteNonNeg(v *float64) (float64, bool) {
	f, ok := finiteFloat(v)
	if !ok || f < 0 {
		return 0, false
	}
	return f, true
}

func makePoint(ts time.Time, metric string, val float64, unit string) opsanalytics.SeriesPoint {
	v := val
	return opsanalytics.SeriesPoint{
		Timestamp: ts,
		Metric:    metric,
		Value:     &v,
		Unit:      unit,
	}
}

// classifyJobBottleneck deterministically classifies the primary bottleneck for a migration job.
// Returns "unknown" when insufficient observations exist (never guesses).
func classifyJobBottleneck(job Job, defaultLinkCap, defaultDiskCap *float64) string {
	tp, hasTP := finiteNonNeg(job.ThroughputMBps)
	dr, hasDR := finiteNonNeg(job.DirtyRateMBps)
	if !hasTP && !hasDR {
		return "unknown"
	}
	if hasTP && hasDR && tp > 0 && dr >= tp*dirtyRateRatioThreshold {
		return "dirty_rate"
	}
	if hasTP && hasDR && tp == 0 && dr > 0 {
		return "dirty_rate"
	}
	linkCap, hasLink := finiteNonNeg(job.NetworkBandwidthMBps)
	if !hasLink {
		linkCap, hasLink = finiteNonNeg(defaultLinkCap)
	}
	diskCap, hasDisk := finiteNonNeg(job.DiskWriteMBps)
	if !hasDisk {
		diskCap, hasDisk = finiteNonNeg(defaultDiskCap)
	}
	if hasTP && hasLink && linkCap > 0 && hasDisk && diskCap > 0 {
		netUtil := tp / linkCap
		diskUtil := tp / diskCap
		if netUtil >= linkUtilizationThreshold && netUtil >= diskUtil {
			return "network"
		}
		if diskUtil >= linkUtilizationThreshold && diskUtil > netUtil {
			return "disk"
		}
		return "balanced"
	}
	if hasTP && hasLink && linkCap > 0 {
		if tp/linkCap >= linkUtilizationThreshold {
			return "network"
		}
		return "balanced"
	}
	if hasTP && hasDisk && diskCap > 0 {
		if tp/diskCap >= linkUtilizationThreshold {
			return "disk"
		}
		return "balanced"
	}
	if hasTP && hasDR && tp > 0 {
		return "balanced"
	}
	return "unknown"
}

type jobSummary struct {
	ID                   string   `json:"id"`
	VMID                 string   `json:"vmId"`
	VMName               string   `json:"vmName,omitempty"`
	SourceNode           string   `json:"sourceNode,omitempty"`
	TargetNode           string   `json:"targetNode,omitempty"`
	Mode                 string   `json:"mode"`
	State                string   `json:"state"`
	ThroughputMBps       *float64 `json:"throughputMbps,omitempty"`
	DirtyRateMBps        *float64 `json:"dirtyRateMbps,omitempty"`
	PreCopyIterations    *int     `json:"preCopyIterations,omitempty"`
	SwitchoverDowntimeMs *float64 `json:"switchoverDowntimeMs,omitempty"`
	ETASeconds           *float64 `json:"etaSeconds,omitempty"`
	Bottleneck           string   `json:"bottleneck"`
}

// Collect probes live migration telemetry and normalizes it into an opsanalytics.TelemetrySnapshot.
func (c *Collector) Collect(ctx context.Context, req opsanalytics.CollectRequest) (opsanalytics.TelemetrySnapshot, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return opsanalytics.UnavailableSnapshot(opsanalytics.DomainMigration, req.NodeID, req.Window, err.Error()), nil
	}
	nodeID := strings.TrimSpace(req.NodeID)
	if nodeID == "" {
		nodeID = "local"
	}
	window := strings.TrimSpace(req.Window)
	if window == "" {
		window = "1h"
	}

	payload, err := c.sources.Probe(ctx)
	if err != nil {
		return opsanalytics.UnavailableSnapshot(opsanalytics.DomainMigration, nodeID, window, err.Error()), nil
	}
	if payload.Jobs == nil {
		return opsanalytics.UnavailableSnapshot(opsanalytics.DomainMigration, nodeID, window, "migration telemetry payload contains no job dataset"), nil
	}

	now := c.sources.Now().UTC()
	var (
		activeCount, completedCount, abortedCount, failedCount, queuedCount int
		nonConvergingCount, activeObservedConvergence                       int
		missingActiveTelemetry                                              bool
		tpSum, tpMax                                                        float64
		tpCount                                                             int
		drSum, drMax                                                        float64
		drCount                                                             int
		iterSum, iterMax                                                    float64
		iterCount                                                           int
		dtSum, dtMax                                                        float64
		dtCount                                                             int
		durSum                                                              float64
		durCount                                                            int
		remainingBytesTotal                                                 uint64
		hasRemainingBytes                                                   bool
		etaMax                                                              float64
		hasETA                                                              bool
		bottleneckCounts                                                    = map[string]int{}
	)

	// Sort deterministically (newest first, then ID) without mutating caller slice.
	jobs := make([]Job, len(payload.Jobs))
	copy(jobs, payload.Jobs)
	slices.SortFunc(jobs, func(a, b Job) int {
		if !a.StartedAt.Equal(b.StartedAt) {
			if a.StartedAt.After(b.StartedAt) {
				return -1
			}
			return 1
		}
		return strings.Compare(a.ID, b.ID)
	})

	summaries := make([]jobSummary, 0, min(len(jobs), maxJobSummaries))
	for _, job := range jobs {
		state := strings.ToLower(strings.TrimSpace(job.State))
		switch state {
		case "active", "running":
			activeCount++
		case "completed", "succeeded":
			completedCount++
		case "aborted", "cancelled", "canceled":
			abortedCount++
		case "failed", "error":
			failedCount++
		case "queued", "pending":
			queuedCount++
		}

		tp, hasTP := finiteNonNeg(job.ThroughputMBps)
		if hasTP {
			tpSum += tp
			tpCount++
			if tpCount == 1 || tp > tpMax {
				tpMax = tp
			}
		}
		dr, hasDR := finiteNonNeg(job.DirtyRateMBps)
		if hasDR {
			drSum += dr
			drCount++
			if drCount == 1 || dr > drMax {
				drMax = dr
			}
		}
		if job.PreCopyIterations != nil && *job.PreCopyIterations >= 0 {
			iv := float64(*job.PreCopyIterations)
			iterSum += iv
			iterCount++
			if iterCount == 1 || iv > iterMax {
				iterMax = iv
			}
		}
		dt, hasDT := finiteNonNeg(job.SwitchoverDowntimeMs)
		if hasDT {
			dtSum += dt
			dtCount++
			if dtCount == 1 || dt > dtMax {
				dtMax = dt
			}
		}
		dur, hasDur := finiteNonNeg(job.DurationSeconds)
		if hasDur {
			durSum += dur
			durCount++
		}

		var jobETA *float64
		if state == "active" || state == "running" {
			if !hasTP {
				missingActiveTelemetry = true
			}
			if job.RemainingBytes > 0 || (job.TotalBytes > 0 && job.TransferredBytes <= job.TotalBytes) {
				rem := job.RemainingBytes
				if rem == 0 && job.TotalBytes > 0 && job.TransferredBytes < job.TotalBytes {
					rem = job.TotalBytes - job.TransferredBytes
				}
				if rem > 0 {
					remainingBytesTotal += rem
					hasRemainingBytes = true
				}
				if hasTP && hasDR {
					activeObservedConvergence++
					netMBps := tp - dr
					if netMBps <= 0 {
						nonConvergingCount++
					} else if rem > 0 {
						eta := (float64(rem) / (1024.0 * 1024.0)) / netMBps
						if !math.IsNaN(eta) && !math.IsInf(eta, 0) {
							jobETA = &eta
							if !hasETA || eta > etaMax {
								etaMax = eta
								hasETA = true
							}
						}
					}
				} else if hasTP && tp > 0 && rem > 0 {
					eta := (float64(rem) / (1024.0 * 1024.0)) / tp
					if !math.IsNaN(eta) && !math.IsInf(eta, 0) {
						jobETA = &eta
						if !hasETA || eta > etaMax {
							etaMax = eta
							hasETA = true
						}
					}
				}
			}
		}

		bn := classifyJobBottleneck(job, payload.LinkCapacityMBps, payload.StorageCapacityMBps)
		if bn != "unknown" {
			bottleneckCounts[bn]++
		}

		if len(summaries) < maxJobSummaries {
			js := jobSummary{
				ID:                job.ID,
				VMID:              job.VMID,
				VMName:            job.VMName,
				SourceNode:        job.SourceNode,
				TargetNode:        job.TargetNode,
				Mode:              strings.ToLower(strings.TrimSpace(job.Mode)),
				State:             state,
				PreCopyIterations: job.PreCopyIterations,
				ETASeconds:        jobETA,
				Bottleneck:        bn,
			}
			if hasTP {
				v := tp
				js.ThroughputMBps = &v
			}
			if hasDR {
				v := dr
				js.DirtyRateMBps = &v
			}
			if hasDT {
				v := dt
				js.SwitchoverDowntimeMs = &v
			}
			summaries = append(summaries, js)
		}
	}

	series := make([]opsanalytics.SeriesPoint, 0, 20)
	series = append(series,
		makePoint(now, "migration_jobs_total", float64(len(jobs)), "count"),
		makePoint(now, "migration_jobs_active", float64(activeCount), "count"),
		makePoint(now, "migration_jobs_completed", float64(completedCount), "count"),
		makePoint(now, "migration_jobs_aborted", float64(abortedCount), "count"),
		makePoint(now, "migration_jobs_failed", float64(failedCount), "count"),
	)
	terminal := completedCount + abortedCount + failedCount
	if terminal > 0 {
		series = append(series,
			makePoint(now, "migration_success_ratio", float64(completedCount)/float64(terminal), "ratio"),
			makePoint(now, "migration_abort_ratio", float64(abortedCount+failedCount)/float64(terminal), "ratio"),
		)
	}
	if tpCount > 0 {
		series = append(series,
			makePoint(now, "migration_throughput_mbps_avg", tpSum/float64(tpCount), "MB/s"),
			makePoint(now, "migration_throughput_mbps_max", tpMax, "MB/s"),
		)
	}
	if drCount > 0 {
		series = append(series,
			makePoint(now, "migration_dirty_rate_mbps_avg", drSum/float64(drCount), "MB/s"),
			makePoint(now, "migration_dirty_rate_mbps_max", drMax, "MB/s"),
		)
	}
	if iterCount > 0 {
		series = append(series,
			makePoint(now, "migration_precopy_iterations_avg", iterSum/float64(iterCount), "count"),
			makePoint(now, "migration_precopy_iterations_max", iterMax, "count"),
		)
	}
	if dtCount > 0 {
		series = append(series,
			makePoint(now, "migration_switchover_downtime_ms_avg", dtSum/float64(dtCount), "ms"),
			makePoint(now, "migration_switchover_downtime_ms_max", dtMax, "ms"),
		)
	}
	if durCount > 0 {
		series = append(series, makePoint(now, "migration_duration_seconds_avg", durSum/float64(durCount), "s"))
	}
	if hasRemainingBytes {
		series = append(series, makePoint(now, "migration_remaining_bytes_total", float64(remainingBytesTotal), "bytes"))
	}
	if hasETA {
		series = append(series, makePoint(now, "migration_eta_seconds_max", etaMax, "s"))
	}
	if activeObservedConvergence > 0 {
		series = append(series, makePoint(now, "migration_non_converging_active", float64(nonConvergingCount), "count"))
	}
	if linkCap, ok := finiteNonNeg(payload.LinkCapacityMBps); ok {
		series = append(series, makePoint(now, "migration_link_capacity_mbps", linkCap, "MB/s"))
	}
	if diskCap, ok := finiteNonNeg(payload.StorageCapacityMBps); ok {
		series = append(series, makePoint(now, "migration_storage_capacity_mbps", diskCap, "MB/s"))
	}

	// Deterministic dominant bottleneck selection (dirty_rate > network > disk > balanced).
	bottleneckHint := "unknown"
	for _, candidate := range []string{"dirty_rate", "network", "disk", "balanced"} {
		if bottleneckCounts[candidate] > 0 {
			bottleneckHint = candidate
			break
		}
	}

	warnings := make([]string, 0, len(payload.Warnings)+1)
	warnings = append(warnings, payload.Warnings...)
	if missingActiveTelemetry {
		warnings = append(warnings, "one or more active migration jobs missing throughput telemetry")
	}

	availability := opsanalytics.AvailabilityAvailable
	reason := ""
	if payload.Partial || len(warnings) > 0 {
		availability = opsanalytics.AvailabilityDegraded
		if len(warnings) > 0 {
			reason = strings.Join(warnings, "; ")
		} else {
			reason = "partial migration telemetry collected"
		}
	}

	summary := map[string]any{
		"totalJobs":          len(jobs),
		"activeCount":        activeCount,
		"completedCount":     completedCount,
		"abortedCount":       abortedCount,
		"failedCount":        failedCount,
		"queuedCount":        queuedCount,
		"nonConvergingCount": nonConvergingCount,
		"bottleneckHint":     bottleneckHint,
		"bottleneckCounts":   bottleneckCounts,
		"jobs":               summaries,
		"truncated":          len(jobs) > maxJobSummaries,
	}
	if hasETA {
		summary["etaSecondsMax"] = etaMax
	}
	if len(warnings) > 0 {
		summary["warnings"] = warnings
	}
	if reason == "" && len(jobs) == 0 {
		reason = "no active or historical migrations recorded"
	}

	return opsanalytics.TelemetrySnapshot{
		Domain:        opsanalytics.DomainMigration,
		NodeID:        nodeID,
		Window:        window,
		SchemaVersion: opsanalytics.SchemaVersionV1,
		Availability:  availability,
		Reason:        reason,
		CollectedAt:   now,
		Series:        series,
		Summary:       summary,
	}, nil
}

// String helper for debug/logging contexts.
func (j Job) String() string {
	return fmt.Sprintf("%s(%s:%s)", j.ID, j.VMID, j.State)
}
