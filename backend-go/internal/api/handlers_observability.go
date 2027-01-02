// Package api — Prometheus metrics, hardware sysfs inventory, advisory DRS, and HA admission routes.
package api

import (
	"context"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/sparkve/sparkved/internal/agent"
	"github.com/sparkve/sparkved/internal/catalog"
	"github.com/sparkve/sparkved/internal/drs"
	"github.com/sparkve/sparkved/internal/ha"
	"github.com/sparkve/sparkved/internal/metrics"
	"github.com/sparkve/sparkved/internal/models"
	"github.com/sparkve/sparkved/internal/rbac"
)

func mergeClusterNodes(localNode agent.ClusterNodeView, peers []agent.ClusterNodeView, maint map[string]bool, quorum agent.CorosyncQuorum) []agent.ClusterNodeView {
	applyState := func(n agent.ClusterNodeView) agent.ClusterNodeView {
		if quorum.Available {
			if quorum.Quorate {
				n.HAState = "quorate"
			} else {
				n.HAState = "degraded"
			}
		}
		if isNodeInMaintenance(maint, n.ID, n.Hostname) {
			n.Status = "maintenance"
			n.HAState = "maintenance"
		}
		return n
	}

	sortedPeers := make([]agent.ClusterNodeView, len(peers))
	copy(sortedPeers, peers)
	sort.Slice(sortedPeers, func(i, j int) bool {
		return strings.ToLower(sortedPeers[i].Hostname) < strings.ToLower(sortedPeers[j].Hostname)
	})

	merged := make([]agent.ClusterNodeView, 0, 1+len(sortedPeers))
	seen := make(map[string]bool, 1+len(sortedPeers))
	seen[strings.ToLower(localNode.Hostname)] = true
	merged = append(merged, applyState(localNode))
	for _, p := range sortedPeers {
		key := strings.ToLower(p.Hostname)
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		merged = append(merged, applyState(p))
	}
	return merged
}

func (store *Store) mergedClusterNodes(maint map[string]bool) []agent.ClusterNodeView {
	disc := agent.DiscoverHost()
	localNode := store.collector.BuildLocalNode(disc)
	peers := agent.ProbePeerNodes()
	quorum := agent.ProbeCorosyncQuorum()
	return mergeClusterNodes(localNode, peers, maint, quorum)
}

func (store *Store) registerObservabilityRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/metrics", store.withScope("metrics:scrape", rbac.ActionReadCluster, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		disc := agent.DiscoverHost()
		hist := store.collector.History()
		cpuPct := 0.0
		if len(hist) > 0 {
			cpuPct = hist[len(hist)-1].CPUPct
		}
		var diskTotal, diskUsed uint64
		if disc.RootDiskTotalBytes != nil {
			diskTotal = *disc.RootDiskTotalBytes
		}
		if disc.RootDiskUsedBytes != nil {
			diskUsed = *disc.RootDiskUsedBytes
		}
		var memUsed uint64
		if disc.MemoryTotalBytes >= disc.MemoryAvailableBytes {
			memUsed = disc.MemoryTotalBytes - disc.MemoryAvailableBytes
		}

		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		vmsTotal, vmsRunning := 0, 0
		if vms, err := store.driver.ListDomains(ctx); err == nil {
			vmsTotal = len(vms)
			for _, vm := range vms {
				if vm.Status == models.VMRunning {
					vmsRunning++
				}
			}
		}

		corosync := agent.ProbeCorosyncQuorum()
		etcd := agent.ProbeEtcdHealth()
		ceph := agent.ProbeCephStatus()
		pubSeq, _, dropped := store.events.Stats()
		subs := make(map[string]bool, len(disc.Subsystems))
		for _, s := range disc.Subsystems {
			subs[s.ID] = s.Available
		}

		var evPub, evDrop uint64
		if pubSeq > 0 {
			evPub = uint64(pubSeq)
		}
		if dropped > 0 {
			evDrop = uint64(dropped)
		}

		var slaSamples []metrics.SLAMetrics
		if tracker := store.HTTPLatencyTracker(); tracker != nil {
			if ctrlSLA := tracker.ControlPlaneSLASnapshot(time.Now().UTC()); ctrlSLA != nil {
				slaSamples = []metrics.SLAMetrics{*ctrlSLA}
			}
		}

		body := metrics.RenderPrometheus(metrics.Snapshot{
			Version:            Version,
			Hostname:           disc.Hostname,
			CPUUsagePercent:    cpuPct,
			CPUCores:           disc.CPUCores,
			MemoryTotalBytes:   disc.MemoryTotalBytes,
			MemoryUsedBytes:    memUsed,
			DiskTotalBytes:     diskTotal,
			DiskUsedBytes:      diskUsed,
			LoadAvg1:           disc.LoadAverage[0],
			UptimeSeconds:      float64(disc.UptimeSeconds),
			VMsTotal:           vmsTotal,
			VMsRunning:         vmsRunning,
			CorosyncAvailable:  corosync.Available,
			CorosyncQuorate:    corosync.Quorate,
			CorosyncNodes:      corosync.Nodes,
			EtcdConfigured:     etcd.Configured,
			EtcdHealthy:        etcd.Healthy,
			EtcdTotal:          etcd.Total,
			CephAvailable:      ceph.Available,
			CephHealthy:        ceph.Health == "HEALTH_OK",
			EventsPublished:    evPub,
			EventsDropped:      evDrop,
			SubsystemAvailable: subs,
			SLA:                slaSamples,
		})
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(body))
	}))

	mux.HandleFunc("GET /api/observability/http-latency", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, _ *http.Request, _ tokenPrincipal) {
		store.mu.RLock()
		tracker := store.httpLatency
		store.mu.RUnlock()
		writeJSON(w, http.StatusOK, map[string]any{
			"routes":    tracker.Snapshot(),
			"checkedAt": time.Now().UTC(),
		})
	}))

	mux.HandleFunc("GET /api/host/hardware", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, _ *http.Request, _ tokenPrincipal) {
		writeJSON(w, http.StatusOK, agent.ProbeHardwareInventory())
	}))

	mux.HandleFunc("GET /api/cluster/drs/recommendations", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		store.mu.RLock()
		maintCopy := make(map[string]bool, len(store.maintenanceNodes))
		for k, v := range store.maintenanceNodes {
			maintCopy[k] = v
		}
		store.mu.RUnlock()

		nodes := store.mergedClusterNodes(maintCopy)
		drsNodes := make([]drs.NodeState, 0, len(nodes))
		for _, n := range nodes {
			drsNodes = append(drsNodes, drs.NodeState{
				ID:            n.ID,
				Hostname:      n.Hostname,
				Status:        n.Status,
				CPUCores:      n.CPUCores,
				CPUPercent:    n.CPUUsagePct,
				MemoryTotalGB: n.MemoryTotalGB,
				MemoryUsedGB:  n.MemoryUsedGB,
			})
		}

		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		drsVMs := make([]drs.VMState, 0)
		if vms, err := store.driver.ListDomains(ctx); err == nil {
			for _, vm := range vms {
				antiAff := ""
				for _, tag := range vm.Tags {
					if len(tag) > 14 && tag[:14] == "anti-affinity:" {
						antiAff = tag[14:]
						break
					}
				}
				drsVMs = append(drsVMs, drs.VMState{
					ID:         vm.ID,
					Name:       vm.Name,
					NodeID:     vm.NodeID,
					Status:     string(vm.Status),
					VCPUs:      vm.VCPUs,
					MemoryGB:   float64(vm.MemoryGB),
					AntiAffTag: antiAff,
				})
			}
		}
		writeJSON(w, http.StatusOK, drs.Recommend(drsNodes, drsVMs))
	}))

	mux.HandleFunc("GET /api/cluster/ha/admission", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, _ *http.Request, _ tokenPrincipal) {
		store.mu.RLock()
		maintCopy := make(map[string]bool, len(store.maintenanceNodes))
		for k, v := range store.maintenanceNodes {
			maintCopy[k] = v
		}
		store.mu.RUnlock()

		nodes := store.mergedClusterNodes(maintCopy)
		caps := make([]ha.NodeCapacity, 0, len(nodes))
		for _, n := range nodes {
			if n.Status == "online" {
				caps = append(caps, ha.NodeCapacity{
					ID:            n.Hostname,
					TotalMemoryGB: n.MemoryTotalGB,
					UsedMemoryGB:  n.MemoryUsedGB,
					TotalVCPUs:    n.CPUCores,
				})
			}
		}
		writeJSON(w, http.StatusOK, ha.CheckNPlusOne(caps))
	}))

	mux.HandleFunc("GET /api/telemetry/history", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, r *http.Request, _ tokenPrincipal) {
		window := r.URL.Query().Get("window")
		if window == "" {
			window = "1h"
		}
		samples, ok := store.tsdb.Query(window)
		if !ok {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid window; expected 1h, 24h, 7d, or 30d"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"window":  window,
			"count":   len(samples),
			"samples": samples,
		})
	}))

	mux.HandleFunc("GET /api/catalog/virtio-win", store.withPerm(rbac.ActionReadCluster, func(w http.ResponseWriter, _ *http.Request, _ tokenPrincipal) {
		writeJSON(w, http.StatusOK, map[string]any{
			"version":  catalog.VirtIOWinVersion,
			"families": catalog.VirtIOWinFamilies(),
		})
	}))
}
