// Package docker implements the OPERATIONS domain collector and health analyzer
// for Docker Engine and Swarm container runtime telemetry via sparkved-helper.
package docker

import (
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
	defaultRestartLoopThreshold = 5
	maxStatsContainers          = 16
	maxInspectContainers        = 16
	bytesPerGiB                 = 1024.0 * 1024.0 * 1024.0
)

var validContainerID = regexp.MustCompile(`^[a-f0-9]{12,64}$`)

// ProbeFunc invokes a read-only allowlisted Docker API GET probe via sparkved-helper.
type ProbeFunc func(ctx context.Context, path, container string) (json.RawMessage, error)

// Sources injects live Docker probes so unit tests run deterministically
// without mocking or fabricating data in production code.
type Sources struct {
	Probe ProbeFunc
	Now   func() time.Time
}

// DefaultSources routes all local Docker probes through sparkved-helper (MethodOrchProbe).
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
		Kind:      "docker",
		Path:      path,
		Container: container,
	}
	if err := helperclient.New("", 0).Call(ctx, helperproto.MethodOrchProbe, params, &resp); err != nil {
		return nil, err
	}
	return resp.Data, nil
}

// Collector implements opsanalytics.Collector for opsanalytics.DomainDocker.
type Collector struct {
	sources Sources
}

var _ opsanalytics.Collector = (*Collector)(nil)

// NewCollector builds a Docker Collector using s, filling nil hooks from DefaultSources().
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

// CollectDockerTelemetry collects a fail-closed snapshot for opsanalytics.DomainDocker.
func CollectDockerTelemetry(ctx context.Context, req opsanalytics.CollectRequest) (opsanalytics.TelemetrySnapshot, error) {
	return defaultCollector.Collect(ctx, req)
}

type dockerInfo struct {
	ServerVersion     string `json:"ServerVersion"`
	Containers        int    `json:"Containers"`
	ContainersRunning int    `json:"ContainersRunning"`
	ContainersPaused  int    `json:"ContainersPaused"`
	ContainersStopped int    `json:"ContainersStopped"`
	Images            int    `json:"Images"`
	NCPU              int    `json:"NCPU"`
	MemTotal          int64  `json:"MemTotal"`
	Swarm             struct {
		LocalNodeState   string `json:"LocalNodeState"`
		ControlAvailable bool   `json:"ControlAvailable"`
		Managers         int    `json:"Managers"`
		Nodes            int    `json:"Nodes"`
	} `json:"Swarm"`
}

type dockerContainerListItem struct {
	ID     string   `json:"Id"`
	Names  []string `json:"Names"`
	State  string   `json:"State"`
	Status string   `json:"Status"`
}

type dockerContainerInspect struct {
	ID           string `json:"Id"`
	Name         string `json:"Name"`
	RestartCount int    `json:"RestartCount"`
	State        struct {
		Status     string `json:"Status"`
		Running    bool   `json:"Running"`
		Restarting bool   `json:"Restarting"`
		Health     *struct {
			Status string `json:"Status"`
		} `json:"Health"`
	} `json:"State"`
}

type dockerContainerStats struct {
	CPUStats struct {
		CPUUsage struct {
			TotalUsage  uint64   `json:"total_usage"`
			PercpuUsage []uint64 `json:"percpu_usage"`
		} `json:"cpu_usage"`
		SystemCPUUsage uint64 `json:"system_cpu_usage"`
		OnlineCPUs     int    `json:"online_cpus"`
	} `json:"cpu_stats"`
	PreCPUStats struct {
		CPUUsage struct {
			TotalUsage uint64 `json:"total_usage"`
		} `json:"cpu_usage"`
		SystemCPUUsage uint64 `json:"system_cpu_usage"`
	} `json:"precpu_stats"`
	MemoryStats struct {
		Usage uint64            `json:"usage"`
		Limit uint64            `json:"limit"`
		Stats map[string]uint64 `json:"stats"`
	} `json:"memory_stats"`
	BlkioStats struct {
		IOServiceBytesRecursive []struct {
			Op    string `json:"op"`
			Value uint64 `json:"value"`
		} `json:"io_service_bytes_recursive"`
	} `json:"blkio_stats"`
	Networks map[string]struct {
		RxBytes uint64 `json:"rx_bytes"`
		TxBytes uint64 `json:"tx_bytes"`
	} `json:"networks"`
}

type dockerSwarmNode struct {
	Spec struct {
		Role string `json:"Role"`
	} `json:"Spec"`
	Status struct {
		State string `json:"State"`
	} `json:"Status"`
}

type dockerSystemDF struct {
	LayersSize int64 `json:"LayersSize"`
	Images     []struct {
		Containers int64 `json:"Containers"`
		Size       int64 `json:"Size"`
		SharedSize int64 `json:"SharedSize"`
	} `json:"Images"`
	Volumes []struct {
		UsageData *struct {
			RefCount int64 `json:"RefCount"`
			Size     int64 `json:"Size"`
		} `json:"UsageData"`
	} `json:"Volumes"`
}

type dockerImageSummary struct {
	Containers int64    `json:"Containers"`
	Size       int64    `json:"Size"`
	RepoTags   []string `json:"RepoTags"`
}

// RestartLoopInfo captures safe non-secret metadata for a container in a restart loop.
type RestartLoopInfo struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	State        string `json:"state"`
	RestartCount int    `json:"restartCount"`
}

// Collect queries Docker Engine/Swarm telemetry exclusively through Sources.Probe
// and fails closed with AvailabilityUnavailable when live probes fail.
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
	var info dockerInfo
	hasInfo := false
	if raw, err := c.sources.Probe(ctx, "/info", ""); err != nil {
		warnings = append(warnings, fmt.Sprintf("info probe failed: %v", err))
	} else if err := json.Unmarshal(raw, &info); err != nil {
		warnings = append(warnings, fmt.Sprintf("info decode failed: %v", err))
	} else {
		hasInfo = true
	}

	var containers []dockerContainerListItem
	hasContainers := false
	if raw, err := c.sources.Probe(ctx, "/containers/json?all=1", ""); err != nil {
		warnings = append(warnings, fmt.Sprintf("containers probe failed: %v", err))
	} else if err := json.Unmarshal(raw, &containers); err != nil {
		warnings = append(warnings, fmt.Sprintf("containers decode failed: %v", err))
	} else {
		hasContainers = true
	}

	if !hasInfo && !hasContainers {
		reason := "docker telemetry unavailable"
		if len(warnings) > 0 {
			reason = strings.Join(warnings, "; ")
		}
		return opsanalytics.UnavailableSnapshot(opsanalytics.DomainDocker, nodeID, window, reason), nil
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

	if hasInfo {
		addMetric("docker_containers_total", float64(info.Containers), "count")
		addMetric("docker_containers_running", float64(info.ContainersRunning), "count")
		addMetric("docker_containers_paused", float64(info.ContainersPaused), "count")
		addMetric("docker_containers_stopped", float64(info.ContainersStopped), "count")
		addMetric("docker_images_total", float64(info.Images), "count")
		if info.ServerVersion != "" {
			summary["serverVersion"] = info.ServerVersion
		}
		if info.NCPU > 0 {
			summary["hostCpus"] = info.NCPU
		}
		if info.MemTotal > 0 {
			summary["hostMemTotalBytes"] = info.MemTotal
		}
	}

	// Container counts, restart loops, and unhealthy state from live list + inspect probes.
	runningIDs := make([]string, 0)
	inspectTargets := make([]dockerContainerListItem, 0)
	unhealthyCount := 0
	restartingStateCount := 0
	if hasContainers {
		runningCount := 0
		pausedCount := 0
		stoppedCount := 0
		for _, ct := range containers {
			state := strings.ToLower(strings.TrimSpace(ct.State))
			switch state {
			case "running":
				runningCount++
				if validContainerID.MatchString(ct.ID) {
					runningIDs = append(runningIDs, ct.ID)
				}
			case "paused":
				pausedCount++
			case "restarting":
				restartingStateCount++
			case "exited", "dead", "created":
				stoppedCount++
			}
			if strings.Contains(strings.ToLower(ct.Status), "(unhealthy)") {
				unhealthyCount++
			}
			if validContainerID.MatchString(ct.ID) {
				inspectTargets = append(inspectTargets, ct)
			}
		}
		if !hasInfo {
			addMetric("docker_containers_total", float64(len(containers)), "count")
			addMetric("docker_containers_running", float64(runningCount), "count")
			addMetric("docker_containers_paused", float64(pausedCount), "count")
			addMetric("docker_containers_stopped", float64(stoppedCount), "count")
		}
		addMetric("docker_containers_restarting", float64(restartingStateCount), "count")
		addMetric("docker_containers_unhealthy", float64(unhealthyCount), "count")
	}

	// Prioritize restarting containers, then running, for bounded inspect probes.
	slices.SortFunc(inspectTargets, func(a, b dockerContainerListItem) int {
		pa := inspectPriority(a.State)
		pb := inspectPriority(b.State)
		if pa != pb {
			return pa - pb
		}
		return strings.Compare(a.ID, b.ID)
	})
	if len(inspectTargets) > maxInspectContainers {
		inspectTargets = inspectTargets[:maxInspectContainers]
	}

	restartLoops := make([]RestartLoopInfo, 0)
	inspectedUnhealthy := 0
	for _, ct := range inspectTargets {
		path := "/containers/" + ct.ID + "/json"
		raw, err := c.sources.Probe(ctx, path, ct.ID)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("container inspect failed for %s: %v", shortID(ct.ID), err))
			continue
		}
		var detail dockerContainerInspect
		if err := json.Unmarshal(raw, &detail); err != nil {
			warnings = append(warnings, fmt.Sprintf("container inspect decode failed for %s: %v", shortID(ct.ID), err))
			continue
		}
		if detail.State.Restarting || detail.RestartCount >= defaultRestartLoopThreshold {
			restartLoops = append(restartLoops, RestartLoopInfo{
				ID:           shortID(ct.ID),
				Name:         cleanContainerName(detail.Name, ct.Names),
				State:        strings.ToLower(strings.TrimSpace(detail.State.Status)),
				RestartCount: detail.RestartCount,
			})
		}
		if detail.State.Health != nil && strings.EqualFold(detail.State.Health.Status, "unhealthy") {
			inspectedUnhealthy++
		}
	}
	if hasContainers {
		if inspectedUnhealthy > unhealthyCount {
			unhealthyCount = inspectedUnhealthy
			updateMetric(series, "docker_containers_unhealthy", float64(unhealthyCount))
		}
		addMetric("docker_restart_loop_containers", float64(len(restartLoops)), "count")
		summary["restartLoops"] = restartLoops
	}

	// Bounded CPU / memory / blkio / network stats across running containers.
	slices.Sort(runningIDs)
	if len(runningIDs) > maxStatsContainers {
		runningIDs = runningIDs[:maxStatsContainers]
	}
	var (
		statsOK     int
		hasCPU      bool
		sumCPUPct   float64
		maxCPUPct   float64
		hasMem      bool
		sumMemBytes uint64
		maxMemPct   float64
		hasMemPct   bool
		sumBlkRead  uint64
		sumBlkWrite uint64
		hasBlkio    bool
		sumNetRx    uint64
		sumNetTx    uint64
		hasNet      bool
	)
	for _, id := range runningIDs {
		path := "/containers/" + id + "/stats?stream=false"
		raw, err := c.sources.Probe(ctx, path, id)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("container stats failed for %s: %v", shortID(id), err))
			continue
		}
		var st dockerContainerStats
		if err := json.Unmarshal(raw, &st); err != nil {
			warnings = append(warnings, fmt.Sprintf("container stats decode failed for %s: %v", shortID(id), err))
			continue
		}
		statsOK++
		if cpuPct, ok := calcCPUPercent(st); ok {
			hasCPU = true
			sumCPUPct += cpuPct
			if cpuPct > maxCPUPct {
				maxCPUPct = cpuPct
			}
		}
		if st.MemoryStats.Usage > 0 {
			hasMem = true
			used := effectiveMemUsage(st)
			sumMemBytes += used
			if st.MemoryStats.Limit > 0 {
				pct := (float64(used) / float64(st.MemoryStats.Limit)) * 100.0
				hasMemPct = true
				if pct > maxMemPct {
					maxMemPct = pct
				}
			}
		}
		if len(st.BlkioStats.IOServiceBytesRecursive) > 0 {
			hasBlkio = true
			for _, entry := range st.BlkioStats.IOServiceBytesRecursive {
				switch strings.ToLower(strings.TrimSpace(entry.Op)) {
				case "read":
					sumBlkRead += entry.Value
				case "write":
					sumBlkWrite += entry.Value
				}
			}
		}
		if len(st.Networks) > 0 {
			hasNet = true
			for _, nw := range st.Networks {
				sumNetRx += nw.RxBytes
				sumNetTx += nw.TxBytes
			}
		}
	}
	if statsOK > 0 {
		summary["statsSampled"] = statsOK
		if hasCPU {
			addMetric("docker_cpu_total_pct", round2(sumCPUPct), "percent")
			addMetric("docker_cpu_max_pct", round2(maxCPUPct), "percent")
		}
		if hasMem {
			addMetric("docker_memory_used_bytes", float64(sumMemBytes), "bytes")
		}
		if hasMemPct {
			addMetric("docker_memory_max_pct", round2(maxMemPct), "percent")
		}
		if hasBlkio {
			addMetric("docker_blkio_read_bytes", float64(sumBlkRead), "bytes")
			addMetric("docker_blkio_write_bytes", float64(sumBlkWrite), "bytes")
		}
		if hasNet {
			addMetric("docker_net_rx_bytes", float64(sumNetRx), "bytes")
			addMetric("docker_net_tx_bytes", float64(sumNetTx), "bytes")
		}
	}

	// Swarm state (only probe /nodes when LocalNodeState indicates Swarm participation).
	swarmState := strings.ToLower(strings.TrimSpace(info.Swarm.LocalNodeState))
	swarmActive := swarmState == "active" || swarmState == "pending" || swarmState == "locked"
	if hasInfo {
		if swarmActive {
			addMetric("docker_swarm_active", 1, "bool")
			addMetric("docker_swarm_managers", float64(info.Swarm.Managers), "count")
			summary["swarmState"] = swarmState
			if info.Swarm.ControlAvailable {
				rawNodes, err := c.sources.Probe(ctx, "/nodes", "")
				if err != nil {
					warnings = append(warnings, fmt.Sprintf("swarm nodes probe failed: %v", err))
				} else {
					var nodes []dockerSwarmNode
					if err := json.Unmarshal(rawNodes, &nodes); err != nil {
						warnings = append(warnings, fmt.Sprintf("swarm nodes decode failed: %v", err))
					} else {
						readyNodes := 0
						mgrNodes := 0
						for _, n := range nodes {
							if strings.EqualFold(n.Status.State, "ready") {
								readyNodes++
							}
							if strings.EqualFold(n.Spec.Role, "manager") {
								mgrNodes++
							}
						}
						addMetric("docker_swarm_nodes_total", float64(len(nodes)), "count")
						addMetric("docker_swarm_nodes_ready", float64(readyNodes), "count")
						if mgrNodes > 0 {
							updateMetric(series, "docker_swarm_managers", float64(mgrNodes))
						}
					}
				}
			} else if info.Swarm.Nodes > 0 {
				addMetric("docker_swarm_nodes_total", float64(info.Swarm.Nodes), "count")
			}
		} else {
			addMetric("docker_swarm_active", 0, "bool")
			summary["swarmState"] = "inactive"
		}
	}

	// Dangling image and volume reclaimable waste via /system/df (with /images/json fallback).
	if rawDF, err := c.sources.Probe(ctx, "/system/df", ""); err == nil {
		var df dockerSystemDF
		if err := json.Unmarshal(rawDF, &df); err != nil {
			warnings = append(warnings, fmt.Sprintf("system df decode failed: %v", err))
		} else {
			var (
				danglingImages      int
				reclaimableImgBytes int64
				danglingVolumes     int
				reclaimableVolBytes int64
			)
			for _, img := range df.Images {
				if img.Containers <= 0 {
					danglingImages++
					if img.Size > 0 {
						reclaimableImgBytes += img.Size
					}
				}
			}
			for _, vol := range df.Volumes {
				if vol.UsageData != nil && vol.UsageData.RefCount == 0 {
					danglingVolumes++
					if vol.UsageData.Size > 0 {
						reclaimableVolBytes += vol.UsageData.Size
					}
				}
			}
			totalReclaimable := reclaimableImgBytes + reclaimableVolBytes
			addMetric("docker_dangling_images", float64(danglingImages), "count")
			addMetric("docker_dangling_volumes", float64(danglingVolumes), "count")
			addMetric("docker_reclaimable_image_bytes", float64(reclaimableImgBytes), "bytes")
			addMetric("docker_reclaimable_volume_bytes", float64(reclaimableVolBytes), "bytes")
			addMetric("docker_reclaimable_bytes", float64(totalReclaimable), "bytes")
			summary["reclaimableGiB"] = round2(float64(totalReclaimable) / bytesPerGiB)
		}
	} else {
		warnings = append(warnings, fmt.Sprintf("system df probe failed: %v", err))
		if rawImgs, imgErr := c.sources.Probe(ctx, "/images/json", ""); imgErr == nil {
			var imgs []dockerImageSummary
			if dErr := json.Unmarshal(rawImgs, &imgs); dErr == nil {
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
				addMetric("docker_dangling_images", float64(dangling), "count")
				addMetric("docker_reclaimable_image_bytes", float64(reclaimBytes), "bytes")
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
		Domain:        opsanalytics.DomainDocker,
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

func calcCPUPercent(st dockerContainerStats) (float64, bool) {
	if st.PreCPUStats.SystemCPUUsage == 0 || st.CPUStats.SystemCPUUsage <= st.PreCPUStats.SystemCPUUsage {
		return 0, false
	}
	if st.CPUStats.CPUUsage.TotalUsage < st.PreCPUStats.CPUUsage.TotalUsage {
		return 0, false
	}
	onlineCPUs := st.CPUStats.OnlineCPUs
	if onlineCPUs <= 0 {
		onlineCPUs = len(st.CPUStats.CPUUsage.PercpuUsage)
	}
	if onlineCPUs <= 0 {
		onlineCPUs = 1
	}
	cpuDelta := float64(st.CPUStats.CPUUsage.TotalUsage - st.PreCPUStats.CPUUsage.TotalUsage)
	sysDelta := float64(st.CPUStats.SystemCPUUsage - st.PreCPUStats.SystemCPUUsage)
	return (cpuDelta / sysDelta) * float64(onlineCPUs) * 100.0, true
}

func effectiveMemUsage(st dockerContainerStats) uint64 {
	used := st.MemoryStats.Usage
	var cache uint64
	if st.MemoryStats.Stats != nil {
		if v, ok := st.MemoryStats.Stats["inactive_file"]; ok {
			cache = v
		} else if v, ok := st.MemoryStats.Stats["cache"]; ok {
			cache = v
		}
	}
	if cache >= used {
		return 0
	}
	return used - cache
}

func inspectPriority(state string) int {
	switch strings.ToLower(strings.TrimSpace(state)) {
	case "restarting":
		return 0
	case "running":
		return 1
	case "dead", "exited":
		return 2
	default:
		return 3
	}
}

func shortID(id string) string {
	if len(id) > 12 {
		return id[:12]
	}
	return id
}

func cleanContainerName(primary string, fallbacks []string) string {
	n := strings.TrimPrefix(strings.TrimSpace(primary), "/")
	if n != "" {
		return n
	}
	if len(fallbacks) > 0 {
		return strings.TrimPrefix(strings.TrimSpace(fallbacks[0]), "/")
	}
	return "unknown"
}

func updateMetric(series []opsanalytics.SeriesPoint, metric string, val float64) {
	if math.IsNaN(val) || math.IsInf(val, 0) {
		return
	}
	for i := range series {
		if series[i].Metric == metric {
			v := val
			series[i].Value = &v
			return
		}
	}
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}
