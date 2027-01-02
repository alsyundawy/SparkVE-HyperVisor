// Package vmware implements the OPERATIONS domain collector and import analyzer
// for VMware vCenter/ESXi discovery (pure net/http REST contract or optional govc probe),
// datastore capacity, .vmdk/.ova/virt-v2v throughput, failure taxonomy, and VirtIO readiness.
package vmware

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/sparkve/sparkved/internal/opsanalytics"
)

const (
	defaultHTTPTimeout = 10 * time.Second
	maxHTTPBodyBytes   = 4 << 20 // 4 MiB
)

// ErrNotConfigured is returned by DefaultSources until a vCenter REST or govc source is wired.
var ErrNotConfigured = errors.New("vmware vCenter/govc discovery source not configured")

// HostInfo captures discovered ESXi host status.
type HostInfo struct {
	Name             string `json:"name"`
	ConnectionState  string `json:"connectionState"` // connected | disconnected | not_responding
	PowerState       string `json:"powerState,omitempty"`
	CPUCores         int    `json:"cpuCores,omitempty"`
	MemoryTotalBytes uint64 `json:"memoryTotalBytes,omitempty"`
}

// Datastore captures ESXi/vCenter datastore capacity and availability.
type Datastore struct {
	Name          string `json:"name"`
	Type          string `json:"type,omitempty"` // vmfs | nfs | vsan | vvol
	CapacityBytes uint64 `json:"capacityBytes"`
	FreeBytes     uint64 `json:"freeBytes"`
	Accessible    bool   `json:"accessible"`
}

// VMRecord captures discovered VM metadata and VirtIO import readiness.
type VMRecord struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	PowerState     string   `json:"powerState,omitempty"` // powered_on | powered_off | suspended
	GuestOS        string   `json:"guestOs,omitempty"`
	CPUCount       int      `json:"cpuCount,omitempty"`
	MemoryMiB      int64    `json:"memoryMib,omitempty"`
	DiskTotalBytes uint64   `json:"diskTotalBytes,omitempty"`
	ToolsRunning   bool     `json:"toolsRunning,omitempty"`
	VirtIOReady    *bool    `json:"virtioReady,omitempty"`
	Blockers       []string `json:"blockers,omitempty"`
}

// ImportJob captures a single .vmdk, .ova, or virt-v2v conversion/import task.
type ImportJob struct {
	ID               string   `json:"id"`
	SourceName       string   `json:"sourceName,omitempty"`
	Format           string   `json:"format"` // vmdk | ova | v2v
	State            string   `json:"state"`  // active | completed | failed
	TotalBytes       uint64   `json:"totalBytes,omitempty"`
	TransferredBytes uint64   `json:"transferredBytes,omitempty"`
	RemainingBytes   uint64   `json:"remainingBytes,omitempty"`
	ThroughputMBps   *float64 `json:"throughputMbps,omitempty"`
	DurationSeconds  *float64 `json:"durationSeconds,omitempty"`
	FailureCategory  string   `json:"failureCategory,omitempty"` // auth | network | format | virtio_driver | storage_space | permission | timeout | other
}

// VCenterPayload represents real inventory and import telemetry from vCenter REST or govc.
// At least one of Hosts, Datastores, VMs, or Imports must be non-nil to indicate a valid live response.
type VCenterPayload struct {
	Source     string      `json:"source,omitempty"` // vcenter_rest | govc
	Endpoint   string      `json:"endpoint,omitempty"`
	Hosts      []HostInfo  `json:"hosts"`
	Datastores []Datastore `json:"datastores"`
	VMs        []VMRecord  `json:"vms"`
	Imports    []ImportJob `json:"imports"`
	Partial    bool        `json:"partial,omitempty"`
	Warnings   []string    `json:"warnings,omitempty"`
}

// VCenterConfig configures the pure net/http vSphere Automation REST discovery client.
// SessionToken is kept strictly in request headers and never emitted into snapshots or errors.
type VCenterConfig struct {
	BaseURL           string
	SessionToken      string
	AllowInsecureHTTP bool
	Timeout           time.Duration
	HTTPClient        *http.Client
}

// ProbeFunc fetches real VMware discovery and import telemetry.
type ProbeFunc func(ctx context.Context) (VCenterPayload, error)

// Sources injects live VMware discovery hooks for deterministic unit testing.
type Sources struct {
	Probe ProbeFunc
	Now   func() time.Time
}

// DefaultSources returns fail-closed defaults reporting unavailable telemetry.
func DefaultSources() Sources {
	return Sources{
		Probe: func(_ context.Context) (VCenterPayload, error) {
			return VCenterPayload{}, ErrNotConfigured
		},
		Now: func() time.Time { return time.Now().UTC() },
	}
}

// Collector implements opsanalytics.Collector for opsanalytics.DomainVMware.
type Collector struct {
	sources Sources
}

var _ opsanalytics.Collector = (*Collector)(nil)

// NewCollector builds a VMware Collector using s, filling nil hooks from DefaultSources().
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

// CollectVMwareTelemetry collects a fail-closed snapshot for opsanalytics.DomainVMware.
func CollectVMwareTelemetry(ctx context.Context, req opsanalytics.CollectRequest) (opsanalytics.TelemetrySnapshot, error) {
	return defaultCollector.Collect(ctx, req)
}

// NewVCenterHTTPProbe builds a pure net/http vSphere Automation REST discovery probe
// (no govmomi dependency). Endpoints queried: /api/vcenter/host, /api/vcenter/datastore, /api/vcenter/vm.
func NewVCenterHTTPProbe(cfg VCenterConfig) ProbeFunc {
	return func(ctx context.Context) (VCenterPayload, error) {
		rawURL := strings.TrimSpace(cfg.BaseURL)
		if rawURL == "" {
			return VCenterPayload{}, ErrNotConfigured
		}
		u, err := url.Parse(rawURL)
		if err != nil {
			return VCenterPayload{}, fmt.Errorf("invalid vCenter endpoint URL: %w", err)
		}
		if u.User != nil {
			return VCenterPayload{}, errors.New("vCenter endpoint URL must not embed credentials")
		}
		if u.Scheme != "https" && (!cfg.AllowInsecureHTTP || u.Scheme != "http") {
			return VCenterPayload{}, fmt.Errorf("vCenter endpoint must use https (got %q)", u.Scheme)
		}
		if u.Host == "" {
			return VCenterPayload{}, errors.New("vCenter endpoint URL must include host")
		}
		u.Path = strings.TrimRight(u.Path, "/")
		u.RawQuery = ""
		u.Fragment = ""

		timeout := cfg.Timeout
		if timeout <= 0 {
			timeout = defaultHTTPTimeout
		}
		client := cfg.HTTPClient
		if client == nil {
			client = &http.Client{
				Timeout: timeout,
				CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
					return http.ErrUseLastResponse
				},
			}
		}

		fetch := func(path string, dst any) error {
			reqURL := u.String() + path
			req, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
			if reqErr != nil {
				return reqErr
			}
			req.Header.Set("Accept", "application/json")
			if tok := strings.TrimSpace(cfg.SessionToken); tok != "" {
				req.Header.Set("vmware-api-session-id", tok)
			}
			resp, doErr := client.Do(req)
			if doErr != nil {
				return fmt.Errorf("vCenter GET %s failed", path)
			}
			defer func() { _ = resp.Body.Close() }()
			if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
				return fmt.Errorf("vCenter authentication failed for %s (HTTP %d)", path, resp.StatusCode)
			}
			if resp.StatusCode < 200 || resp.StatusCode >= 300 {
				return fmt.Errorf("vCenter GET %s returned HTTP %d", path, resp.StatusCode)
			}
			body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxHTTPBodyBytes+1))
			if readErr != nil {
				return fmt.Errorf("vCenter read %s failed: %w", path, readErr)
			}
			if len(body) > maxHTTPBodyBytes {
				return fmt.Errorf("vCenter response for %s exceeded %d bytes", path, maxHTTPBodyBytes)
			}
			if decErr := json.Unmarshal(body, dst); decErr != nil {
				return fmt.Errorf("vCenter decode %s failed: %w", path, decErr)
			}
			return nil
		}

		type restHost struct {
			Name            string `json:"name"`
			ConnectionState string `json:"connection_state"`
			PowerState      string `json:"power_state"`
		}
		type restDatastore struct {
			Name       string `json:"name"`
			Type       string `json:"type"`
			Capacity   uint64 `json:"capacity"`
			FreeSpace  uint64 `json:"free_space"`
			Accessible *bool  `json:"accessible"`
		}
		type restVM struct {
			VM         string `json:"vm"`
			Name       string `json:"name"`
			PowerState string `json:"power_state"`
			CPUCount   int    `json:"cpu_count"`
			MemoryMiB  int64  `json:"memory_size_MiB"`
		}

		payload := VCenterPayload{
			Source:   "vcenter_rest",
			Endpoint: u.Host,
		}
		var warnings []string

		var rHosts []restHost
		if err := fetch("/api/vcenter/host", &rHosts); err != nil {
			return VCenterPayload{}, err
		}
		payload.Hosts = make([]HostInfo, 0, len(rHosts))
		for _, h := range rHosts {
			payload.Hosts = append(payload.Hosts, HostInfo{
				Name:            h.Name,
				ConnectionState: strings.ToLower(strings.TrimSpace(h.ConnectionState)),
				PowerState:      strings.ToLower(strings.TrimSpace(h.PowerState)),
			})
		}

		var rDS []restDatastore
		if err := fetch("/api/vcenter/datastore", &rDS); err != nil {
			warnings = append(warnings, err.Error())
			payload.Partial = true
		} else {
			payload.Datastores = make([]Datastore, 0, len(rDS))
			for _, d := range rDS {
				acc := true
				if d.Accessible != nil {
					acc = *d.Accessible
				}
				payload.Datastores = append(payload.Datastores, Datastore{
					Name:          d.Name,
					Type:          strings.ToLower(strings.TrimSpace(d.Type)),
					CapacityBytes: d.Capacity,
					FreeBytes:     d.FreeSpace,
					Accessible:    acc,
				})
			}
		}

		var rVMs []restVM
		if err := fetch("/api/vcenter/vm", &rVMs); err != nil {
			warnings = append(warnings, err.Error())
			payload.Partial = true
		} else {
			payload.VMs = make([]VMRecord, 0, len(rVMs))
			for _, vm := range rVMs {
				payload.VMs = append(payload.VMs, VMRecord{
					ID:         vm.VM,
					Name:       vm.Name,
					PowerState: strings.ToLower(strings.TrimSpace(vm.PowerState)),
					CPUCount:   vm.CPUCount,
					MemoryMiB:  vm.MemoryMiB,
				})
			}
		}
		payload.Warnings = warnings
		return payload, nil
	}
}

func sanitizeEndpointHost(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if strings.Contains(raw, "://") {
		if u, err := url.Parse(raw); err == nil && u.Host != "" {
			return u.Host
		}
	}
	if idx := strings.LastIndex(raw, "@"); idx >= 0 {
		raw = raw[idx+1:]
	}
	if idx := strings.IndexAny(raw, "/?#"); idx >= 0 {
		raw = raw[:idx]
	}
	return raw
}

func normalizeFailureCategory(cat string) string {
	switch strings.ToLower(strings.TrimSpace(cat)) {
	case "auth", "authentication", "unauthorized":
		return "auth"
	case "network", "tls", "connectivity", "dns":
		return "network"
	case "format", "corrupt", "vmdk", "ova":
		return "format"
	case "virtio", "virtio_driver", "driver":
		return "virtio_driver"
	case "storage", "storage_space", "disk_full", "enospc":
		return "storage_space"
	case "permission", "rbac", "forbidden":
		return "permission"
	case "timeout", "deadline":
		return "timeout"
	case "":
		return "other"
	default:
		return "other"
	}
}

func normalizeFormat(format string) string {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "vmdk":
		return "vmdk"
	case "ova", "ovf":
		return "ova"
	case "v2v", "virt-v2v":
		return "v2v"
	default:
		return "other"
	}
}

func finiteNonNeg(v *float64) (float64, bool) {
	if v == nil || math.IsNaN(*v) || math.IsInf(*v, 0) || *v < 0 {
		return 0, false
	}
	return *v, true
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

// Collect probes vCenter/govc discovery and import telemetry without synthetic values.
func (c *Collector) Collect(ctx context.Context, req opsanalytics.CollectRequest) (opsanalytics.TelemetrySnapshot, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return opsanalytics.UnavailableSnapshot(opsanalytics.DomainVMware, req.NodeID, req.Window, err.Error()), nil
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
		return opsanalytics.UnavailableSnapshot(opsanalytics.DomainVMware, nodeID, window, err.Error()), nil
	}
	if payload.Hosts == nil && payload.Datastores == nil && payload.VMs == nil && payload.Imports == nil {
		return opsanalytics.UnavailableSnapshot(opsanalytics.DomainVMware, nodeID, window, "vmware discovery payload is empty"), nil
	}

	now := c.sources.Now().UTC()
	var (
		hostsConnected                           int
		dsInaccessible                           int
		dsCapTotal, dsFreeTotal                  uint64
		dsMinFreeRatio                           float64
		hasDSFreeRatio                           bool
		vmsPoweredOn, virtioChecked, virtioReady int
		blockerSet                               = map[string]bool{}
		impActive, impCompleted, impFailed       int
		tpSum, tpMax                             float64
		tpCount                                  int
		formatSums                               = map[string]float64{}
		formatCounts                             = map[string]int{}
		failureTaxonomy                          = map[string]int{}
		remainingBytesTotal                      uint64
		hasRemaining                             bool
	)

	for _, h := range payload.Hosts {
		if strings.ToLower(strings.TrimSpace(h.ConnectionState)) == "connected" {
			hostsConnected++
		}
	}

	for _, ds := range payload.Datastores {
		if !ds.Accessible {
			dsInaccessible++
			continue
		}
		if ds.CapacityBytes > 0 {
			dsCapTotal += ds.CapacityBytes
			dsFreeTotal += min(ds.FreeBytes, ds.CapacityBytes)
			ratio := float64(min(ds.FreeBytes, ds.CapacityBytes)) / float64(ds.CapacityBytes)
			if !hasDSFreeRatio || ratio < dsMinFreeRatio {
				dsMinFreeRatio = ratio
				hasDSFreeRatio = true
			}
		}
	}

	for _, vm := range payload.VMs {
		ps := strings.ToLower(strings.TrimSpace(vm.PowerState))
		if ps == "powered_on" || ps == "poweredon" || ps == "running" {
			vmsPoweredOn++
		}
		if vm.VirtIOReady != nil {
			virtioChecked++
			if *vm.VirtIOReady {
				virtioReady++
			}
		}
		for _, b := range vm.Blockers {
			if trimmed := strings.TrimSpace(b); trimmed != "" {
				blockerSet[trimmed] = true
			}
		}
	}

	for _, job := range payload.Imports {
		state := strings.ToLower(strings.TrimSpace(job.State))
		switch state {
		case "active", "running":
			impActive++
			rem := job.RemainingBytes
			if rem == 0 && job.TotalBytes > 0 && job.TransferredBytes < job.TotalBytes {
				rem = job.TotalBytes - job.TransferredBytes
			}
			if rem > 0 {
				remainingBytesTotal += rem
				hasRemaining = true
			}
		case "completed", "succeeded":
			impCompleted++
		case "failed", "error", "aborted":
			impFailed++
			cat := normalizeFailureCategory(job.FailureCategory)
			failureTaxonomy[cat]++
		}

		if tp, ok := finiteNonNeg(job.ThroughputMBps); ok {
			tpSum += tp
			tpCount++
			if tpCount == 1 || tp > tpMax {
				tpMax = tp
			}
			fmtKey := normalizeFormat(job.Format)
			if fmtKey != "other" {
				formatSums[fmtKey] += tp
				formatCounts[fmtKey]++
			}
		}
	}

	series := make([]opsanalytics.SeriesPoint, 0, 24)
	if payload.Hosts != nil {
		series = append(series,
			makePoint(now, "vmware_hosts_total", float64(len(payload.Hosts)), "count"),
			makePoint(now, "vmware_hosts_connected", float64(hostsConnected), "count"),
		)
	}
	if payload.Datastores != nil {
		series = append(series,
			makePoint(now, "vmware_datastores_total", float64(len(payload.Datastores)), "count"),
			makePoint(now, "vmware_datastores_inaccessible", float64(dsInaccessible), "count"),
		)
		if dsCapTotal > 0 {
			used := dsCapTotal - dsFreeTotal
			series = append(series,
				makePoint(now, "vmware_datastore_capacity_bytes_total", float64(dsCapTotal), "bytes"),
				makePoint(now, "vmware_datastore_free_bytes_total", float64(dsFreeTotal), "bytes"),
				makePoint(now, "vmware_datastore_used_ratio", float64(used)/float64(dsCapTotal), "ratio"),
			)
		}
		if hasDSFreeRatio {
			series = append(series, makePoint(now, "vmware_datastore_min_free_ratio", dsMinFreeRatio, "ratio"))
		}
	}
	if payload.VMs != nil {
		series = append(series,
			makePoint(now, "vmware_vms_total", float64(len(payload.VMs)), "count"),
			makePoint(now, "vmware_vms_powered_on", float64(vmsPoweredOn), "count"),
		)
		if virtioChecked > 0 {
			series = append(series,
				makePoint(now, "vmware_vms_virtio_checked", float64(virtioChecked), "count"),
				makePoint(now, "vmware_vms_virtio_ready", float64(virtioReady), "count"),
				makePoint(now, "vmware_virtio_ready_ratio", float64(virtioReady)/float64(virtioChecked), "ratio"),
			)
		}
	}
	if payload.Imports != nil {
		series = append(series,
			makePoint(now, "vmware_imports_total", float64(len(payload.Imports)), "count"),
			makePoint(now, "vmware_imports_active", float64(impActive), "count"),
			makePoint(now, "vmware_imports_completed", float64(impCompleted), "count"),
			makePoint(now, "vmware_imports_failed", float64(impFailed), "count"),
		)
		if terminal := impCompleted + impFailed; terminal > 0 {
			series = append(series, makePoint(now, "vmware_import_success_ratio", float64(impCompleted)/float64(terminal), "ratio"))
		}
		if tpCount > 0 {
			avgTP := tpSum / float64(tpCount)
			series = append(series,
				makePoint(now, "vmware_import_throughput_mbps_avg", avgTP, "MB/s"),
				makePoint(now, "vmware_import_throughput_mbps_max", tpMax, "MB/s"),
			)
			for _, f := range []string{"vmdk", "ova", "v2v"} {
				if formatCounts[f] > 0 {
					series = append(series, makePoint(now, "vmware_import_"+f+"_throughput_mbps_avg", formatSums[f]/float64(formatCounts[f]), "MB/s"))
				}
			}
			if hasRemaining && avgTP > 0 {
				eta := (float64(remainingBytesTotal) / (1024.0 * 1024.0)) / avgTP
				if !math.IsNaN(eta) && !math.IsInf(eta, 0) {
					series = append(series,
						makePoint(now, "vmware_import_remaining_bytes_total", float64(remainingBytesTotal), "bytes"),
						makePoint(now, "vmware_import_eta_seconds", eta, "s"),
					)
				}
			}
		} else if hasRemaining {
			series = append(series, makePoint(now, "vmware_import_remaining_bytes_total", float64(remainingBytesTotal), "bytes"))
		}
	}

	blockers := make([]string, 0, len(blockerSet))
	for b := range blockerSet {
		blockers = append(blockers, b)
	}
	slices.Sort(blockers)

	warnings := make([]string, 0, len(payload.Warnings)+1)
	warnings = append(warnings, payload.Warnings...)
	if dsInaccessible > 0 {
		warnings = append(warnings, fmt.Sprintf("%d datastore(s) inaccessible", dsInaccessible))
	}

	availability := opsanalytics.AvailabilityAvailable
	reason := ""
	if payload.Partial || len(warnings) > 0 || (len(payload.VMs) > 0 && virtioChecked == 0) {
		availability = opsanalytics.AvailabilityDegraded
		switch {
		case len(warnings) > 0:
			reason = strings.Join(warnings, "; ")
		case len(payload.VMs) > 0 && virtioChecked == 0:
			reason = "VMware VMs discovered without VirtIO readiness inspection"
		default:
			reason = "partial VMware telemetry collected"
		}
	}

	source := strings.TrimSpace(payload.Source)
	if source == "" {
		source = "unknown"
	}
	summary := map[string]any{
		"source":          source,
		"hostCount":       len(payload.Hosts),
		"datastoreCount":  len(payload.Datastores),
		"vmCount":         len(payload.VMs),
		"importCount":     len(payload.Imports),
		"failureTaxonomy": failureTaxonomy,
		"virtioBlockers":  blockers,
	}
	if ep := sanitizeEndpointHost(payload.Endpoint); ep != "" {
		summary["endpoint"] = ep
	}
	if len(warnings) > 0 {
		summary["warnings"] = warnings
	}

	return opsanalytics.TelemetrySnapshot{
		Domain:        opsanalytics.DomainVMware,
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
