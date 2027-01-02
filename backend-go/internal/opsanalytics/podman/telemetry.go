// Package podman implements the OPERATIONS domain collector and health analyzer
// for Podman rootless/rootful runtime, pods, PIDs, Quadlet health, userns drift,
// and layer waste telemetry via sparkved-helper.
package podman

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/sparkve/sparkved/internal/helperclient"
	"github.com/sparkve/sparkved/internal/helperproto"
	"github.com/sparkve/sparkved/internal/opsanalytics"
)

const (
	maxInspectContainers = 16
	maxStatsContainers   = 16
	bytesPerGiB          = 1024.0 * 1024.0 * 1024.0
)

var validContainerID = regexp.MustCompile(`^[a-f0-9]{12,64}$`)

// ProbeFunc invokes a read-only allowlisted Podman API GET probe via sparkved-helper.
type ProbeFunc func(ctx context.Context, path, container string) (json.RawMessage, error)

// QuadletUnitStatus reports real health state for a Podman Quadlet systemd unit.
type QuadletUnitStatus struct {
	Name   string `json:"name"`
	Active bool   `json:"active"`
	Failed bool   `json:"failed"`
	State  string `json:"state"`
}

// Sources injects live Podman probes so unit tests run deterministically
// without mocking or fabricating data in production code.
type Sources struct {
	Probe        ProbeFunc
	QuadletUnits func(ctx context.Context) ([]QuadletUnitStatus, error)
	Now          func() time.Time
}

// DefaultSources routes all local Podman probes through sparkved-helper (MethodOrchProbe).
func DefaultSources() Sources {
	return Sources{
		Probe: defaultHelperProbe,
		Now:   func() time.Time { return time.Now().UTC() },
	}
}

type orchProbeEnvelope struct {
	Kind string          `json:"kind"`
	Path string          `json:"path"`
	Data json.RawMessage `json:"data"`
}

func defaultHelperProbe(ctx context.Context, path, container string) (json.RawMessage, error) {
	var resp orchProbeEnvelope
	params := helperproto.OrchProbeParams{
		Kind:      "podman",
		Path:      path,
		Container: container,
	}
	if err := helperclient.New("", 0).Call(ctx, helperproto.MethodOrchProbe, params, &resp); err != nil {
		return nil, err
	}
	return resp.Data, nil
}

// Collector implements opsanalytics.Collector for opsanalytics.DomainPodman.
type Collector struct {
	sources Sources
}

var _ opsanalytics.Collector = (*Collector)(nil)

// NewCollector builds a Podman Collector using s, filling nil hooks from DefaultSources().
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

// CollectPodmanTelemetry collects a fail-closed snapshot for opsanalytics.DomainPodman.
func CollectPodmanTelemetry(ctx context.Context, req opsanalytics.CollectRequest) (opsanalytics.TelemetrySnapshot, error) {
	return defaultCollector.Collect(ctx, req)
}

type podmanInfo struct {
	ServerVersion     string   `json:"ServerVersion"`
	Containers        int      `json:"Containers"`
	ContainersRunning int      `json:"ContainersRunning"`
	ContainersStopped int      `json:"ContainersStopped"`
	Images            int      `json:"Images"`
	SecurityOptions   []string `json:"SecurityOptions"`
	Host              struct {
		Security struct {
			Rootless *bool `json:"rootless"`
		} `json:"security"`
	} `json:"host"`
}

type podmanContainerItem struct {
	ID     string            `json:"Id"`
	Names  []string          `json:"Names"`
	State  string            `json:"State"`
	Status string            `json:"Status"`
	Pod    string            `json:"Pod"`
	Labels map[string]string `json:"Labels"`
}

type podmanContainerInspect struct {
	ID    string `json:"Id"`
	Name  string `json:"Name"`
	State struct {
		Status string `json:"Status"`
		Pid    int    `json:"Pid"`
	} `json:"State"`
	HostConfig struct {
		UsernsMode string `json:"UsernsMode"`
		Privileged bool   `json:"Privileged"`
	} `json:"HostConfig"`
	Config struct {
		Labels map[string]string `json:"Labels"`
	} `json:"Config"`
}

type podmanContainerStats struct {
	PIDsStats struct {
		Current uint64 `json:"current"`
		Limit   uint64 `json:"limit"`
	} `json:"pids_stats"`
	MemoryStats struct {
		Usage uint64 `json:"usage"`
		Limit uint64 `json:"limit"`
	} `json:"memory_stats"`
}

type podmanSystemDF struct {
	LayersSize int64 `json:"LayersSize"`
	Images     []struct {
		Containers int64 `json:"Containers"`
		Size       int64 `json:"Size"`
	} `json:"Images"`
	Volumes []struct {
		UsageData *struct {
			RefCount int64 `json:"RefCount"`
			Size     int64 `json:"Size"`
		} `json:"UsageData"`
	} `json:"Volumes"`
}

type podmanImageSummary struct {
	Containers int64    `json:"Containers"`
	Size       int64    `json:"Size"`
	RepoTags   []string `json:"RepoTags"`
}

// Collect gathers live Podman telemetry exclusively through Sources.Probe
// and fails closed with AvailabilityUnavailable when probes fail.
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

	warnings := make([]string, 0)
	var info podmanInfo
	hasInfo := false
	if raw, err := c.sources.Probe(ctx, "/info", ""); err != nil {
		warnings = append(warnings, fmt.Sprintf("info probe failed: %v", err))
	} else if err := decodeNonNull(raw, &info); err != nil {
		warnings = append(warnings, fmt.Sprintf("info decode failed: %v", err))
	} else {
		hasInfo = true
	}

	var containers []podmanContainerItem
	hasContainers := false
	if raw, err := c.sources.Probe(ctx, "/containers/json?all=1", ""); err != nil {
		warnings = append(warnings, fmt.Sprintf("containers probe failed: %v", err))
	} else if err := decodeNonNull(raw, &containers); err != nil {
		warnings = append(warnings, fmt.Sprintf("containers decode failed: %v", err))
	} else {
		hasContainers = true
	}

	if !hasInfo && !hasContainers {
		reason := "podman telemetry unavailable"
		if len(warnings) > 0 {
			reason = strings.Join(warnings, "; ")
		}
		return opsanalytics.UnavailableSnapshot(opsanalytics.DomainPodman, nodeID, window, reason), nil
	}

	series := make([]opsanalytics.SeriesPoint, 0, 24)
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

	summary := map[string]any{
		"hasInfo":       hasInfo,
		"hasContainers": hasContainers,
	}

	hasRootlessKnown := false
	isRootless := false
	if hasInfo {
		if info.ServerVersion != "" {
			summary["serverVersion"] = info.ServerVersion
		}
		if info.Host.Security.Rootless != nil {
			hasRootlessKnown = true
			isRootless = *info.Host.Security.Rootless
		} else {
			for _, opt := range info.SecurityOptions {
				if strings.Contains(strings.ToLower(opt), "rootless") {
					hasRootlessKnown = true
					isRootless = true
					break
				}
			}
		}
		if hasRootlessKnown {
			if isRootless {
				addMetric("podman_rootless", 1, "bool")
				summary["runtimeMode"] = "rootless"
			} else {
				addMetric("podman_rootless", 0, "bool")
				summary["runtimeMode"] = "rootful"
			}
		}
		addMetric("podman_images_total", float64(info.Images), "count")
	}

	pods := make(map[string]struct{})
	inspectIDs := make([]string, 0)
	runningIDs := make([]string, 0)
	quadletTotal := 0
	quadletUnhealthy := 0
	seenQuadletContainers := make(map[string]bool)

	if hasContainers {
		running := 0
		stopped := 0
		for _, ct := range containers {
			state := strings.ToLower(strings.TrimSpace(ct.State))
			switch state {
			case "running":
				running++
				if validContainerID.MatchString(ct.ID) {
					runningIDs = append(runningIDs, ct.ID)
				}
			case "exited", "dead", "stopped", "created":
				stopped++
			}
			if validContainerID.MatchString(ct.ID) {
				inspectIDs = append(inspectIDs, ct.ID)
			}
			if podKey := extractPodKey(ct); podKey != "" {
				pods[podKey] = struct{}{}
			}
			if isQuadletLabeled(ct.Labels) {
				quadletTotal++
				seenQuadletContainers[ct.ID] = true
				if isUnhealthyContainerState(state, ct.Status) {
					quadletUnhealthy++
				}
			}
		}
		addMetric("podman_containers_total", float64(len(containers)), "count")
		addMetric("podman_containers_running", float64(running), "count")
		addMetric("podman_containers_stopped", float64(stopped), "count")
		addMetric("podman_pods_total", float64(len(pods)), "count")
		if hasRootlessKnown {
			if isRootless {
				addMetric("podman_containers_rootless", float64(len(containers)), "count")
				addMetric("podman_containers_rootful", 0, "count")
			} else {
				addMetric("podman_containers_rootless", 0, "count")
				addMetric("podman_containers_rootful", float64(len(containers)), "count")
			}
		}
	} else if hasInfo {
		addMetric("podman_containers_total", float64(info.Containers), "count")
		addMetric("podman_containers_running", float64(info.ContainersRunning), "count")
		addMetric("podman_containers_stopped", float64(info.ContainersStopped), "count")
	}

	// Inspect bounded container subset for userns drift, privileged flags, and Quadlet labels.
	slices.Sort(inspectIDs)
	if len(inspectIDs) > maxInspectContainers {
		inspectIDs = inspectIDs[:maxInspectContainers]
	}
	usernsCounts := make(map[string]int)
	privilegedCount := 0
	inspectedOK := 0
	for _, id := range inspectIDs {
		raw, err := c.sources.Probe(ctx, "/containers/"+id+"/json", id)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("container inspect failed for %s: %v", shortID(id), err))
			continue
		}
		var detail podmanContainerInspect
		if err := decodeNonNull(raw, &detail); err != nil {
			warnings = append(warnings, fmt.Sprintf("container inspect decode failed for %s: %v", shortID(id), err))
			continue
		}
		inspectedOK++
		mode := strings.ToLower(strings.TrimSpace(detail.HostConfig.UsernsMode))
		if mode == "" {
			mode = "default"
		}
		usernsCounts[mode]++
		if detail.HostConfig.Privileged {
			privilegedCount++
		}
		if !seenQuadletContainers[id] && isQuadletLabeled(detail.Config.Labels) {
			quadletTotal++
			seenQuadletContainers[id] = true
			if isUnhealthyContainerState(strings.ToLower(strings.TrimSpace(detail.State.Status)), "") {
				quadletUnhealthy++
			}
		}
	}
	if inspectedOK > 0 {
		drift := countUsernsDrift(usernsCounts)
		addMetric("podman_userns_drift_containers", float64(drift), "count")
		addMetric("podman_privileged_containers", float64(privilegedCount), "count")
		summary["usernsModes"] = usernsCounts
	}

	// Optional direct Quadlet unit health probe takes precedence for failed unit counts when provided.
	if c.sources.QuadletUnits != nil {
		units, err := c.sources.QuadletUnits(ctx)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("quadlet unit probe failed: %v", err))
		} else {
			qTotal := len(units)
			qUnhealthy := 0
			for _, u := range units {
				if u.Failed || !u.Active {
					qUnhealthy++
				}
			}
			quadletTotal = qTotal
			quadletUnhealthy = qUnhealthy
		}
	}
	if quadletTotal > 0 || c.sources.QuadletUnits != nil {
		addMetric("podman_quadlet_units_total", float64(quadletTotal), "count")
		addMetric("podman_quadlet_units_unhealthy", float64(quadletUnhealthy), "count")
	}

	// Bounded PID and memory usage probes across running containers.
	slices.Sort(runningIDs)
	if len(runningIDs) > maxStatsContainers {
		runningIDs = runningIDs[:maxStatsContainers]
	}
	var (
		statsOK     int
		sumPIDs     uint64
		maxPIDPct   float64
		hasPIDLimit bool
		sumMemBytes uint64
		maxMemPct   float64
		hasMemLimit bool
	)
	for _, id := range runningIDs {
		raw, err := c.sources.Probe(ctx, "/containers/"+id+"/stats?stream=false", id)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("container stats failed for %s: %v", shortID(id), err))
			continue
		}
		var st podmanContainerStats
		if err := decodeNonNull(raw, &st); err != nil {
			warnings = append(warnings, fmt.Sprintf("container stats decode failed for %s: %v", shortID(id), err))
			continue
		}
		statsOK++
		sumPIDs += st.PIDsStats.Current
		if st.PIDsStats.Limit > 0 {
			hasPIDLimit = true
			pct := (float64(st.PIDsStats.Current) / float64(st.PIDsStats.Limit)) * 100.0
			if pct > maxPIDPct {
				maxPIDPct = pct
			}
		}
		sumMemBytes += st.MemoryStats.Usage
		if st.MemoryStats.Limit > 0 {
			hasMemLimit = true
			pct := (float64(st.MemoryStats.Usage) / float64(st.MemoryStats.Limit)) * 100.0
			if pct > maxMemPct {
				maxMemPct = pct
			}
		}
	}
	if statsOK > 0 {
		summary["statsSampled"] = statsOK
		addMetric("podman_pids_current", float64(sumPIDs), "count")
		if hasPIDLimit {
			addMetric("podman_pids_max_pct", round2(maxPIDPct), "percent")
		}
		addMetric("podman_memory_used_bytes", float64(sumMemBytes), "bytes")
		if hasMemLimit {
			addMetric("podman_memory_max_pct", round2(maxMemPct), "percent")
		}
	}

	// Layer and volume reclaimable waste via /system/df with /images/json fallback.
	if rawDF, err := c.sources.Probe(ctx, "/system/df", ""); err == nil {
		var df podmanSystemDF
		if err := decodeNonNull(rawDF, &df); err != nil {
			warnings = append(warnings, fmt.Sprintf("system df decode failed: %v", err))
		} else {
			var (
				unusedImages int
				unusedBytes  int64
				unusedVols   int
			)
			for _, img := range df.Images {
				if img.Containers <= 0 {
					unusedImages++
					if img.Size > 0 {
						unusedBytes += img.Size
					}
				}
			}
			for _, vol := range df.Volumes {
				if vol.UsageData != nil && vol.UsageData.RefCount == 0 {
					unusedVols++
					if vol.UsageData.Size > 0 {
						unusedBytes += vol.UsageData.Size
					}
				}
			}
			addMetric("podman_layers_size_bytes", float64(df.LayersSize), "bytes")
			addMetric("podman_dangling_images", float64(unusedImages), "count")
			addMetric("podman_dangling_volumes", float64(unusedVols), "count")
			addMetric("podman_reclaimable_bytes", float64(unusedBytes), "bytes")
			summary["reclaimableGiB"] = round2(float64(unusedBytes) / bytesPerGiB)
		}
	} else {
		warnings = append(warnings, fmt.Sprintf("system df probe failed: %v", err))
		if rawImgs, imgErr := c.sources.Probe(ctx, "/images/json", ""); imgErr == nil {
			var imgs []podmanImageSummary
			if dErr := decodeNonNull(rawImgs, &imgs); dErr == nil {
				dangling := 0
				var reclaimBytes int64
				for _, img := range imgs {
					untagged := len(img.RepoTags) == 0 || (len(img.RepoTags) == 1 && img.RepoTags[0] == "<none>:<none>")
					if img.Containers <= 0 && untagged {
						dangling++
						if img.Size > 0 {
							reclaimBytes += img.Size
						}
					}
				}
				addMetric("podman_dangling_images", float64(dangling), "count")
				addMetric("podman_reclaimable_bytes", float64(reclaimBytes), "bytes")
			}
		}
	}

	availability := opsanalytics.AvailabilityAvailable
	reason := ""
	if len(warnings) > 0 {
		availability = opsanalytics.AvailabilityDegraded
		reason = strings.Join(warnings, "; ")
		summary["warnings"] = warnings
	}

	return opsanalytics.TelemetrySnapshot{
		Domain:        opsanalytics.DomainPodman,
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

func decodeNonNull(raw json.RawMessage, dst any) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return fmt.Errorf("empty or null JSON payload")
	}
	return json.Unmarshal(trimmed, dst)
}

func extractPodKey(ct podmanContainerItem) string {
	if p := strings.TrimSpace(ct.Pod); p != "" {
		return p
	}
	if ct.Labels == nil {
		return ""
	}
	for _, k := range []string{"io.podman.pod", "io.kubernetes.pod.name"} {
		if v := strings.TrimSpace(ct.Labels[k]); v != "" {
			return v
		}
	}
	return ""
}

func isQuadletLabeled(labels map[string]string) bool {
	if len(labels) == 0 {
		return false
	}
	if v := strings.TrimSpace(labels["PODMAN_SYSTEMD_UNIT"]); strings.HasSuffix(strings.ToLower(v), ".service") {
		return true
	}
	for k := range labels {
		low := strings.ToLower(k)
		if strings.Contains(low, "quadlet") {
			return true
		}
	}
	return false
}

func isUnhealthyContainerState(state, status string) bool {
	switch state {
	case "exited", "dead", "failed", "restarting":
		return true
	}
	return strings.Contains(strings.ToLower(status), "(unhealthy)")
}

func countUsernsDrift(counts map[string]int) int {
	if len(counts) <= 1 {
		return 0
	}
	modes := make([]string, 0, len(counts))
	for m := range counts {
		modes = append(modes, m)
	}
	slices.Sort(modes)

	baselineMode := modes[0]
	baselineCount := counts[baselineMode]
	total := 0
	for _, m := range modes {
		c := counts[m]
		total += c
		if c > baselineCount {
			baselineMode = m
			baselineCount = c
		}
	}
	return total - counts[baselineMode]
}

func shortID(id string) string {
	if len(id) > 12 {
		return id[:12]
	}
	return id
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}
