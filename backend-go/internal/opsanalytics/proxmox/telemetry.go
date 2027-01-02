// Package proxmox implements the OPERATIONS domain collector and import analyzer
// for Proxmox VE cluster health (optional REST probe), .vma & vzdump-lxc-* import
// throughput/CRC verification, unprivileged UID map readiness, and target storage sizing.
package proxmox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/sparkve/sparkved/internal/opsanalytics"
)

const (
	defaultHTTPTimeout = 10 * time.Second
	maxHTTPBodyBytes   = 4 << 20 // 4 MiB
	// storageHeadroomFactor adds 25% overhead for thin/snapshot/filesystem metadata.
	storageHeadroomFactor = 1.25
)

// ErrNotConfigured is returned by DefaultSources until a PVE REST or import source is wired.
var ErrNotConfigured = errors.New("proxmox VE/VMA telemetry source not configured")

// ClusterNode captures a single node reported by /api2/json/cluster/status.
type ClusterNode struct {
	Name   string `json:"name"`
	Online bool   `json:"online"`
	Local  bool   `json:"local,omitempty"`
	Level  string `json:"level,omitempty"`
}

// ClusterHealth captures Proxmox VE source cluster quorum and node health.
type ClusterHealth struct {
	Name    string        `json:"name,omitempty"`
	Quorate *bool         `json:"quorate,omitempty"`
	Nodes   []ClusterNode `json:"nodes"`
	Version string        `json:"version,omitempty"`
}

// ImportArtifact captures a .vma VM backup or vzdump-lxc-* container import task.
type ImportArtifact struct {
	ID                string   `json:"id"`
	Name              string   `json:"name,omitempty"`
	Format            string   `json:"format"` // vma | vzdump-lxc
	State             string   `json:"state"`  // active | completed | failed
	RawBytes          uint64   `json:"rawBytes,omitempty"`
	CompressedBytes   uint64   `json:"compressedBytes,omitempty"`
	RemainingBytes    uint64   `json:"remainingBytes,omitempty"`
	ThroughputMBps    *float64 `json:"throughputMbps,omitempty"`
	CRCVerified       *bool    `json:"crcVerified,omitempty"`
	CRCError          bool     `json:"crcError,omitempty"`
	TargetStoragePool string   `json:"targetStoragePool,omitempty"`
	DurationSeconds   *float64 `json:"durationSeconds,omitempty"`
	ErrorMessage      string   `json:"errorMessage,omitempty"`
}

// UIDMapStatus captures subuid/subgid unprivileged container mapping readiness.
type UIDMapStatus struct {
	CTID             string  `json:"ctid"`
	Unprivileged     bool    `json:"unprivileged"`
	SubUIDConfigured bool    `json:"subuidConfigured"`
	SubGIDConfigured bool    `json:"subgidConfigured"`
	MappedRangeStart *uint32 `json:"mappedRangeStart,omitempty"`
	MappedRangeCount *uint32 `json:"mappedRangeCount,omitempty"`
	Conflict         bool    `json:"conflict,omitempty"`
}

// PVEPayload holds observed Proxmox VE cluster and import telemetry.
// At least one of Cluster, Artifacts, or UIDMaps must be non-nil to indicate a valid response.
type PVEPayload struct {
	Endpoint            string           `json:"endpoint,omitempty"`
	Cluster             *ClusterHealth   `json:"cluster,omitempty"`
	Artifacts           []ImportArtifact `json:"artifacts"`
	UIDMaps             []UIDMapStatus   `json:"uidMaps"`
	TargetPoolName      string           `json:"targetPoolName,omitempty"`
	TargetPoolFreeBytes *uint64          `json:"targetPoolFreeBytes,omitempty"`
	Partial             bool             `json:"partial,omitempty"`
	Warnings            []string         `json:"warnings,omitempty"`
}

// PVEHTTPConfig configures the optional pure net/http Proxmox VE REST API probe.
// APIToken (e.g. "user@pve!token=secret") is only sent in Authorization headers and never logged.
type PVEHTTPConfig struct {
	BaseURL           string
	APIToken          string
	AllowInsecureHTTP bool
	Timeout           time.Duration
	HTTPClient        *http.Client
}

// ProbeFunc fetches real Proxmox VE cluster and import telemetry.
type ProbeFunc func(ctx context.Context) (PVEPayload, error)

// Sources injects live Proxmox probes for deterministic testing.
type Sources struct {
	Probe ProbeFunc
	Now   func() time.Time
}

// DefaultSources returns fail-closed defaults reporting unavailable telemetry.
func DefaultSources() Sources {
	return Sources{
		Probe: func(_ context.Context) (PVEPayload, error) {
			return PVEPayload{}, ErrNotConfigured
		},
		Now: func() time.Time { return time.Now().UTC() },
	}
}

// Collector implements opsanalytics.Collector for opsanalytics.DomainProxmox.
type Collector struct {
	sources Sources
}

var _ opsanalytics.Collector = (*Collector)(nil)

// NewCollector builds a Proxmox Collector using s, filling nil hooks from DefaultSources().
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

// CollectProxmoxTelemetry collects a fail-closed snapshot for opsanalytics.DomainProxmox.
func CollectProxmoxTelemetry(ctx context.Context, req opsanalytics.CollectRequest) (opsanalytics.TelemetrySnapshot, error) {
	return defaultCollector.Collect(ctx, req)
}

// NewPVEHTTPProbe constructs a pure net/http read-only probe against /api2/json/cluster/status.
func NewPVEHTTPProbe(cfg PVEHTTPConfig) ProbeFunc {
	return func(ctx context.Context) (PVEPayload, error) {
		rawURL := strings.TrimSpace(cfg.BaseURL)
		if rawURL == "" {
			return PVEPayload{}, ErrNotConfigured
		}
		u, err := url.Parse(rawURL)
		if err != nil {
			return PVEPayload{}, fmt.Errorf("invalid PVE endpoint URL: %w", err)
		}
		if u.User != nil {
			return PVEPayload{}, errors.New("PVE endpoint URL must not embed credentials")
		}
		if u.Scheme != "https" && (!cfg.AllowInsecureHTTP || u.Scheme != "http") {
			return PVEPayload{}, fmt.Errorf("PVE endpoint must use https (got %q)", u.Scheme)
		}
		if u.Host == "" {
			return PVEPayload{}, errors.New("PVE endpoint URL must include host")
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

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String()+"/api2/json/cluster/status", nil)
		if err != nil {
			return PVEPayload{}, err
		}
		req.Header.Set("Accept", "application/json")
		if tok := strings.TrimSpace(cfg.APIToken); tok != "" {
			req.Header.Set("Authorization", "PVEAPIToken="+tok)
		}
		resp, err := client.Do(req)
		if err != nil {
			return PVEPayload{}, errors.New("PVE GET /api2/json/cluster/status failed")
		}
		defer func() { _ = resp.Body.Close() }()
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			return PVEPayload{}, fmt.Errorf("PVE authentication failed (HTTP %d)", resp.StatusCode)
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return PVEPayload{}, fmt.Errorf("PVE cluster status returned HTTP %d", resp.StatusCode)
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, maxHTTPBodyBytes+1))
		if err != nil {
			return PVEPayload{}, fmt.Errorf("PVE response read failed: %w", err)
		}
		if len(body) > maxHTTPBodyBytes {
			return PVEPayload{}, fmt.Errorf("PVE response exceeded %d bytes", maxHTTPBodyBytes)
		}

		type pveStatusEntry struct {
			Type    string `json:"type"`
			Name    string `json:"name"`
			Quorate *int   `json:"quorate"`
			Online  int    `json:"online"`
			Local   int    `json:"local"`
			Level   string `json:"level"`
			Version int    `json:"version"`
		}
		type pveEnvelope struct {
			Data []pveStatusEntry `json:"data"`
		}
		var env pveEnvelope
		if err := json.Unmarshal(body, &env); err != nil {
			return PVEPayload{}, fmt.Errorf("PVE cluster status decode failed: %w", err)
		}

		cluster := &ClusterHealth{Nodes: make([]ClusterNode, 0)}
		for _, item := range env.Data {
			switch strings.ToLower(strings.TrimSpace(item.Type)) {
			case "cluster":
				cluster.Name = item.Name
				if item.Quorate != nil {
					q := *item.Quorate == 1
					cluster.Quorate = &q
				}
				if item.Version > 0 {
					cluster.Version = fmt.Sprintf("%d", item.Version)
				}
			case "node":
				cluster.Nodes = append(cluster.Nodes, ClusterNode{
					Name:   item.Name,
					Online: item.Online == 1,
					Local:  item.Local == 1,
					Level:  item.Level,
				})
			}
		}

		return PVEPayload{
			Endpoint: u.Host,
			Cluster:  cluster,
		}, nil
	}
}

func normalizeArtifactFormat(format, name string) string {
	f := strings.ToLower(strings.TrimSpace(format))
	switch {
	case f == "vma" || strings.HasSuffix(strings.ToLower(name), ".vma") || strings.Contains(strings.ToLower(name), ".vma."):
		return "vma"
	case f == "vzdump-lxc" || f == "lxc" || strings.HasPrefix(strings.ToLower(name), "vzdump-lxc-"):
		return "vzdump-lxc"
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

// Collect probes Proxmox VE cluster health, .vma/vzdump-lxc imports, UID maps, and storage sizing.
func (c *Collector) Collect(ctx context.Context, req opsanalytics.CollectRequest) (opsanalytics.TelemetrySnapshot, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return opsanalytics.UnavailableSnapshot(opsanalytics.DomainProxmox, req.NodeID, req.Window, err.Error()), nil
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
		return opsanalytics.UnavailableSnapshot(opsanalytics.DomainProxmox, nodeID, window, err.Error()), nil
	}
	if payload.Cluster == nil && payload.Artifacts == nil && payload.UIDMaps == nil {
		return opsanalytics.UnavailableSnapshot(opsanalytics.DomainProxmox, nodeID, window, "proxmox telemetry payload is empty"), nil
	}

	now := c.sources.Now().UTC()
	series := make([]opsanalytics.SeriesPoint, 0, 26)
	warnings := make([]string, 0, len(payload.Warnings)+2)
	warnings = append(warnings, payload.Warnings...)

	var nodesOnline int
	if payload.Cluster != nil {
		if payload.Cluster.Quorate != nil {
			qVal := 0.0
			if *payload.Cluster.Quorate {
				qVal = 1.0
			}
			series = append(series, makePoint(now, "proxmox_cluster_quorate", qVal, "bool"))
		} else {
			warnings = append(warnings, "proxmox cluster quorum state missing")
		}
		if len(payload.Cluster.Nodes) > 0 {
			for _, n := range payload.Cluster.Nodes {
				if n.Online {
					nodesOnline++
				}
			}
			series = append(series,
				makePoint(now, "proxmox_cluster_nodes_total", float64(len(payload.Cluster.Nodes)), "count"),
				makePoint(now, "proxmox_cluster_nodes_online", float64(nodesOnline), "count"),
			)
		}
	}

	var (
		impActive, impCompleted, impFailed int
		vmaSum, lxcSum, allTPSum           float64
		vmaCount, lxcCount, allTPCount     int
		crcVerifiedCount, crcFailedCount   int
		crcObserved                        bool
		remainingBytesTotal                uint64
		hasRemaining                       bool
		activeRawBytes, allRawBytes        uint64
		missingArtifactTelemetry           bool
	)

	for _, art := range payload.Artifacts {
		state := strings.ToLower(strings.TrimSpace(art.State))
		allRawBytes += art.RawBytes
		switch state {
		case "active", "running":
			impActive++
			activeRawBytes += art.RawBytes
			if art.RemainingBytes > 0 {
				remainingBytesTotal += art.RemainingBytes
				hasRemaining = true
			}
		case "completed", "succeeded":
			impCompleted++
		case "failed", "error", "aborted":
			impFailed++
		}

		if art.CRCError {
			crcFailedCount++
			crcObserved = true
		} else if art.CRCVerified != nil {
			crcObserved = true
			if *art.CRCVerified {
				crcVerifiedCount++
			} else {
				crcFailedCount++
			}
		} else if state == "completed" {
			missingArtifactTelemetry = true
		}

		if tp, ok := finiteNonNeg(art.ThroughputMBps); ok {
			allTPSum += tp
			allTPCount++
			switch normalizeArtifactFormat(art.Format, art.Name) {
			case "vma":
				vmaSum += tp
				vmaCount++
			case "vzdump-lxc":
				lxcSum += tp
				lxcCount++
			}
		} else if state == "active" {
			missingArtifactTelemetry = true
		}
	}

	if payload.Artifacts != nil {
		series = append(series,
			makePoint(now, "proxmox_imports_total", float64(len(payload.Artifacts)), "count"),
			makePoint(now, "proxmox_imports_active", float64(impActive), "count"),
			makePoint(now, "proxmox_imports_completed", float64(impCompleted), "count"),
			makePoint(now, "proxmox_imports_failed", float64(impFailed), "count"),
		)
		if terminal := impCompleted + impFailed; terminal > 0 {
			series = append(series,
				makePoint(now, "proxmox_import_success_ratio", float64(impCompleted)/float64(terminal), "ratio"),
				makePoint(now, "proxmox_import_error_ratio", float64(impFailed)/float64(terminal), "ratio"),
			)
		}
		if vmaCount > 0 {
			series = append(series, makePoint(now, "proxmox_vma_throughput_mbps_avg", vmaSum/float64(vmaCount), "MB/s"))
		}
		if lxcCount > 0 {
			series = append(series, makePoint(now, "proxmox_lxc_vzdump_throughput_mbps_avg", lxcSum/float64(lxcCount), "MB/s"))
		}
		if crcObserved {
			series = append(series,
				makePoint(now, "proxmox_import_crc_verified_count", float64(crcVerifiedCount), "count"),
				makePoint(now, "proxmox_import_crc_failed_count", float64(crcFailedCount), "count"),
			)
		}
		if hasRemaining {
			series = append(series, makePoint(now, "proxmox_import_remaining_bytes_total", float64(remainingBytesTotal), "bytes"))
			if allTPCount > 0 {
				avgTP := allTPSum / float64(allTPCount)
				if avgTP > 0 {
					eta := (float64(remainingBytesTotal) / (1024.0 * 1024.0)) / avgTP
					if !math.IsNaN(eta) && !math.IsInf(eta, 0) {
						series = append(series, makePoint(now, "proxmox_import_eta_seconds", eta, "s"))
					}
				}
			}
		}
	}

	var (
		unprivTotal, unprivReady, unprivConflicts int
	)
	for _, um := range payload.UIDMaps {
		if !um.Unprivileged {
			continue
		}
		unprivTotal++
		if um.Conflict {
			unprivConflicts++
		}
		if um.SubUIDConfigured && um.SubGIDConfigured && !um.Conflict {
			unprivReady++
		}
	}
	if unprivTotal > 0 {
		series = append(series,
			makePoint(now, "proxmox_unprivileged_ct_total", float64(unprivTotal), "count"),
			makePoint(now, "proxmox_unprivileged_uidmap_ready", float64(unprivReady), "count"),
			makePoint(now, "proxmox_unprivileged_uidmap_conflicts", float64(unprivConflicts), "count"),
			makePoint(now, "proxmox_unprivileged_uidmap_ready_ratio", float64(unprivReady)/float64(unprivTotal), "ratio"),
		)
	}

	// Target storage sizing recommendation based on active raw bytes (or total raw bytes if no active jobs).
	requiredBytes := activeRawBytes
	if requiredBytes == 0 {
		requiredBytes = allRawBytes
	}
	var recommendedBytes uint64
	if requiredBytes > 0 {
		recommendedBytes = uint64(math.Ceil(float64(requiredBytes) * storageHeadroomFactor))
		series = append(series,
			makePoint(now, "proxmox_target_storage_required_bytes", float64(requiredBytes), "bytes"),
			makePoint(now, "proxmox_target_storage_recommended_bytes", float64(recommendedBytes), "bytes"),
		)
	}
	if payload.TargetPoolFreeBytes != nil {
		free := *payload.TargetPoolFreeBytes
		series = append(series, makePoint(now, "proxmox_target_storage_free_bytes", float64(free), "bytes"))
		if recommendedBytes > 0 {
			var shortfall uint64
			if recommendedBytes > free {
				shortfall = recommendedBytes - free
			}
			series = append(series, makePoint(now, "proxmox_target_storage_shortfall_bytes", float64(shortfall), "bytes"))
		}
	}

	if missingArtifactTelemetry {
		warnings = append(warnings, "one or more Proxmox import artifacts missing throughput or CRC status")
	}

	availability := opsanalytics.AvailabilityAvailable
	reason := ""
	if payload.Partial || len(warnings) > 0 {
		availability = opsanalytics.AvailabilityDegraded
		if len(warnings) > 0 {
			reason = strings.Join(warnings, "; ")
		} else {
			reason = "partial Proxmox telemetry collected"
		}
	}

	summary := map[string]any{
		"artifactCount":         len(payload.Artifacts),
		"unprivilegedCTCount":   unprivTotal,
		"crcVerifiedCount":      crcVerifiedCount,
		"crcFailedCount":        crcFailedCount,
		"storageHeadroomFactor": storageHeadroomFactor,
	}
	if payload.Cluster != nil {
		summary["clusterName"] = payload.Cluster.Name
		summary["clusterNodes"] = len(payload.Cluster.Nodes)
		summary["clusterNodesOnline"] = nodesOnline
	}
	if requiredBytes > 0 {
		summary["recommendedTargetBytes"] = recommendedBytes
		summary["targetPoolName"] = payload.TargetPoolName
	}
	if len(warnings) > 0 {
		summary["warnings"] = warnings
	}

	return opsanalytics.TelemetrySnapshot{
		Domain:        opsanalytics.DomainProxmox,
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
