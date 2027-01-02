// Package analytics provides capacity forecasting, contention, CRS, rightsizing, root-cause, and showback analysis.
package analytics

import (
	"fmt"
	"math"
	"sort"
)

// TelemetrySignals holds measured cross-layer metrics for deterministic root-cause correlation.
// Pointer fields distinguish an unmeasured metric (nil) from a genuine zero measurement.
type TelemetrySignals struct {
	// Compute / guest pressure.
	VMCPUPct      float64 `json:"vmCpuPct"`
	LoadPerCore   float64 `json:"loadPerCore"`
	CPUStealPct   float64 `json:"cpuStealPct"`
	PSICPUFullPct float64 `json:"psiCpuFullPct"`

	// Storage I/O.
	PSIIOFullPct   float64 `json:"psiIoFullPct"`
	DiskAwaitMs    float64 `json:"diskAwaitMs"`
	DiskQueueDepth float64 `json:"diskQueueDepth"`
	DiskUtilPct    float64 `json:"diskUtilPct"`
	ZFSFragPct     float64 `json:"zfsFragPct"`
	CephNearfull   bool    `json:"cephNearfull"`

	// Memory.
	PSIMemFullPct        float64  `json:"psiMemFullPct"`
	OOMKills             int64    `json:"oomKills"`
	EffectiveHeadroomGiB *float64 `json:"effectiveHeadroomGib,omitempty"`

	// API / PostgreSQL internals.
	HTTPP99Ms            float64  `json:"httpP99Ms"`
	HTTP5xxRatePct       float64  `json:"http5xxRatePct"`
	PGIdleInTx           int64    `json:"pgIdleInTx"`
	PGWaitingLocks       int64    `json:"pgWaitingLocks"`
	PGCacheHitRatioPct   *float64 `json:"pgCacheHitRatioPct,omitempty"`
	PGReplLagBytes       int64    `json:"pgReplLagBytes"`
	PGMaxDeadTuplePct    float64  `json:"pgMaxDeadTuplePct"`
	PGCheckpointReqRatio float64  `json:"pgCheckpointReqRatio"`

	// Cluster / network / time.
	CorosyncRTTMs    float64 `json:"corosyncRttMs"`
	CorosyncLossPct  float64 `json:"corosyncLossPct"`
	CorosyncJitterMs float64 `json:"corosyncJitterMs"`
	NICName          string  `json:"nicName,omitempty"`
	NICTxDrops       int64   `json:"nicTxDrops"`
	NICRxDrops       int64   `json:"nicRxDrops"`
	ConntrackUtilPct float64 `json:"conntrackUtilPct"`
	EtcdDBQuotaPct   float64 `json:"etcdDbQuotaPct"`
	ChronyOffsetMs   float64 `json:"chronyOffsetMs"`
}

// RootCauseHint describes a deterministic, evidence-backed correlation rule match.
type RootCauseHint struct {
	ID         string   `json:"id"`
	RuleCode   string   `json:"ruleCode"`
	Severity   string   `json:"severity"`
	Layer      string   `json:"layer"`
	Title      string   `json:"title"`
	Summary    string   `json:"summary"`
	Evidence   []string `json:"evidence"`
	DrillDown  string   `json:"drillDown"`
	Confidence string   `json:"confidence"`
}

func severityRank(sev string) int {
	switch sev {
	case "critical":
		return 0
	case "warning":
		return 1
	default:
		return 2
	}
}

func cleanSignal(v float64) float64 {
	if !isFinite(v) {
		return 0
	}
	return v
}

// EvaluateRootCauseHints applies deterministic cross-layer rules across compute, storage I/O,
// memory, PostgreSQL internals, API latency, Corosync knet, and NIC counters.
// It emits zero hints when no measured rule thresholds are crossed.
func EvaluateRootCauseHints(sig TelemetrySignals) []RootCauseHint {
	hints := make([]RootCauseHint, 0)
	add := func(h RootCauseHint) {
		hints = append(hints, h)
	}

	vmCPU := cleanSignal(sig.VMCPUPct)
	loadPerCore := cleanSignal(sig.LoadPerCore)
	cpuSteal := cleanSignal(sig.CPUStealPct)
	psiIO := cleanSignal(sig.PSIIOFullPct)
	diskAwait := cleanSignal(sig.DiskAwaitMs)
	diskQ := cleanSignal(sig.DiskQueueDepth)
	zfsFrag := cleanSignal(sig.ZFSFragPct)
	psiMem := cleanSignal(sig.PSIMemFullPct)
	httpP99 := cleanSignal(sig.HTTPP99Ms)
	http5xx := cleanSignal(sig.HTTP5xxRatePct)
	deadPct := cleanSignal(sig.PGMaxDeadTuplePct)
	ckptReq := cleanSignal(sig.PGCheckpointReqRatio)
	knetRTT := cleanSignal(sig.CorosyncRTTMs)
	knetLoss := cleanSignal(sig.CorosyncLossPct)
	knetJitter := cleanSignal(sig.CorosyncJitterMs)
	conntrack := cleanSignal(sig.ConntrackUtilPct)
	etcdQuota := cleanSignal(sig.EtcdDBQuotaPct)
	chronyAbs := math.Abs(cleanSignal(sig.ChronyOffsetMs))

	// Storage I/O vs CPU contention correlation.
	ioSatFired := false
	if (vmCPU >= 70 || loadPerCore >= 1.5) && psiIO > 10 && diskAwait > 50 {
		ioSatFired = true
		ev := []string{
			fmt.Sprintf("vm_cpu=%.1f%%", vmCPU),
			fmt.Sprintf("load_per_core=%.2f", loadPerCore),
			fmt.Sprintf("psi_io_full=%.1f%%", psiIO),
			fmt.Sprintf("disk_await=%.1fms", diskAwait),
		}
		if diskQ > 0 {
			ev = append(ev, fmt.Sprintf("disk_queue_depth=%.1f", diskQ))
		}
		add(RootCauseHint{
			ID:         "rc-storage-io-vs-cpu",
			RuleCode:   "STORAGE_IO_SATURATION_NOT_CPU",
			Severity:   "critical",
			Layer:      "storage",
			Title:      "Storage I/O bottleneck masquerading as high CPU",
			Summary:    "Elevated CPU/load coincides with severe PSI I/O stalls and disk await latency; optimize storage throughput rather than adding vCPUs.",
			Evidence:   ev,
			DrillDown:  "/datacenter/monitoring?panel=storage",
			Confidence: "high",
		})
	} else if psiIO > 10 || diskAwait > 50 {
		ev := make([]string, 0, 2)
		if psiIO > 10 {
			ev = append(ev, fmt.Sprintf("psi_io_full=%.1f%%", psiIO))
		}
		if diskAwait > 50 {
			ev = append(ev, fmt.Sprintf("disk_await=%.1fms", diskAwait))
		}
		add(RootCauseHint{
			ID:         "rc-storage-latency",
			RuleCode:   "STORAGE_IO_LATENCY_HIGH",
			Severity:   "warning",
			Layer:      "storage",
			Title:      "Elevated storage I/O latency",
			Summary:    "Disk latency or PSI I/O stall exceeds healthy thresholds; inspect NVMe/SSD health, Ceph OSD skew, or ZFS pool queuing.",
			Evidence:   ev,
			DrillDown:  "/datacenter/monitoring?panel=storage",
			Confidence: "medium",
		})
	}

	if sig.CephNearfull || zfsFrag >= 50 {
		ev := make([]string, 0, 2)
		if sig.CephNearfull {
			ev = append(ev, "ceph_nearfull=true")
		}
		if zfsFrag >= 50 {
			ev = append(ev, fmt.Sprintf("zfs_frag=%.1f%%", zfsFrag))
		}
		add(RootCauseHint{
			ID:         "rc-storage-capacity-pressure",
			RuleCode:   "STORAGE_POOL_PRESSURE",
			Severity:   "warning",
			Layer:      "storage",
			Title:      "Storage pool fill or fragmentation pressure",
			Summary:    "Storage pools report nearfull or high fragmentation, degrading write latency and rebuild safety.",
			Evidence:   ev,
			DrillDown:  "/storage/metrics",
			Confidence: "high",
		})
	}

	// PostgreSQL idle_in_transaction and API latency correlation.
	if (httpP99 >= 500 || http5xx >= 1 || sig.PGWaitingLocks > 0) && sig.PGIdleInTx > 5 {
		ev := []string{
			fmt.Sprintf("pg_idle_in_transaction=%d", sig.PGIdleInTx),
			fmt.Sprintf("http_p99=%.0fms", httpP99),
		}
		if http5xx >= 1 {
			ev = append(ev, fmt.Sprintf("http_5xx_rate=%.2f%%", http5xx))
		}
		if sig.PGWaitingLocks > 0 {
			ev = append(ev, fmt.Sprintf("pg_waiting_locks=%d", sig.PGWaitingLocks))
		}
		add(RootCauseHint{
			ID:         "rc-pg-idle-in-tx-api",
			RuleCode:   "PG_IDLE_IN_TRANSACTION_STALL",
			Severity:   "critical",
			Layer:      "database",
			Title:      "PostgreSQL idle-in-transaction stall degrading API latency",
			Summary:    "Open idle transactions coincide with elevated API latency, errors, or lock waits; terminate stuck sessions and audit transaction scopes.",
			Evidence:   ev,
			DrillDown:  "/datacenter/monitoring?panel=postgres",
			Confidence: "high",
		})
	} else if sig.PGIdleInTx > 5 {
		add(RootCauseHint{
			ID:         "rc-pg-idle-in-tx",
			RuleCode:   "PG_IDLE_IN_TRANSACTION_ELEVATED",
			Severity:   "warning",
			Layer:      "database",
			Title:      "Elevated PostgreSQL idle_in_transaction sessions",
			Summary:    "Multiple sessions remain idle inside open transactions, increasing lock contention and autovacuum bloat risk.",
			Evidence:   []string{fmt.Sprintf("pg_idle_in_transaction=%d", sig.PGIdleInTx)},
			DrillDown:  "/datacenter/monitoring?panel=postgres",
			Confidence: "medium",
		})
	}

	if sig.PGWaitingLocks >= 3 {
		add(RootCauseHint{
			ID:         "rc-pg-locks",
			RuleCode:   "PG_LOCK_CONTENTION",
			Severity:   "warning",
			Layer:      "database",
			Title:      "PostgreSQL lock wait queue detected",
			Summary:    "Concurrent sessions are blocked waiting on database locks.",
			Evidence:   []string{fmt.Sprintf("pg_waiting_locks=%d", sig.PGWaitingLocks)},
			DrillDown:  "/datacenter/monitoring?panel=postgres",
			Confidence: "high",
		})
	}

	if sig.PGCacheHitRatioPct != nil && isFinite(*sig.PGCacheHitRatioPct) && *sig.PGCacheHitRatioPct < 95.0 {
		add(RootCauseHint{
			ID:         "rc-pg-cache-hit",
			RuleCode:   "PG_LOW_CACHE_HIT_RATIO",
			Severity:   "warning",
			Layer:      "database",
			Title:      "PostgreSQL buffer cache hit ratio below 95%",
			Summary:    "Working set reads are spilling to disk; inspect sequential scans and shared_buffers sizing.",
			Evidence:   []string{fmt.Sprintf("pg_cache_hit_ratio=%.2f%%", *sig.PGCacheHitRatioPct)},
			DrillDown:  "/datacenter/monitoring?panel=postgres",
			Confidence: "medium",
		})
	}

	if deadPct >= 20 {
		add(RootCauseHint{
			ID:         "rc-pg-bloat",
			RuleCode:   "PG_TABLE_BLOAT_HIGH",
			Severity:   "warning",
			Layer:      "database",
			Title:      "PostgreSQL dead-tuple bloat elevated",
			Summary:    "User tables exceed 20% dead tuples; check autovacuum workers and long-running transactions.",
			Evidence:   []string{fmt.Sprintf("pg_max_dead_tuple_pct=%.1f%%", deadPct)},
			DrillDown:  "/datacenter/monitoring?panel=postgres",
			Confidence: "high",
		})
	}

	if ckptReq >= 0.5 {
		add(RootCauseHint{
			ID:         "rc-pg-checkpoint",
			RuleCode:   "PG_CHECKPOINT_THRASHING",
			Severity:   "warning",
			Layer:      "database",
			Title:      "Frequent requested PostgreSQL checkpoints",
			Summary:    "Half or more checkpoints are forced rather than timed; review max_wal_size and write bursts.",
			Evidence:   []string{fmt.Sprintf("pg_checkpoint_requested_ratio=%.2f", ckptReq)},
			DrillDown:  "/datacenter/monitoring?panel=postgres",
			Confidence: "medium",
		})
	}

	const (
		warnReplLagBytes = 64 * 1024 * 1024
		critReplLagBytes = 512 * 1024 * 1024
	)
	if sig.PGReplLagBytes >= warnReplLagBytes {
		sev := "warning"
		if sig.PGReplLagBytes >= critReplLagBytes {
			sev = "critical"
		}
		add(RootCauseHint{
			ID:         "rc-pg-repl-lag",
			RuleCode:   "PG_REPLICATION_LAG_HIGH",
			Severity:   sev,
			Layer:      "database",
			Title:      "PostgreSQL replication lag elevated",
			Summary:    "Replica WAL lag risks elevated RPO during failover.",
			Evidence:   []string{fmt.Sprintf("pg_replication_lag_bytes=%d", sig.PGReplLagBytes)},
			DrillDown:  "/datacenter/monitoring?panel=postgres",
			Confidence: "high",
		})
	}

	// Corosync knet congestion correlated with NIC drops.
	knetDegraded := knetRTT >= 20 || knetLoss >= 1 || knetJitter >= 10
	nicDrops := sig.NICTxDrops > 0 || sig.NICRxDrops > 0
	if knetDegraded && nicDrops {
		nicLabel := sig.NICName
		if nicLabel == "" {
			nicLabel = "cluster-nic"
		}
		add(RootCauseHint{
			ID:       "rc-knet-nic-congestion",
			RuleCode: "COROSYNC_KNET_NIC_CONGESTION",
			Severity: "critical",
			Layer:    "network",
			Title:    "Private cluster NIC congestion impacting Corosync knet",
			Summary:  "Corosync knet RTT/loss/jitter degradation coincides with interface packet drops; isolate cluster traffic from bulk replication or migration.",
			Evidence: []string{
				fmt.Sprintf("knet_rtt=%.2fms", knetRTT),
				fmt.Sprintf("knet_loss=%.2f%%", knetLoss),
				fmt.Sprintf("knet_jitter=%.2fms", knetJitter),
				fmt.Sprintf("%s_tx_drops=%d", nicLabel, sig.NICTxDrops),
				fmt.Sprintf("%s_rx_drops=%d", nicLabel, sig.NICRxDrops),
			},
			DrillDown:  "/datacenter/cluster",
			Confidence: "high",
		})
	} else if knetDegraded {
		sev := "warning"
		if knetRTT >= 100 || knetLoss >= 5 {
			sev = "critical"
		}
		add(RootCauseHint{
			ID:       "rc-knet-degraded",
			RuleCode: "COROSYNC_KNET_DEGRADED",
			Severity: sev,
			Layer:    "quorum",
			Title:    "Corosync knet transport latency or loss elevated",
			Summary:  "Cluster heartbeat latency, jitter, or packet loss exceeded safe thresholds without local NIC drops; inspect peer hosts and switches.",
			Evidence: []string{
				fmt.Sprintf("knet_rtt=%.2fms", knetRTT),
				fmt.Sprintf("knet_loss=%.2f%%", knetLoss),
				fmt.Sprintf("knet_jitter=%.2fms", knetJitter),
			},
			DrillDown:  "/datacenter/cluster",
			Confidence: "medium",
		})
	}

	// Memory pressure / negative effective headroom.
	negHeadroom := sig.EffectiveHeadroomGiB != nil && isFinite(*sig.EffectiveHeadroomGiB) && *sig.EffectiveHeadroomGiB < 0
	if sig.OOMKills > 0 || psiMem >= 10 || negHeadroom {
		sev := "warning"
		if sig.OOMKills > 0 || psiMem >= 10 {
			sev = "critical"
		}
		ev := make([]string, 0, 3)
		if sig.OOMKills > 0 {
			ev = append(ev, fmt.Sprintf("oom_kills=%d", sig.OOMKills))
		}
		if psiMem >= 10 {
			ev = append(ev, fmt.Sprintf("psi_mem_full=%.1f%%", psiMem))
		}
		if negHeadroom {
			ev = append(ev, fmt.Sprintf("effective_mem_headroom_gib=%.2f", *sig.EffectiveHeadroomGiB))
		}
		add(RootCauseHint{
			ID:         "rc-memory-pressure",
			RuleCode:   "MEMORY_OVERCOMMIT_PRESSURE",
			Severity:   sev,
			Layer:      "memory",
			Title:      "Host memory pressure or exhausted effective headroom",
			Summary:    "OOM kills, memory stalls, or negative effective headroom (after guest RSS, ZFS ARC, and host reserve) detected.",
			Evidence:   ev,
			DrillDown:  "/datacenter/monitoring?panel=memory",
			Confidence: "high",
		})
	}

	// True CPU saturation only when storage I/O stall and steal are not the culprit.
	if !ioSatFired && vmCPU >= 85 && psiIO <= 10 && diskAwait <= 50 && cpuSteal < 10 {
		add(RootCauseHint{
			ID:       "rc-cpu-saturation",
			RuleCode: "COMPUTE_CPU_SATURATION",
			Severity: "warning",
			Layer:    "compute",
			Title:    "Genuine CPU saturation detected",
			Summary:  "High CPU utilization without storage I/O stall or hypervisor steal indicates compute-bound workloads.",
			Evidence: []string{
				fmt.Sprintf("vm_cpu=%.1f%%", vmCPU),
				fmt.Sprintf("psi_io_full=%.1f%%", psiIO),
				fmt.Sprintf("disk_await=%.1fms", diskAwait),
			},
			DrillDown:  "/datacenter/monitoring?panel=compute",
			Confidence: "medium",
		})
	}

	if cpuSteal >= 10 {
		add(RootCauseHint{
			ID:         "rc-cpu-steal",
			RuleCode:   "COMPUTE_CPU_STEAL_HIGH",
			Severity:   "warning",
			Layer:      "compute",
			Title:      "Hypervisor CPU steal elevated",
			Summary:    "Outer hypervisor CPU scheduling contention is throttling guest execution.",
			Evidence:   []string{fmt.Sprintf("cpu_steal=%.1f%%", cpuSteal)},
			DrillDown:  "/datacenter/monitoring?panel=compute",
			Confidence: "high",
		})
	}

	if conntrack >= 85 {
		sev := "warning"
		if conntrack >= 95 {
			sev = "critical"
		}
		add(RootCauseHint{
			ID:         "rc-conntrack-full",
			RuleCode:   "NETWORK_CONNTRACK_NEAR_FULL",
			Severity:   sev,
			Layer:      "network",
			Title:      "Netfilter conntrack table nearing capacity",
			Summary:    "High conntrack saturation risks silent packet drops and broken connections.",
			Evidence:   []string{fmt.Sprintf("conntrack_util=%.1f%%", conntrack)},
			DrillDown:  "/networking/metrics",
			Confidence: "high",
		})
	}

	if etcdQuota >= 80 {
		sev := "warning"
		if etcdQuota >= 95 {
			sev = "critical"
		}
		add(RootCauseHint{
			ID:         "rc-etcd-quota",
			RuleCode:   "ETCD_DB_QUOTA_HIGH",
			Severity:   sev,
			Layer:      "quorum",
			Title:      "etcd database approaching quota alarm",
			Summary:    "High etcd DB usage risks triggering NOSPACE alarms and blocking cluster writes; compact and defragment.",
			Evidence:   []string{fmt.Sprintf("etcd_db_quota=%.1f%%", etcdQuota)},
			DrillDown:  "/datacenter/cluster",
			Confidence: "high",
		})
	}

	if chronyAbs >= 100 {
		sev := "warning"
		if chronyAbs >= 500 {
			sev = "critical"
		}
		add(RootCauseHint{
			ID:         "rc-clock-drift",
			RuleCode:   "TIME_SYNC_DRIFT_HIGH",
			Severity:   sev,
			Layer:      "time",
			Title:      "Host clock offset elevated",
			Summary:    "Chrony offset threatens Raft/TLS/SLA timestamp integrity across cluster nodes.",
			Evidence:   []string{fmt.Sprintf("chrony_offset=%.1fms", cleanSignal(sig.ChronyOffsetMs))},
			DrillDown:  "/datacenter/monitoring?panel=control-plane",
			Confidence: "high",
		})
	}

	sort.Slice(hints, func(i, j int) bool {
		ri, rj := severityRank(hints[i].Severity), severityRank(hints[j].Severity)
		if ri != rj {
			return ri < rj
		}
		return hints[i].RuleCode < hints[j].RuleCode
	})
	return hints
}
