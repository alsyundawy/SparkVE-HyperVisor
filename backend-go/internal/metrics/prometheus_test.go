package metrics

import (
	"fmt"
	"math"
	"strings"
	"testing"
)

func f64p(v float64) *float64 { return &v }
func u64p(v uint64) *uint64   { return &v }
func intp(v int) *int         { return &v }

func TestRenderPrometheusEscapesAndSanitizes(t *testing.T) {
	out := RenderPrometheus(Snapshot{
		Version:            "0.2.0",
		Hostname:           "sve-node-\"01\"\n",
		CPUCores:           16,
		CPUUsagePercent:    math.NaN(),
		MemoryTotalBytes:   32000,
		MemoryUsedBytes:    12000,
		VMsTotal:           3,
		VMsRunning:         2,
		CorosyncAvailable:  true,
		CorosyncQuorate:    true,
		CorosyncNodes:      3,
		EventsPublished:    10,
		EventsDropped:      1,
		SubsystemAvailable: map[string]bool{"kvm": true, "ceph": false},
	})
	for _, want := range []string{
		`sparkve_build_info{version="0.2.0",hostname="sve-node-\"01\"\n"} 1`,
		`sparkve_host_cpu_usage_ratio{hostname="sve-node-\"01\"\n"} 0.000000`,
		`sparkve_vms_running{hostname="sve-node-\"01\"\n"} 2`,
		`sparkve_subsystem_available{hostname="sve-node-\"01\"\n",subsystem="ceph"} 0`,
		`sparkve_subsystem_available{hostname="sve-node-\"01\"\n",subsystem="kvm"} 1`,
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing metric line %q in:\n%s", want, out)
		}
	}
}

func TestRenderPrometheusFullExposition70PlusFamilies(t *testing.T) {
	out := RenderPrometheus(Snapshot{
		Version:               "0.15.1",
		Hostname:              "node1",
		Node:                  "node1",
		CPUCores:              16,
		CPUUsagePercent:       42.5,
		MemoryTotalBytes:      64 << 30,
		MemoryUsedBytes:       32 << 30,
		DiskTotalBytes:        500 << 30,
		DiskUsedBytes:         120 << 30,
		LoadAvg1:              1.25,
		UptimeSeconds:         86400,
		VMsTotal:              5,
		VMsRunning:            4,
		CorosyncAvailable:     true,
		CorosyncQuorate:       true,
		CorosyncNodes:         3,
		EtcdConfigured:        true,
		EtcdHealthy:           3,
		EtcdTotal:             3,
		CephAvailable:         true,
		CephHealthy:           true,
		EventsPublished:       100,
		EventsDropped:         0,
		SubsystemAvailable:    map[string]bool{"kvm": true},
		CPUUserRatio:          f64p(0.25),
		CPUSystemRatio:        f64p(0.10),
		CPUIOWaitRatio:        f64p(0.05),
		CPUStealRatio:         f64p(0.01),
		CPUIRQRatio:           f64p(0.015),
		MemoryAvailableBytes:  u64p(32 << 30),
		MemoryCachedBytes:     u64p(12 << 30),
		MemoryBuffersBytes:    u64p(2 << 30),
		MemorySlabBytes:       u64p(3 << 30),
		MemoryDirtyBytes:      u64p(64 << 20),
		VMStatOOMKillTotal:    u64p(0),
		VMStatPGMajFaultTotal: u64p(15),
		KSMPagesShared:        u64p(1200),
		KSMPagesSharing:       u64p(4800),
		KSMSavedBytes:         u64p(19 << 20),
		PSI: []PSIMetrics{
			{Resource: "cpu", Mode: "some", Avg10: 0.02, Avg60: 0.01},
			{Resource: "memory", Mode: "full", Avg10: 0.001, Avg60: 0.002},
			{Resource: "io", Mode: "full", Avg10: 0.03, Avg60: 0.025},
		},
		BlockDevices: []BlockDeviceMetrics{
			{Device: "nvme0n1", ReadIOPS: 1200, WriteIOPS: 800, ReadBytesPerSecond: 1e8, WriteBytesPerSecond: 5e7, AwaitMs: 1.4, AvgQueueSize: 2.1, UtilRatio: 0.35},
		},
		NICs: []NICMetrics{
			{NIC: "ens192", RxBytesPerSecond: 1e7, TxBytesPerSecond: 8e6, RxPacketsPerSec: 12000, TxPacketsPerSec: 9000, RxDropsTotal: 1, TxDropsTotal: 0, RxErrorsTotal: 0, TxErrorsTotal: 0},
		},
		TCPStates:              map[string]uint64{"established": 120, "time_wait": 14},
		TCPRetransmitsTotal:    u64p(4),
		ConntrackEntries:       u64p(500),
		ConntrackMax:           u64p(65536),
		ChronyOffsetMs:         f64p(0.42),
		ChronyStratum:          f64p(2),
		ZFSARCHitRatio:         f64p(0.94),
		ZFSARCSizeBytes:        u64p(8 << 30),
		ZFSPools:               []ZFSPoolMetrics{{Pool: "sparkve-zfs", FragmentationRatio: 0.12, IOPS: 950, BandwidthBytesSec: 1.2e8, CapacityUsedRatio: 0.48}},
		CephPools:              []CephPoolMetrics{{Pool: "sparkve-rbd", IOPS: 2100, BandwidthBytesSec: 2.5e8}},
		CephOSDsTotal:          intp(3),
		CephOSDsUp:             intp(3),
		CephOSDsIn:             intp(3),
		KnetLinks:              []KnetLinkMetrics{{NIC: "ens224", RTTMs: 0.31, PacketLossRatio: 0.0}},
		EtcdDBSizeBytes:        u64p(64 << 20),
		EtcdDBQuotaBytes:       u64p(2 << 30),
		EtcdWALFsyncP99Seconds: f64p(0.004),
		EtcdLeaderChangesTotal: u64p(1),
		PGConnectionsActive:    intp(8),
		PGConnectionsIdle:      intp(12),
		PGConnectionsIdleInTx:  intp(0),
		PGReplicationLagBytes:  u64p(4096),
		PGTableBloatRatio:      f64p(0.05),
		PGCacheHitRatio:        f64p(0.992),
		PGErrorsTotal:          u64p(0),
		PGDroppedWritesTotal:   u64p(0),
		HTTPLatency: []HTTPLatencyMetrics{
			{
				RouteTemplate: "/api/vms/12345?secret=foo",
				Buckets:       []HistogramBucket{{LE: 0.05, Count: 80}, {LE: 0.25, Count: 98}, {LE: 1.0, Count: 100}},
				SumSeconds:    3.42,
				Count:         100,
				Requests2xx:   96,
				Requests4xx:   3,
				Requests5xx:   1,
			},
		},
		VMs:              []VMMetrics{{VMID: "101", CPUUsageRatio: 0.35, MemoryUsedBytes: 4 << 30, DiskIOPS: 180, NetBytesPerSecond: 1.2e6}},
		CTs:              []CTMetrics{{CTID: "201", CPUUsageRatio: 0.12, MemoryUsedBytes: 512 << 20, PIDsCurrent: 48, OOMKillsTotal: 0}},
		BackupRPOs:       []BackupRPOMetrics{{Pool: "sparkve-zfs", LastSuccessAgeSeconds: 3600, RPOSeconds: 86400}},
		SMARTDevices:     []SMARTDeviceMetrics{{Device: "/dev/nvme0n1", Healthy: true, TemperatureC: f64p(38), PercentageUsed: f64p(4), MediaErrors: u64p(0)}},
		SystemdUnits:     []SystemdUnitMetrics{{Unit: "sparkved.service", Failed: false}},
		TLSCertExpiries:  []ExpiryMetric{{Label: "tls", Seconds: 30 * 86400}},
		APITokenExpiries: []ExpiryMetric{{Label: "scrape", Seconds: 90 * 86400}},
		SLA:              []SLAMetrics{{Plane: "control", ErrorBudgetRemainingRatio: 0.92, BurnRate5m: f64p(0.2), BurnRate30m: f64p(0.3), BurnRate1h: f64p(0.4), BurnRate6h: f64p(0.5), BurnRate3d: f64p(0.6)}},
		ExtraLabels:      map[string]string{"client_ip": "10.0.0.99", "email": "admin@example.com", "node": "node1"},
	})

	typeCount := 0
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "# TYPE ") {
			typeCount++
		}
	}
	if typeCount < 70 {
		t.Fatalf("expected >= 70 metric families, got %d", typeCount)
	}
	if strings.Contains(out, "client_ip") || strings.Contains(out, "email=") || strings.Contains(out, "secret=foo") {
		t.Fatalf("high-cardinality or query-string label leaked into exposition")
	}
	if !strings.Contains(out, `route_template="/api/vms/:id"`) {
		t.Fatalf("expected route_template normalization to /api/vms/:id")
	}
	if !strings.Contains(out, `le="+Inf"`) {
		t.Fatalf("expected mandatory +Inf histogram bucket")
	}
	if !strings.Contains(out, `sparkve_sla_burn_rate_3d{plane="control"} 0.600`) {
		t.Fatalf("expected sparkve_sla_burn_rate_3d metric in exposition")
	}
}

func TestRenderPrometheusEnforces5000SeriesCap(t *testing.T) {
	vms := make([]VMMetrics, 0, 1500) // 1500 * 4 = 6000 series > 5000 cap
	for i := 0; i < 1500; i++ {
		vms = append(vms, VMMetrics{
			VMID:              fmt.Sprintf("%d", i),
			CPUUsageRatio:     0.2,
			MemoryUsedBytes:   1024,
			DiskIOPS:          10,
			NetBytesPerSecond: 100,
		})
	}
	out := RenderPrometheus(Snapshot{
		Version:  "0.15.1",
		Hostname: "node1",
		VMs:      vms,
	})

	sampleLines := 0
	for _, line := range strings.Split(out, "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		sampleLines++
	}
	if sampleLines > MaxSeriesPerNode {
		t.Fatalf("sample line count %d exceeded hard cap %d", sampleLines, MaxSeriesPerNode)
	}
	if strings.Contains(out, "sparkve_metrics_series_dropped_total 0\n") {
		t.Fatalf("expected sparkve_metrics_series_dropped_total > 0 when cap exceeded")
	}
}
