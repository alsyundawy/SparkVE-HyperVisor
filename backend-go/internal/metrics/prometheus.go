// Package metrics renders live SparkVE host and control-plane telemetry in Prometheus text format.
// It enforces a strict low-cardinality label allowlist and a hard per-node series cap (<= 5,000).
package metrics

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const (
	// MaxSeriesPerNode is the hard per-node Prometheus exposition series limit.
	MaxSeriesPerNode = 5000
	// MaxLabelValueLen caps sanitized label values to bound cardinality and payload size.
	MaxLabelValueLen = 128
	// reservedMetaSeries reserves slots for emitted/dropped cardinality self-metrics.
	reservedMetaSeries = 2
)

// allowedLabelKeys enforces the strict low-cardinality label allowlist.
// High-cardinality ephemeral identifiers (IP, email, request_id, session_id, token_id, pid, etc.) are rejected.
var allowedLabelKeys = map[string]bool{
	// Backward-compatible existing exposition labels.
	"version":    true,
	"hostname":   true,
	"available":  true,
	"configured": true,
	"subsystem":  true,
	// Track T.2.1 canonical low-cardinality labels.
	"node":           true,
	"device":         true,
	"nic":            true,
	"pool":           true,
	"vmid":           true,
	"ctid":           true,
	"route_template": true,
	// Bounded static enum labels required by specific metric families.
	"resource":     true,
	"mode":         true,
	"state":        true,
	"status_class": true,
	"unit":         true,
	"cert":         true,
	"token_class":  true,
	"plane":        true,
	"le":           true,
}

var (
	uuidSegmentRE = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	hexIDRE       = regexp.MustCompile(`^[0-9a-fA-F]{12,}$`)
	digitsRE      = regexp.MustCompile(`^[0-9]+$`)
)

// BlockDeviceMetrics captures observed per-device block I/O telemetry from /proc/diskstats.
type BlockDeviceMetrics struct {
	Device              string
	ReadIOPS            float64
	WriteIOPS           float64
	ReadBytesPerSecond  float64
	WriteBytesPerSecond float64
	AwaitMs             float64
	AvgQueueSize        float64
	UtilRatio           float64
}

// NICMetrics captures observed per-interface network counters and rates from /proc/net/dev.
type NICMetrics struct {
	NIC              string
	RxBytesPerSecond float64
	TxBytesPerSecond float64
	RxPacketsPerSec  float64
	TxPacketsPerSec  float64
	RxDropsTotal     uint64
	TxDropsTotal     uint64
	RxErrorsTotal    uint64
	TxErrorsTotal    uint64
}

// PSIMetrics captures observed Linux Pressure Stall Information ratios (0..1).
type PSIMetrics struct {
	Resource string  // cpu | memory | io
	Mode     string  // some | full
	Avg10    float64 // 0..1 ratio
	Avg60    float64 // 0..1 ratio
}

// ZFSPoolMetrics captures observed per-pool OpenZFS performance and health metrics.
type ZFSPoolMetrics struct {
	Pool               string
	FragmentationRatio float64
	IOPS               float64
	BandwidthBytesSec  float64
	CapacityUsedRatio  float64
}

// CephPoolMetrics captures observed per-pool Ceph IOPS and throughput metrics.
type CephPoolMetrics struct {
	Pool              string
	IOPS              float64
	BandwidthBytesSec float64
}

// KnetLinkMetrics captures observed Corosync knet link RTT and packet loss metrics.
type KnetLinkMetrics struct {
	NIC             string
	RTTMs           float64
	PacketLossRatio float64
}

// HistogramBucket represents one cumulative bucket in a Prometheus histogram.
type HistogramBucket struct {
	LE    float64
	Count uint64
}

// HTTPLatencyMetrics captures observed route-template latency histogram data.
type HTTPLatencyMetrics struct {
	RouteTemplate string
	Buckets       []HistogramBucket
	SumSeconds    float64
	Count         uint64
	Requests2xx   uint64
	Requests4xx   uint64
	Requests5xx   uint64
}

// VMMetrics captures observed per-VM libvirt telemetry.
type VMMetrics struct {
	VMID              string
	CPUUsageRatio     float64
	MemoryUsedBytes   uint64
	DiskIOPS          float64
	NetBytesPerSecond float64
}

// CTMetrics captures observed per-container LXC cgroup v2 telemetry.
type CTMetrics struct {
	CTID            string
	CPUUsageRatio   float64
	MemoryUsedBytes uint64
	PIDsCurrent     uint64
	OOMKillsTotal   uint64
}

// BackupRPOMetrics captures observed backup freshness and RPO target per pool.
type BackupRPOMetrics struct {
	Pool                  string
	LastSuccessAgeSeconds float64
	RPOSeconds            float64
}

// SMARTDeviceMetrics captures observed disk SMART/NVMe wear and temperature metrics.
type SMARTDeviceMetrics struct {
	Device         string
	Healthy        bool
	TemperatureC   *float64
	PercentageUsed *float64
	MediaErrors    *uint64
}

// SystemdUnitMetrics captures failed status for a critical systemd unit.
type SystemdUnitMetrics struct {
	Unit   string
	Failed bool
}

// ExpiryMetric captures seconds until expiry for a TLS certificate or API token class.
type ExpiryMetric struct {
	Label   string // cert role or token_class enum
	Seconds float64
}

// SLAMetrics captures observed control-plane or data-plane error budget and burn rates.
type SLAMetrics struct {
	Plane                     string // control | data
	ErrorBudgetRemainingRatio float64
	BurnRate5m                *float64
	BurnRate30m               *float64
	BurnRate1h                *float64
	BurnRate6h                *float64
	BurnRate3d                *float64
}

// Snapshot captures a point-in-time read of real host and daemon metrics.
// All fields added after SubsystemAvailable are optional and omitted when nil/empty
// so absent probes never emit synthetic zero values.
type Snapshot struct {
	// Original 19-metric backward-compatible fields.
	Version            string
	Hostname           string
	CPUCores           int
	CPUUsagePercent    float64
	MemoryTotalBytes   uint64
	MemoryUsedBytes    uint64
	DiskTotalBytes     uint64
	DiskUsedBytes      uint64
	LoadAvg1           float64
	UptimeSeconds      float64
	VMsTotal           int
	VMsRunning         int
	CorosyncAvailable  bool
	CorosyncQuorate    bool
	CorosyncNodes      int
	EtcdConfigured     bool
	EtcdHealthy        int
	EtcdTotal          int
	CephAvailable      bool
	CephHealthy        bool
	EventsPublished    uint64
	EventsDropped      uint64
	SubsystemAvailable map[string]bool

	// Optional Track T.2.1 extended telemetry fields (nil/empty => omitted).
	Node                   string
	CPUUserRatio           *float64
	CPUSystemRatio         *float64
	CPUIOWaitRatio         *float64
	CPUStealRatio          *float64
	CPUIRQRatio            *float64
	MemoryAvailableBytes   *uint64
	MemoryCachedBytes      *uint64
	MemoryBuffersBytes     *uint64
	MemorySlabBytes        *uint64
	MemoryDirtyBytes       *uint64
	VMStatOOMKillTotal     *uint64
	VMStatPGMajFaultTotal  *uint64
	KSMPagesShared         *uint64
	KSMPagesSharing        *uint64
	KSMSavedBytes          *uint64
	PSI                    []PSIMetrics
	BlockDevices           []BlockDeviceMetrics
	NICs                   []NICMetrics
	TCPStates              map[string]uint64
	TCPRetransmitsTotal    *uint64
	ConntrackEntries       *uint64
	ConntrackMax           *uint64
	ChronyOffsetMs         *float64
	ChronyStratum          *float64
	ZFSARCHitRatio         *float64
	ZFSARCSizeBytes        *uint64
	ZFSPools               []ZFSPoolMetrics
	CephPools              []CephPoolMetrics
	CephOSDsTotal          *int
	CephOSDsUp             *int
	CephOSDsIn             *int
	KnetLinks              []KnetLinkMetrics
	EtcdDBSizeBytes        *uint64
	EtcdDBQuotaBytes       *uint64
	EtcdWALFsyncP99Seconds *float64
	EtcdLeaderChangesTotal *uint64
	PGConnectionsActive    *int
	PGConnectionsIdle      *int
	PGConnectionsIdleInTx  *int
	PGReplicationLagBytes  *uint64
	PGTableBloatRatio      *float64
	PGCacheHitRatio        *float64
	PGErrorsTotal          *uint64
	PGDroppedWritesTotal   *uint64
	HTTPLatency            []HTTPLatencyMetrics
	VMs                    []VMMetrics
	CTs                    []CTMetrics
	BackupRPOs             []BackupRPOMetrics
	SMARTDevices           []SMARTDeviceMetrics
	SystemdUnits           []SystemdUnitMetrics
	TLSCertExpiries        []ExpiryMetric
	APITokenExpiries       []ExpiryMetric
	SLA                    []SLAMetrics
	// ExtraLabels allows tests/callers to attach custom metadata labels that are
	// filtered strictly through allowedLabelKeys on the build info series only if permitted.
	ExtraLabels map[string]string
}

type labelPair struct {
	key string
	val string
}

func escapeLabel(v string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`)
	return r.Replace(v)
}

func sanitizeLabelValue(key, v string) string {
	if key == "route_template" {
		v = sanitizeRouteTemplate(v)
	}
	if len(v) > MaxLabelValueLen {
		v = v[:MaxLabelValueLen]
	}
	return escapeLabel(v)
}

// sanitizeRouteTemplate strips query parameters and collapses raw IDs/UUIDs to ":id".
func sanitizeRouteTemplate(raw string) string {
	s := strings.TrimSpace(raw)
	if idx := strings.IndexAny(s, "?#"); idx >= 0 {
		s = s[:idx]
	}
	if s == "" {
		return "/"
	}
	parts := strings.Split(s, "/")
	for i, p := range parts {
		if p == "" || strings.HasPrefix(p, ":") || strings.HasPrefix(p, "{") {
			continue
		}
		if uuidSegmentRE.MatchString(p) || hexIDRE.MatchString(p) || digitsRE.MatchString(p) {
			parts[i] = ":id"
		}
	}
	return strings.Join(parts, "/")
}

func sanitizeFloat(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return v
}

func finiteFloat(p *float64) (float64, bool) {
	if p == nil || math.IsNaN(*p) || math.IsInf(*p, 0) {
		return 0, false
	}
	return *p, true
}

func boolFloat(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

type seriesWriter struct {
	b             strings.Builder
	headerWritten map[string]bool
	emitted       int
	dropped       int
	dataLimit     int
}

func newSeriesWriter() *seriesWriter {
	w := &seriesWriter{
		headerWritten: make(map[string]bool, 96),
		dataLimit:     MaxSeriesPerNode - reservedMetaSeries,
	}
	w.b.Grow(8192)
	return w
}

func (w *seriesWriter) write(family, sampleName, help, typ string, labels []labelPair, valueStr string) {
	if w.emitted >= w.dataLimit {
		w.dropped++
		return
	}
	if !w.headerWritten[family] {
		fmt.Fprintf(&w.b, "# HELP %s %s\n", family, help)
		fmt.Fprintf(&w.b, "# TYPE %s %s\n", family, typ)
		w.headerWritten[family] = true
	}
	w.b.WriteString(sampleName)
	wroteLabel := false
	for _, lp := range labels {
		if !allowedLabelKeys[lp.key] {
			continue
		}
		if !wroteLabel {
			w.b.WriteByte('{')
			wroteLabel = true
		} else {
			w.b.WriteByte(',')
		}
		w.b.WriteString(lp.key)
		w.b.WriteString(`="`)
		w.b.WriteString(sanitizeLabelValue(lp.key, lp.val))
		w.b.WriteByte('"')
	}
	if wroteLabel {
		w.b.WriteByte('}')
	}
	w.b.WriteByte(' ')
	w.b.WriteString(valueStr)
	w.b.WriteByte('\n')
	w.emitted++
}

func (w *seriesWriter) writeGaugeFloat(name, help string, labels []labelPair, v float64, fmtStr string) {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return
	}
	w.write(name, name, help, "gauge", labels, fmt.Sprintf(fmtStr, v))
}

func (w *seriesWriter) writeOptGaugeFloat(name, help string, labels []labelPair, p *float64, fmtStr string) {
	v, ok := finiteFloat(p)
	if !ok {
		return
	}
	w.write(name, name, help, "gauge", labels, fmt.Sprintf(fmtStr, v))
}

func (w *seriesWriter) writeOptGaugeUint(name, help string, labels []labelPair, p *uint64) {
	if p == nil {
		return
	}
	w.write(name, name, help, "gauge", labels, strconv.FormatUint(*p, 10))
}

func (w *seriesWriter) writeOptGaugeInt(name, help string, labels []labelPair, p *int) {
	if p == nil {
		return
	}
	w.write(name, name, help, "gauge", labels, strconv.Itoa(*p))
}

func (w *seriesWriter) writeOptCounterUint(name, help string, labels []labelPair, p *uint64) {
	if p == nil {
		return
	}
	w.write(name, name, help, "counter", labels, strconv.FormatUint(*p, 10))
}

func (w *seriesWriter) finish() string {
	emittedTotal := w.emitted + reservedMetaSeries
	fmt.Fprintf(&w.b, "# HELP sparkve_metrics_series_emitted Total Prometheus series lines emitted in this scrape (capped at %d).\n", MaxSeriesPerNode)
	fmt.Fprintf(&w.b, "# TYPE sparkve_metrics_series_emitted gauge\n")
	fmt.Fprintf(&w.b, "sparkve_metrics_series_emitted %d\n", emittedTotal)
	fmt.Fprintf(&w.b, "# HELP sparkve_metrics_series_dropped_total Series dropped due to per-node cardinality cap (%d).\n", MaxSeriesPerNode)
	fmt.Fprintf(&w.b, "# TYPE sparkve_metrics_series_dropped_total gauge\n")
	fmt.Fprintf(&w.b, "sparkve_metrics_series_dropped_total %d\n", w.dropped)
	return w.b.String()
}

// RenderPrometheus returns Prometheus text exposition format (version 0.0.4).
func RenderPrometheus(s Snapshot) string {
	w := newSeriesWriter()
	host := s.Hostname
	ver := s.Version
	node := strings.TrimSpace(s.Node)
	if node == "" {
		node = host
	}

	// Build-info labels (filtering ExtraLabels through strict allowlist).
	buildLabels := []labelPair{{key: "version", val: ver}, {key: "hostname", val: host}}
	if len(s.ExtraLabels) > 0 {
		keys := make([]string, 0, len(s.ExtraLabels))
		for k := range s.ExtraLabels {
			if k != "version" && k != "hostname" && allowedLabelKeys[k] {
				keys = append(keys, k)
			}
		}
		sort.Strings(keys)
		for _, k := range keys {
			buildLabels = append(buildLabels, labelPair{key: k, val: s.ExtraLabels[k]})
		}
	}

	// 1–18: Original unconditional metrics (100% backward compatible).
	w.write("sparkve_build_info", "sparkve_build_info",
		"SparkVE control-plane daemon build metadata.", "gauge", buildLabels, "1")
	w.write("sparkve_host_cpu_cores", "sparkve_host_cpu_cores",
		"Number of logical CPU cores detected on host.", "gauge",
		[]labelPair{{key: "hostname", val: host}}, strconv.Itoa(s.CPUCores))
	w.write("sparkve_host_cpu_usage_ratio", "sparkve_host_cpu_usage_ratio",
		"Fraction of CPU busy (0..1) from /proc/stat.", "gauge",
		[]labelPair{{key: "hostname", val: host}}, fmt.Sprintf("%.6f", sanitizeFloat(s.CPUUsagePercent/100.0)))
	w.write("sparkve_host_memory_bytes_total", "sparkve_host_memory_bytes_total",
		"Total physical RAM in bytes from /proc/meminfo.", "gauge",
		[]labelPair{{key: "hostname", val: host}}, strconv.FormatUint(s.MemoryTotalBytes, 10))
	w.write("sparkve_host_memory_bytes_used", "sparkve_host_memory_bytes_used",
		"Used physical RAM in bytes from /proc/meminfo.", "gauge",
		[]labelPair{{key: "hostname", val: host}}, strconv.FormatUint(s.MemoryUsedBytes, 10))
	w.write("sparkve_host_disk_bytes_total", "sparkve_host_disk_bytes_total",
		"Root filesystem capacity in bytes.", "gauge",
		[]labelPair{{key: "hostname", val: host}}, strconv.FormatUint(s.DiskTotalBytes, 10))
	w.write("sparkve_host_disk_bytes_used", "sparkve_host_disk_bytes_used",
		"Root filesystem used bytes.", "gauge",
		[]labelPair{{key: "hostname", val: host}}, strconv.FormatUint(s.DiskUsedBytes, 10))
	w.write("sparkve_host_load1", "sparkve_host_load1",
		"Host 1-minute load average.", "gauge",
		[]labelPair{{key: "hostname", val: host}}, fmt.Sprintf("%.4f", sanitizeFloat(s.LoadAvg1)))
	w.write("sparkve_host_uptime_seconds", "sparkve_host_uptime_seconds",
		"Host uptime in seconds from /proc/uptime.", "counter",
		[]labelPair{{key: "hostname", val: host}}, fmt.Sprintf("%.2f", sanitizeFloat(s.UptimeSeconds)))
	w.write("sparkve_vms_total", "sparkve_vms_total",
		"Number of libvirt domains observed.", "gauge",
		[]labelPair{{key: "hostname", val: host}}, strconv.Itoa(s.VMsTotal))
	w.write("sparkve_vms_running", "sparkve_vms_running",
		"Number of running libvirt domains observed.", "gauge",
		[]labelPair{{key: "hostname", val: host}}, strconv.Itoa(s.VMsRunning))
	w.write("sparkve_corosync_quorate", "sparkve_corosync_quorate",
		"Whether Corosync reports quorum (1=yes, 0=no).", "gauge",
		[]labelPair{{key: "available", val: strconv.FormatBool(s.CorosyncAvailable)}}, fmt.Sprintf("%.0f", boolFloat(s.CorosyncQuorate)))
	w.write("sparkve_corosync_nodes", "sparkve_corosync_nodes",
		"Observed Corosync cluster node count.", "gauge", nil, strconv.Itoa(s.CorosyncNodes))
	w.write("sparkve_etcd_healthy_members", "sparkve_etcd_healthy_members",
		"Healthy etcd cluster member count.", "gauge",
		[]labelPair{{key: "configured", val: strconv.FormatBool(s.EtcdConfigured)}}, strconv.Itoa(s.EtcdHealthy))
	w.write("sparkve_etcd_total_members", "sparkve_etcd_total_members",
		"Total etcd cluster member count.", "gauge",
		[]labelPair{{key: "configured", val: strconv.FormatBool(s.EtcdConfigured)}}, strconv.Itoa(s.EtcdTotal))
	w.write("sparkve_ceph_healthy", "sparkve_ceph_healthy",
		"Whether Ceph reports HEALTH_OK (1=yes, 0=no).", "gauge",
		[]labelPair{{key: "available", val: strconv.FormatBool(s.CephAvailable)}}, fmt.Sprintf("%.0f", boolFloat(s.CephHealthy)))
	w.write("sparkve_events_published_total", "sparkve_events_published_total",
		"Total SSE events published by the control-plane hub.", "counter", nil, strconv.FormatUint(s.EventsPublished, 10))
	w.write("sparkve_events_dropped_total", "sparkve_events_dropped_total",
		"Total SSE events dropped due to slow clients.", "counter", nil, strconv.FormatUint(s.EventsDropped, 10))

	// 19: Subsystem availability.
	if len(s.SubsystemAvailable) > 0 {
		names := make([]string, 0, len(s.SubsystemAvailable))
		for k := range s.SubsystemAvailable {
			names = append(names, k)
		}
		sort.Strings(names)
		for _, k := range names {
			w.write("sparkve_subsystem_available", "sparkve_subsystem_available",
				"Host subsystem probe readiness (1=available, 0=missing).", "gauge",
				[]labelPair{{key: "hostname", val: host}, {key: "subsystem", val: k}},
				fmt.Sprintf("%.0f", boolFloat(s.SubsystemAvailable[k])))
		}
	}

	nodeLbl := []labelPair{{key: "node", val: node}}

	// Host CPU breakdown, meminfo, vmstat & KSM.
	w.writeOptGaugeFloat("sparkve_host_cpu_user_ratio", "CPU user-space busy ratio (0..1).", nodeLbl, s.CPUUserRatio, "%.6f")
	w.writeOptGaugeFloat("sparkve_host_cpu_system_ratio", "CPU kernel-space busy ratio (0..1).", nodeLbl, s.CPUSystemRatio, "%.6f")
	w.writeOptGaugeFloat("sparkve_host_cpu_iowait_ratio", "CPU I/O wait ratio (0..1).", nodeLbl, s.CPUIOWaitRatio, "%.6f")
	w.writeOptGaugeFloat("sparkve_host_cpu_steal_ratio", "CPU steal ratio (0..1).", nodeLbl, s.CPUStealRatio, "%.6f")
	w.writeOptGaugeFloat("sparkve_host_cpu_irq_ratio", "CPU IRQ/softirq busy ratio (0..1).", nodeLbl, s.CPUIRQRatio, "%.6f")
	w.writeOptGaugeUint("sparkve_host_memory_available_bytes", "Available physical RAM in bytes.", nodeLbl, s.MemoryAvailableBytes)
	w.writeOptGaugeUint("sparkve_host_memory_cached_bytes", "Page cache RAM in bytes.", nodeLbl, s.MemoryCachedBytes)
	w.writeOptGaugeUint("sparkve_host_memory_buffers_bytes", "Kernel buffer RAM in bytes.", nodeLbl, s.MemoryBuffersBytes)
	w.writeOptGaugeUint("sparkve_host_memory_slab_bytes", "Kernel slab allocator RAM in bytes.", nodeLbl, s.MemorySlabBytes)
	w.writeOptGaugeUint("sparkve_host_memory_dirty_bytes", "Dirty page RAM waiting for writeback in bytes.", nodeLbl, s.MemoryDirtyBytes)
	w.writeOptCounterUint("sparkve_host_vmstat_oom_kill_total", "Total Linux OOM killer invocations from /proc/vmstat.", nodeLbl, s.VMStatOOMKillTotal)
	w.writeOptCounterUint("sparkve_host_vmstat_pgmajfault_total", "Total major page faults from /proc/vmstat.", nodeLbl, s.VMStatPGMajFaultTotal)
	w.writeOptGaugeUint("sparkve_ksm_pages_shared", "KSM shared pages count.", nodeLbl, s.KSMPagesShared)
	w.writeOptGaugeUint("sparkve_ksm_pages_sharing", "KSM pages sharing duplicates count.", nodeLbl, s.KSMPagesSharing)
	w.writeOptGaugeUint("sparkve_ksm_saved_bytes", "Estimated memory saved by KSM deduplication in bytes.", nodeLbl, s.KSMSavedBytes)

	// Linux PSI pressure.
	for _, psi := range s.PSI {
		lbl := []labelPair{{key: "node", val: node}, {key: "resource", val: psi.Resource}, {key: "mode", val: psi.Mode}}
		w.writeGaugeFloat("sparkve_host_psi_avg10_ratio", "Linux PSI 10s stall ratio (0..1).", lbl, psi.Avg10, "%.6f")
		w.writeGaugeFloat("sparkve_host_psi_avg60_ratio", "Linux PSI 60s stall ratio (0..1).", lbl, psi.Avg60, "%.6f")
	}

	// Block devices (/proc/diskstats).
	for _, bd := range s.BlockDevices {
		lbl := []labelPair{{key: "node", val: node}, {key: "device", val: bd.Device}}
		w.writeGaugeFloat("sparkve_block_read_iops", "Block device read operations per second.", lbl, bd.ReadIOPS, "%.2f")
		w.writeGaugeFloat("sparkve_block_write_iops", "Block device write operations per second.", lbl, bd.WriteIOPS, "%.2f")
		w.writeGaugeFloat("sparkve_block_read_bytes_per_second", "Block device read throughput in bytes/s.", lbl, bd.ReadBytesPerSecond, "%.2f")
		w.writeGaugeFloat("sparkve_block_write_bytes_per_second", "Block device write throughput in bytes/s.", lbl, bd.WriteBytesPerSecond, "%.2f")
		w.writeGaugeFloat("sparkve_block_await_ms", "Block device average I/O wait latency in milliseconds.", lbl, bd.AwaitMs, "%.3f")
		w.writeGaugeFloat("sparkve_block_avg_queue_size", "Block device average request queue depth (avgqu-sz).", lbl, bd.AvgQueueSize, "%.3f")
		w.writeGaugeFloat("sparkve_block_util_ratio", "Block device utilization ratio (0..1).", lbl, bd.UtilRatio, "%.6f")
	}

	// Per-NIC network counters (/proc/net/dev).
	for _, nic := range s.NICs {
		lbl := []labelPair{{key: "node", val: node}, {key: "nic", val: nic.NIC}}
		w.writeGaugeFloat("sparkve_nic_rx_bytes_per_second", "NIC receive throughput in bytes/s.", lbl, nic.RxBytesPerSecond, "%.2f")
		w.writeGaugeFloat("sparkve_nic_tx_bytes_per_second", "NIC transmit throughput in bytes/s.", lbl, nic.TxBytesPerSecond, "%.2f")
		w.writeGaugeFloat("sparkve_nic_rx_packets_per_second", "NIC receive packet rate in packets/s.", lbl, nic.RxPacketsPerSec, "%.2f")
		w.writeGaugeFloat("sparkve_nic_tx_packets_per_second", "NIC transmit packet rate in packets/s.", lbl, nic.TxPacketsPerSec, "%.2f")
		w.write("sparkve_nic_rx_drops_total", "sparkve_nic_rx_drops_total", "Total NIC receive dropped packets.", "counter", lbl, strconv.FormatUint(nic.RxDropsTotal, 10))
		w.write("sparkve_nic_tx_drops_total", "sparkve_nic_tx_drops_total", "Total NIC transmit dropped packets.", "counter", lbl, strconv.FormatUint(nic.TxDropsTotal, 10))
		w.write("sparkve_nic_rx_errors_total", "sparkve_nic_rx_errors_total", "Total NIC receive errors.", "counter", lbl, strconv.FormatUint(nic.RxErrorsTotal, 10))
		w.write("sparkve_nic_tx_errors_total", "sparkve_nic_tx_errors_total", "Total NIC transmit errors.", "counter", lbl, strconv.FormatUint(nic.TxErrorsTotal, 10))
	}

	// TCP, conntrack & chrony.
	if len(s.TCPStates) > 0 {
		states := make([]string, 0, len(s.TCPStates))
		for st := range s.TCPStates {
			states = append(states, st)
		}
		sort.Strings(states)
		for _, st := range states {
			w.write("sparkve_tcp_connections_state", "sparkve_tcp_connections_state",
				"TCP socket count grouped by state.", "gauge",
				[]labelPair{{key: "node", val: node}, {key: "state", val: st}},
				strconv.FormatUint(s.TCPStates[st], 10))
		}
	}
	w.writeOptCounterUint("sparkve_tcp_retransmits_total", "Total TCP segments retransmitted.", nodeLbl, s.TCPRetransmitsTotal)
	w.writeOptGaugeUint("sparkve_conntrack_entries", "Active netfilter conntrack table entries.", nodeLbl, s.ConntrackEntries)
	w.writeOptGaugeUint("sparkve_conntrack_max", "Configured maximum netfilter conntrack entries.", nodeLbl, s.ConntrackMax)
	w.writeOptGaugeFloat("sparkve_chrony_offset_ms", "Chrony clock offset relative to reference in milliseconds.", nodeLbl, s.ChronyOffsetMs, "%.4f")
	w.writeOptGaugeFloat("sparkve_chrony_stratum", "Chrony reference stratum level.", nodeLbl, s.ChronyStratum, "%.0f")

	// OpenZFS & Ceph.
	w.writeOptGaugeFloat("sparkve_zfs_arc_hit_ratio", "OpenZFS ARC cache hit ratio (0..1).", nodeLbl, s.ZFSARCHitRatio, "%.6f")
	w.writeOptGaugeUint("sparkve_zfs_arc_size_bytes", "OpenZFS ARC current size in bytes.", nodeLbl, s.ZFSARCSizeBytes)
	for _, zp := range s.ZFSPools {
		lbl := []labelPair{{key: "node", val: node}, {key: "pool", val: zp.Pool}}
		w.writeGaugeFloat("sparkve_zfs_pool_fragmentation_ratio", "OpenZFS pool fragmentation ratio (0..1).", lbl, zp.FragmentationRatio, "%.6f")
		w.writeGaugeFloat("sparkve_zfs_pool_iops", "OpenZFS pool total IOPS.", lbl, zp.IOPS, "%.2f")
		w.writeGaugeFloat("sparkve_zfs_pool_bandwidth_bytes_per_second", "OpenZFS pool total bandwidth in bytes/s.", lbl, zp.BandwidthBytesSec, "%.2f")
		w.writeGaugeFloat("sparkve_zfs_pool_capacity_used_ratio", "OpenZFS pool capacity used ratio (0..1).", lbl, zp.CapacityUsedRatio, "%.6f")
	}
	for _, cp := range s.CephPools {
		lbl := []labelPair{{key: "pool", val: cp.Pool}}
		w.writeGaugeFloat("sparkve_ceph_pool_iops", "Ceph pool total IOPS.", lbl, cp.IOPS, "%.2f")
		w.writeGaugeFloat("sparkve_ceph_pool_bytes_per_second", "Ceph pool total throughput in bytes/s.", lbl, cp.BandwidthBytesSec, "%.2f")
	}
	w.writeOptGaugeInt("sparkve_ceph_osds_total", "Total Ceph OSDs in cluster map.", nil, s.CephOSDsTotal)
	w.writeOptGaugeInt("sparkve_ceph_osds_up", "Number of Ceph OSDs currently up.", nil, s.CephOSDsUp)
	w.writeOptGaugeInt("sparkve_ceph_osds_in", "Number of Ceph OSDs currently in.", nil, s.CephOSDsIn)

	// Corosync knet & etcd Raft.
	for _, kl := range s.KnetLinks {
		lbl := []labelPair{{key: "node", val: node}, {key: "nic", val: kl.NIC}}
		w.writeGaugeFloat("sparkve_knet_rtt_ms", "Corosync knet link round-trip time in milliseconds.", lbl, kl.RTTMs, "%.3f")
		w.writeGaugeFloat("sparkve_knet_packet_loss_ratio", "Corosync knet packet loss ratio (0..1).", lbl, kl.PacketLossRatio, "%.6f")
	}
	w.writeOptGaugeUint("sparkve_etcd_db_size_bytes", "etcd Raft database size in bytes.", nodeLbl, s.EtcdDBSizeBytes)
	w.writeOptGaugeUint("sparkve_etcd_db_quota_bytes", "etcd Raft database quota in bytes.", nodeLbl, s.EtcdDBQuotaBytes)
	w.writeOptGaugeFloat("sparkve_etcd_wal_fsync_p99_seconds", "etcd WAL fsync p99 duration in seconds.", nodeLbl, s.EtcdWALFsyncP99Seconds, "%.6f")
	w.writeOptCounterUint("sparkve_etcd_leader_changes_total", "Total etcd Raft leader election changes.", nodeLbl, s.EtcdLeaderChangesTotal)

	// PostgreSQL internals.
	w.writeOptGaugeInt("sparkve_pg_connections_active", "PostgreSQL active client connections.", nodeLbl, s.PGConnectionsActive)
	w.writeOptGaugeInt("sparkve_pg_connections_idle", "PostgreSQL idle client connections.", nodeLbl, s.PGConnectionsIdle)
	w.writeOptGaugeInt("sparkve_pg_connections_idle_in_tx", "PostgreSQL idle-in-transaction connections.", nodeLbl, s.PGConnectionsIdleInTx)
	w.writeOptGaugeUint("sparkve_pg_replication_lag_bytes", "PostgreSQL streaming replication lag in bytes.", nodeLbl, s.PGReplicationLagBytes)
	w.writeOptGaugeFloat("sparkve_pg_table_bloat_ratio", "Estimated PostgreSQL dead-tuple bloat ratio (0..1).", nodeLbl, s.PGTableBloatRatio, "%.6f")
	w.writeOptGaugeFloat("sparkve_pg_cache_hit_ratio", "PostgreSQL shared buffer cache hit ratio (0..1).", nodeLbl, s.PGCacheHitRatio, "%.6f")
	w.writeOptCounterUint("sparkve_pg_errors_total", "Total PostgreSQL sync queue errors.", nodeLbl, s.PGErrorsTotal)
	w.writeOptCounterUint("sparkve_pg_dropped_writes_total", "Total PostgreSQL dropped async writes.", nodeLbl, s.PGDroppedWritesTotal)

	// HTTP latency histogram buckets & request counters.
	for _, hl := range s.HTTPLatency {
		rt := sanitizeRouteTemplate(hl.RouteTemplate)
		buckets := make([]HistogramBucket, len(hl.Buckets))
		copy(buckets, hl.Buckets)
		sort.Slice(buckets, func(i, j int) bool { return buckets[i].LE < buckets[j].LE })
		var cum uint64
		hasInf := false
		for _, bk := range buckets {
			if bk.Count > cum {
				cum = bk.Count
			}
			leStr := strconv.FormatFloat(bk.LE, 'g', -1, 64)
			if math.IsInf(bk.LE, 1) {
				leStr = "+Inf"
				hasInf = true
				if hl.Count > cum {
					cum = hl.Count
				}
			}
			w.write("sparkve_http_request_duration_seconds", "sparkve_http_request_duration_seconds_bucket",
				"HTTP request latency histogram in seconds.", "histogram",
				[]labelPair{{key: "route_template", val: rt}, {key: "le", val: leStr}},
				strconv.FormatUint(cum, 10))
		}
		if !hasInf {
			infVal := hl.Count
			if cum > infVal {
				infVal = cum
			}
			w.write("sparkve_http_request_duration_seconds", "sparkve_http_request_duration_seconds_bucket",
				"HTTP request latency histogram in seconds.", "histogram",
				[]labelPair{{key: "route_template", val: rt}, {key: "le", val: "+Inf"}},
				strconv.FormatUint(infVal, 10))
		}
		w.write("sparkve_http_request_duration_seconds", "sparkve_http_request_duration_seconds_sum",
			"HTTP request latency histogram in seconds.", "histogram",
			[]labelPair{{key: "route_template", val: rt}},
			fmt.Sprintf("%.6f", sanitizeFloat(hl.SumSeconds)))
		w.write("sparkve_http_request_duration_seconds", "sparkve_http_request_duration_seconds_count",
			"HTTP request latency histogram in seconds.", "histogram",
			[]labelPair{{key: "route_template", val: rt}},
			strconv.FormatUint(hl.Count, 10))
		if hl.Requests2xx > 0 || hl.Requests4xx > 0 || hl.Requests5xx > 0 {
			w.write("sparkve_http_requests_total", "sparkve_http_requests_total",
				"Total HTTP requests by route template and status class.", "counter",
				[]labelPair{{key: "route_template", val: rt}, {key: "status_class", val: "2xx"}},
				strconv.FormatUint(hl.Requests2xx, 10))
			w.write("sparkve_http_requests_total", "sparkve_http_requests_total",
				"Total HTTP requests by route template and status class.", "counter",
				[]labelPair{{key: "route_template", val: rt}, {key: "status_class", val: "4xx"}},
				strconv.FormatUint(hl.Requests4xx, 10))
			w.write("sparkve_http_requests_total", "sparkve_http_requests_total",
				"Total HTTP requests by route template and status class.", "counter",
				[]labelPair{{key: "route_template", val: rt}, {key: "status_class", val: "5xx"}},
				strconv.FormatUint(hl.Requests5xx, 10))
		}
	}

	// Per-VM & per-CT stats.
	for _, vm := range s.VMs {
		lbl := []labelPair{{key: "node", val: node}, {key: "vmid", val: vm.VMID}}
		w.writeGaugeFloat("sparkve_vm_cpu_usage_ratio", "Guest VM CPU usage ratio (0..1).", lbl, vm.CPUUsageRatio, "%.6f")
		w.write("sparkve_vm_memory_used_bytes", "sparkve_vm_memory_used_bytes", "Guest VM RSS/used memory in bytes.", "gauge", lbl, strconv.FormatUint(vm.MemoryUsedBytes, 10))
		w.writeGaugeFloat("sparkve_vm_disk_iops", "Guest VM aggregate disk IOPS.", lbl, vm.DiskIOPS, "%.2f")
		w.writeGaugeFloat("sparkve_vm_net_bytes_per_second", "Guest VM aggregate network throughput in bytes/s.", lbl, vm.NetBytesPerSecond, "%.2f")
	}
	for _, ct := range s.CTs {
		lbl := []labelPair{{key: "node", val: node}, {key: "ctid", val: ct.CTID}}
		w.writeGaugeFloat("sparkve_ct_cpu_usage_ratio", "LXC container CPU usage ratio (0..1).", lbl, ct.CPUUsageRatio, "%.6f")
		w.write("sparkve_ct_memory_used_bytes", "sparkve_ct_memory_used_bytes", "LXC container cgroup v2 memory.current bytes.", "gauge", lbl, strconv.FormatUint(ct.MemoryUsedBytes, 10))
		w.write("sparkve_ct_pids_current", "sparkve_ct_pids_current", "LXC container active PID count.", "gauge", lbl, strconv.FormatUint(ct.PIDsCurrent, 10))
		w.write("sparkve_ct_oom_kills_total", "sparkve_ct_oom_kills_total", "Total LXC container cgroup OOM kills.", "counter", lbl, strconv.FormatUint(ct.OOMKillsTotal, 10))
	}

	// Backup freshness / RPO.
	for _, bp := range s.BackupRPOs {
		lbl := []labelPair{{key: "pool", val: bp.Pool}}
		w.writeGaugeFloat("sparkve_backup_last_success_age_seconds", "Age in seconds since last verified backup.", lbl, bp.LastSuccessAgeSeconds, "%.0f")
		w.writeGaugeFloat("sparkve_backup_rpo_seconds", "Configured backup RPO threshold in seconds.", lbl, bp.RPOSeconds, "%.0f")
	}

	// SMART / NVMe wear.
	for _, sd := range s.SMARTDevices {
		lbl := []labelPair{{key: "node", val: node}, {key: "device", val: sd.Device}}
		w.write("sparkve_smart_healthy", "sparkve_smart_healthy", "SMART overall health assessment (1=PASSED, 0=FAILED).", "gauge", lbl, fmt.Sprintf("%.0f", boolFloat(sd.Healthy)))
		w.writeOptGaugeFloat("sparkve_nvme_temperature_celsius", "NVMe/disk temperature in degrees Celsius.", lbl, sd.TemperatureC, "%.1f")
		w.writeOptGaugeFloat("sparkve_nvme_percentage_used", "NVMe endurance percentage used (0..100+).", lbl, sd.PercentageUsed, "%.1f")
		w.writeOptCounterUint("sparkve_nvme_media_errors_total", "Total NVMe media and data integrity errors.", lbl, sd.MediaErrors)
	}

	// Systemd critical units.
	for _, su := range s.SystemdUnits {
		lbl := []labelPair{{key: "node", val: node}, {key: "unit", val: su.Unit}}
		w.write("sparkve_systemd_unit_failed", "sparkve_systemd_unit_failed", "Whether a core systemd unit is in failed state (1=failed, 0=ok).", "gauge", lbl, fmt.Sprintf("%.0f", boolFloat(su.Failed)))
	}

	// TLS cert & API token expiries.
	for _, ce := range s.TLSCertExpiries {
		lbl := []labelPair{{key: "node", val: node}, {key: "cert", val: ce.Label}}
		w.writeGaugeFloat("sparkve_tls_cert_expiry_seconds", "Seconds remaining until TLS certificate expiry.", lbl, ce.Seconds, "%.0f")
	}
	for _, te := range s.APITokenExpiries {
		lbl := []labelPair{{key: "node", val: node}, {key: "token_class", val: te.Label}}
		w.writeGaugeFloat("sparkve_api_token_expiry_seconds", "Seconds remaining until earliest active API token expiry.", lbl, te.Seconds, "%.0f")
	}

	// SLA error budget & Google SRE multi-window burn rates.
	for _, sla := range s.SLA {
		lbl := []labelPair{{key: "plane", val: sla.Plane}}
		w.writeGaugeFloat("sparkve_sla_error_budget_remaining_ratio", "Remaining 30-day rolling SLA error budget ratio (0..1).", lbl, sla.ErrorBudgetRemainingRatio, "%.6f")
		w.writeOptGaugeFloat("sparkve_sla_burn_rate_5m", "SLA 5-minute rolling error budget burn rate.", lbl, sla.BurnRate5m, "%.3f")
		w.writeOptGaugeFloat("sparkve_sla_burn_rate_30m", "SLA 30-minute rolling error budget burn rate.", lbl, sla.BurnRate30m, "%.3f")
		w.writeOptGaugeFloat("sparkve_sla_burn_rate_1h", "SLA 1-hour rolling error budget burn rate.", lbl, sla.BurnRate1h, "%.3f")
		w.writeOptGaugeFloat("sparkve_sla_burn_rate_6h", "SLA 6-hour rolling error budget burn rate.", lbl, sla.BurnRate6h, "%.3f")
		w.writeOptGaugeFloat("sparkve_sla_burn_rate_3d", "SLA 3-day rolling error budget burn rate.", lbl, sla.BurnRate3d, "%.3f")
	}

	return w.finish()
}
