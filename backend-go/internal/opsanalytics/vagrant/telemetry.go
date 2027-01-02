// Package vagrant implements the OPERATIONS domain collector and health analyzer
// for Vagrant managed VM environments via sparkved-helper with strict host-path scrubbing.
package vagrant

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"

	"github.com/sparkve/sparkved/internal/helperclient"
	"github.com/sparkve/sparkved/internal/helperproto"
	"github.com/sparkve/sparkved/internal/opsanalytics"
)

const bytesPerGiB = 1024.0 * 1024.0 * 1024.0

var (
	vagrantIDRe  = regexp.MustCompile(`^[a-f0-9]{6,12}$`)
	posixPathRe  = regexp.MustCompile(`(?m)(^|[\s'":=,(])(/[A-Za-z0-9._-]+(?:/[A-Za-z0-9._-]*)+)`)
	homePathRe   = regexp.MustCompile(`(?m)(^|[\s'":=,(])(~/[A-Za-z0-9._/-]*)`)
	windowsPathR = regexp.MustCompile(`[A-Za-z]:\\[^\s'"|,;)]+`)
)

// InventoryExtras supplies optional box-staleness and reclaimable disk measurements
// when an authoritative disk/box probe is available alongside `vagrant global-status`.
type InventoryExtras struct {
	TotalBoxes       int   `json:"totalBoxes"`
	StaleBoxes       int   `json:"staleBoxes"`
	OrphanVMs        int   `json:"orphanVms"`
	ReclaimableBytes int64 `json:"reclaimableBytes"`
	HasReclaimable   bool  `json:"hasReclaimable"`
}

// Sources injects live Vagrant probes so unit tests run deterministically
// without mocking or fabricating data in production code.
type Sources struct {
	Probe  func(ctx context.Context) (string, error)
	Extras func(ctx context.Context) (InventoryExtras, bool, error)
	Now    func() time.Time
}

// DefaultSources routes local Vagrant probing through sparkved-helper (MethodOrchProbe).
func DefaultSources() Sources {
	return Sources{
		Probe: defaultHelperProbe,
		Now:   func() time.Time { return time.Now().UTC() },
	}
}

type vagrantProbeResponse struct {
	Kind   string `json:"kind"`
	Output string `json:"output"`
}

func defaultHelperProbe(ctx context.Context) (string, error) {
	var resp vagrantProbeResponse
	params := helperproto.OrchProbeParams{Kind: "vagrant"}
	if err := helperclient.New("", 0).Call(ctx, helperproto.MethodOrchProbe, params, &resp); err != nil {
		return "", err
	}
	return ScrubPaths(resp.Output), nil
}

// EnvSummary stores path-scrubbed metadata for a single Vagrant environment entry.
type EnvSummary struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Provider string `json:"provider"`
	State    string `json:"state"`
	Orphan   bool   `json:"orphan"`
}

// Collector implements opsanalytics.Collector for opsanalytics.DomainVagrant.
type Collector struct {
	sources Sources
}

var _ opsanalytics.Collector = (*Collector)(nil)

// NewCollector builds a Vagrant Collector using s, filling nil hooks from DefaultSources().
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

// CollectVagrantTelemetry collects a fail-closed snapshot for opsanalytics.DomainVagrant.
func CollectVagrantTelemetry(ctx context.Context, req opsanalytics.CollectRequest) (opsanalytics.TelemetrySnapshot, error) {
	return defaultCollector.Collect(ctx, req)
}

// ScrubPaths removes POSIX absolute paths, home-relative ~/ paths, and Windows drive paths
// from text so host directory structures are never leaked into telemetry or findings.
func ScrubPaths(raw string) string {
	out := windowsPathR.ReplaceAllString(raw, "<redacted-path>")
	out = homePathRe.ReplaceAllStringFunc(out, func(match string) string {
		if len(match) > 0 && match[0] != '~' {
			return match[:1] + "<redacted-path>"
		}
		return "<redacted-path>"
	})
	out = posixPathRe.ReplaceAllStringFunc(out, func(match string) string {
		if strings.HasPrefix(match, "://") {
			return match
		}
		if len(match) > 0 && match[0] != '/' {
			return match[:1] + "<redacted-path>"
		}
		return "<redacted-path>"
	})
	return out
}

// Collect queries Vagrant environment status through Sources.Probe with all host paths
// scrubbed and fails closed with AvailabilityUnavailable when the helper probe fails.
func (c *Collector) Collect(ctx context.Context, req opsanalytics.CollectRequest) (opsanalytics.TelemetrySnapshot, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	now := c.sources.Now().UTC()
	nodeID := strings.TrimSpace(req.NodeID)
	if nodeID == "" {
		nodeID = "local"
	}
	window := strings.TrimSpace(req.Window)
	if window == "" {
		window = "1h"
	}

	rawOutput, err := c.sources.Probe(ctx)
	if err != nil {
		return opsanalytics.UnavailableSnapshot(opsanalytics.DomainVagrant, nodeID, window, ScrubPaths(err.Error())), nil
	}
	scrubbed := ScrubPaths(rawOutput)

	envs, active, saved, poweroff, orphan, unparsed := parseGlobalStatus(scrubbed)
	warnings := make([]string, 0)
	if unparsed > 0 {
		warnings = append(warnings, fmt.Sprintf("%d unrecognized global-status line(s)", unparsed))
	}

	series := make([]opsanalytics.SeriesPoint, 0, 10)
	addMetric := func(metric string, val float64, unit string) {
		if math.IsNaN(val) || math.IsInf(val, 0) {
			return
		}
		v := val
		series = append(series, opsanalytics.SeriesPoint{
			Timestamp: now,
			Metric:    metric,
			Value:     &v,
			Unit:      unit,
		})
	}
	addNullMetric := func(metric, unit string) {
		series = append(series, opsanalytics.SeriesPoint{
			Timestamp: now,
			Metric:    metric,
			Value:     nil,
			Unit:      unit,
		})
	}

	addMetric("vagrant_envs_total", float64(len(envs)), "count")
	addMetric("vagrant_envs_active", float64(active), "count")
	addMetric("vagrant_envs_saved", float64(saved), "count")
	addMetric("vagrant_envs_poweroff", float64(poweroff), "count")

	summary := map[string]any{
		"environments":         envs,
		"reclaimableAvailable": false,
	}

	hasExtras := false
	if c.sources.Extras != nil {
		extras, ok, eErr := c.sources.Extras(ctx)
		if eErr != nil {
			warnings = append(warnings, fmt.Sprintf("vagrant inventory extras failed: %s", ScrubPaths(eErr.Error())))
		} else if ok {
			hasExtras = true
			if extras.OrphanVMs > orphan {
				orphan = extras.OrphanVMs
			}
			addMetric("vagrant_boxes_total", float64(extras.TotalBoxes), "count")
			addMetric("vagrant_stale_boxes", float64(extras.StaleBoxes), "count")
			if extras.HasReclaimable && extras.ReclaimableBytes >= 0 {
				reclaimGiB := round2(float64(extras.ReclaimableBytes) / bytesPerGiB)
				addMetric("vagrant_reclaimable_gib", reclaimGiB, "GiB")
				summary["reclaimableGiB"] = reclaimGiB
				summary["reclaimableAvailable"] = true
			} else {
				addNullMetric("vagrant_reclaimable_gib", "GiB")
			}
		}
	}
	if !hasExtras {
		addNullMetric("vagrant_reclaimable_gib", "GiB")
		addNullMetric("vagrant_stale_boxes", "count")
	}

	addMetric("vagrant_envs_orphan", float64(orphan), "count")

	availability := opsanalytics.AvailabilityAvailable
	reason := ""
	if len(warnings) > 0 {
		availability = opsanalytics.AvailabilityDegraded
		reason = strings.Join(warnings, "; ")
		summary["warnings"] = warnings
	}

	return opsanalytics.TelemetrySnapshot{
		Domain:        opsanalytics.DomainVagrant,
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

func parseGlobalStatus(output string) (envs []EnvSummary, active, saved, poweroff, orphan, unparsed int) {
	envs = make([]EnvSummary, 0)
	lines := strings.Split(output, "\n")
	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		low := strings.ToLower(line)
		if isIgnoredStatusLine(low) {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 4 || !vagrantIDRe.MatchString(strings.ToLower(fields[0])) {
			unparsed++
			continue
		}

		id := strings.ToLower(fields[0])
		name := sanitizeToken(fields[1])
		provider := sanitizeToken(strings.ToLower(fields[2]))
		state := strings.ToLower(fields[3])
		if state == "not" && len(fields) >= 5 && strings.ToLower(fields[4]) == "created" {
			state = "not created"
		}

		isOrphan := state == "not created" ||
			state == "aborted" ||
			state == "inaccessible" ||
			strings.Contains(low, "does not exist") ||
			strings.Contains(low, "no longer exists") ||
			strings.Contains(low, "orphan")

		switch state {
		case "running":
			active++
		case "saved", "suspended":
			saved++
		case "poweroff", "shutoff", "stopped":
			poweroff++
		}
		if isOrphan {
			orphan++
		}

		envs = append(envs, EnvSummary{
			ID:       id,
			Name:     name,
			Provider: provider,
			State:    state,
			Orphan:   isOrphan,
		})
	}
	return envs, active, saved, poweroff, orphan, unparsed
}

func isIgnoredStatusLine(low string) bool {
	if strings.HasPrefix(low, "----") {
		return true
	}
	if strings.HasPrefix(low, "id ") && strings.Contains(low, "provider") {
		return true
	}
	return strings.HasPrefix(low, "the above shows") ||
		strings.HasPrefix(low, "there are no active vagrant environments") ||
		strings.HasPrefix(low, "to stop this message") ||
		strings.HasPrefix(low, "vagrant global-status")
}

func sanitizeToken(s string) string {
	s = ScrubPaths(strings.TrimSpace(s))
	if s == "" || s == "<redacted-path>" {
		return "unknown"
	}
	return s
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}
