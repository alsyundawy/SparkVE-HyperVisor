// Package analytics provides capacity forecasting, contention, CRS, rightsizing, root-cause, and showback analysis.
package analytics

import (
	"math"
	"sort"
)

const (
	defaultEvacMaxMemUtilPct = 90.0
	defaultMaxCPUOvercommit  = 4.0
	maxEvacuationScenarios   = 256
)

// HostCapacity captures physical capacity, reserves, thin-pool usage, and CPU pressure signals.
type HostCapacity struct {
	ID                   string  `json:"id"`
	Hostname             string  `json:"hostname"`
	Online               bool    `json:"online"`
	PhysicalCPUs         float64 `json:"physicalCpus"`
	AllocatedVCPUs       float64 `json:"allocatedVcpus"`
	LoadAvg1m            float64 `json:"loadAvg1m"`
	CPUStealPct          float64 `json:"cpuStealPct"`
	IOWaitPct            float64 `json:"ioWaitPct"`
	PSICPUSomePct        float64 `json:"psiCpuSomePct"`
	CPUReadyPct          float64 `json:"cpuReadyPct"`
	PhysicalMemGiB       float64 `json:"physicalMemGib"`
	GuestRSSGiB          float64 `json:"guestRssGib"`
	ZFSARCGiB            float64 `json:"zfsArcGib"`
	HostReserveGiB       float64 `json:"hostReserveGib"`
	AllocatedMemGiB      float64 `json:"allocatedMemGib"`
	DiskTotalGiB         float64 `json:"diskTotalGib"`
	DiskUsedGiB          float64 `json:"diskUsedGib"`
	DiskThinAllocatedGiB float64 `json:"diskThinAllocatedGib"`
	MaxMemUtilPct        float64 `json:"maxMemUtilPct,omitempty"`
	MaxCPUOvercommit     float64 `json:"maxCpuOvercommit,omitempty"`
}

// GuestPlacement represents one VM or container residing on a host for evacuation simulation.
type GuestPlacement struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	NodeID    string  `json:"nodeId"`
	Running   bool    `json:"running"`
	HA        bool    `json:"ha"`
	VCPUs     float64 `json:"vcpus"`
	MemoryGiB float64 `json:"memoryGib"`
	DiskGiB   float64 `json:"diskGib,omitempty"`
}

// ContentionScore quantifies CPU/memory/thin-pool overcommit and effective headroom for one host.
type ContentionScore struct {
	NodeID                  string  `json:"nodeId"`
	Hostname                string  `json:"hostname"`
	VCPUOvercommitRatio     float64 `json:"vcpuOvercommitRatio"`
	EffectiveMemHeadroomGiB float64 `json:"effectiveMemHeadroomGib"`
	MemOvercommitRatio      float64 `json:"memOvercommitRatio"`
	ThinPoolOvercommitRatio float64 `json:"thinPoolOvercommitRatio"`
	CPUContentionScore      float64 `json:"cpuContentionScore"`
	Severity                string  `json:"severity"`
}

// EvacuationNodeDelta captures post-evacuation capacity consumption on one surviving node.
type EvacuationNodeDelta struct {
	NodeID             string  `json:"nodeId"`
	Hostname           string  `json:"hostname"`
	MemUsedBeforeGiB   float64 `json:"memUsedBeforeGib"`
	MemUsedAfterGiB    float64 `json:"memUsedAfterGib"`
	MemAvailableAfter  float64 `json:"memAvailableAfterGib"`
	MemUtilAfterPct    float64 `json:"memUtilAfterPct"`
	VCPUsBefore        float64 `json:"vcpusBefore"`
	VCPUsAfter         float64 `json:"vcpusAfter"`
	CPUOvercommitAfter float64 `json:"cpuOvercommitAfter"`
	DiskFreeAfterGiB   float64 `json:"diskFreeAfterGib"`
	AddedGuests        int     `json:"addedGuests"`
	Bottleneck         string  `json:"bottleneck,omitempty"`
}

// EvacuationScenario reports the outcome of losing a specific subset of online hosts.
type EvacuationScenario struct {
	FailedNodes      []string              `json:"failedNodes"`
	Feasible         bool                  `json:"feasible"`
	PlacedGuests     int                   `json:"placedGuests"`
	UnplacedGuests   []string              `json:"unplacedGuests,omitempty"`
	Bottleneck       string                `json:"bottleneck,omitempty"`
	NodeDeltas       []EvacuationNodeDelta `json:"nodeDeltas"`
	WorstHeadroomGiB float64               `json:"worstHeadroomGib"`
}

// EvacuationResult aggregates N+k evacuation feasibility and per-host contention scores.
type EvacuationResult struct {
	FailureCount       int                  `json:"failureCount"`
	Feasible           bool                 `json:"feasible"`
	ScenariosEvaluated int                  `json:"scenariosEvaluated"`
	Truncated          bool                 `json:"truncated,omitempty"`
	Scenarios          []EvacuationScenario `json:"scenarios"`
	WorstScenario      *EvacuationScenario  `json:"worstScenario,omitempty"`
	Contention         []ContentionScore    `json:"contention"`
	Reason             string               `json:"reason,omitempty"`
}

func finiteNonNeg(v float64) float64 {
	if !isFinite(v) || v < 0 {
		return 0
	}
	return v
}

func safeDiv(num, den float64) float64 {
	if !isFinite(num) || !isFinite(den) || den <= 0 {
		return 0
	}
	v := num / den
	if !isFinite(v) {
		return 0
	}
	return v
}

// ComputeContention calculates effective memory headroom (physical - guest RSS - ZFS ARC - host reserve),
// overcommit ratios, and a 0-100 CPU contention score combining load/pCPU, PSI, iowait, steal, and cpu-ready.
func ComputeContention(node HostCapacity) ContentionScore {
	physCPU := finiteNonNeg(node.PhysicalCPUs)
	allocCPU := finiteNonNeg(node.AllocatedVCPUs)
	physMem := finiteNonNeg(node.PhysicalMemGiB)
	guestRSS := finiteNonNeg(node.GuestRSSGiB)
	zfsARC := finiteNonNeg(node.ZFSARCGiB)
	reserve := finiteNonNeg(node.HostReserveGiB)
	allocMem := finiteNonNeg(node.AllocatedMemGiB)
	diskTotal := finiteNonNeg(node.DiskTotalGiB)
	diskThin := finiteNonNeg(node.DiskThinAllocatedGiB)

	headroom := physMem - guestRSS - zfsARC - reserve
	if !isFinite(headroom) {
		headroom = 0
	}
	usableMem := physMem - reserve
	memOvercommit := safeDiv(allocMem, usableMem)
	vcpuOvercommit := safeDiv(allocCPU, physCPU)
	thinOvercommit := safeDiv(diskThin, diskTotal)

	loadPerCPU := safeDiv(finiteNonNeg(node.LoadAvg1m), physCPU)
	loadComponent := clampFloat(loadPerCPU*25.0, 0, 35)
	psiComponent := clampFloat(finiteNonNeg(node.PSICPUSomePct)*0.8, 0, 30)
	ioWaitComponent := clampFloat(finiteNonNeg(node.IOWaitPct)*0.5, 0, 15)
	stealComponent := clampFloat(finiteNonNeg(node.CPUStealPct)*0.7, 0, 10)
	readyComponent := clampFloat(finiteNonNeg(node.CPUReadyPct)*0.7, 0, 10)
	cpuScore := clampFloat(loadComponent+psiComponent+ioWaitComponent+stealComponent+readyComponent, 0, 100)

	severity := "healthy"
	if cpuScore >= 70 || headroom < 0 || memOvercommit >= 1.5 || thinOvercommit >= 2.0 {
		severity = "critical"
	} else if cpuScore >= 40 || memOvercommit >= 1.1 || thinOvercommit >= 1.3 || vcpuOvercommit >= 4.0 {
		severity = "elevated"
	}

	return ContentionScore{
		NodeID:                  node.ID,
		Hostname:                node.Hostname,
		VCPUOvercommitRatio:     vcpuOvercommit,
		EffectiveMemHeadroomGiB: headroom,
		MemOvercommitRatio:      memOvercommit,
		ThinPoolOvercommitRatio: thinOvercommit,
		CPUContentionScore:      cpuScore,
		Severity:                severity,
	}
}

// SimulateEvacuation evaluates whether surviving online hosts can absorb all running guests
// across N+failureCount host failure combinations (e.g. failureCount=1 for N+1, 2 for N+2).
func SimulateEvacuation(nodes []HostCapacity, guests []GuestPlacement, failureCount int) EvacuationResult {
	return simulateEvacuation(nodes, guests, failureCount, false)
}

// SimulateHAEvacuation behaves like SimulateEvacuation but only evacuates guests marked HA=true.
func SimulateHAEvacuation(nodes []HostCapacity, guests []GuestPlacement, failureCount int) EvacuationResult {
	return simulateEvacuation(nodes, guests, failureCount, true)
}

func simulateEvacuation(nodes []HostCapacity, guests []GuestPlacement, failureCount int, haOnly bool) EvacuationResult {
	sortedNodes := make([]HostCapacity, len(nodes))
	copy(sortedNodes, nodes)
	sort.Slice(sortedNodes, func(i, j int) bool {
		return sortedNodes[i].ID < sortedNodes[j].ID
	})

	contention := make([]ContentionScore, 0, len(sortedNodes))
	online := make([]HostCapacity, 0, len(sortedNodes))
	for _, n := range sortedNodes {
		contention = append(contention, ComputeContention(n))
		if n.Online {
			online = append(online, n)
		}
	}

	res := EvacuationResult{
		FailureCount: failureCount,
		Feasible:     false,
		Scenarios:    make([]EvacuationScenario, 0),
		Contention:   contention,
	}
	if failureCount <= 0 {
		res.Reason = "invalid_failure_count"
		return res
	}
	if len(online) <= failureCount {
		res.Reason = "insufficient_online_nodes"
		return res
	}

	// Enumerate deterministic failure combinations capped at maxEvacuationScenarios.
	combos := make([][]int, 0)
	truncated := false
	var build func(start int, cur []int)
	build = func(start int, cur []int) {
		if truncated {
			return
		}
		if len(cur) == failureCount {
			cp := make([]int, len(cur))
			copy(cp, cur)
			combos = append(combos, cp)
			if len(combos) >= maxEvacuationScenarios {
				truncated = true
			}
			return
		}
		remaining := failureCount - len(cur)
		for i := start; i <= len(online)-remaining; i++ {
			build(i+1, append(cur, i))
			if truncated {
				return
			}
		}
	}
	build(0, nil)
	res.Truncated = truncated

	allFeasible := true
	var worstIdx = -1
	var worstHeadroom = math.Inf(1)

	for _, combo := range combos {
		failedSet := make(map[string]struct{}, len(combo))
		failedIDs := make([]string, 0, len(combo))
		for _, idx := range combo {
			id := online[idx].ID
			failedSet[id] = struct{}{}
			failedIDs = append(failedIDs, id)
		}
		sc := evalEvacuationScenario(online, failedSet, failedIDs, guests, haOnly)
		res.Scenarios = append(res.Scenarios, sc)
		if !sc.Feasible {
			allFeasible = false
		}
		idx := len(res.Scenarios) - 1
		if worstIdx == -1 || (!sc.Feasible && res.Scenarios[worstIdx].Feasible) ||
			(sc.Feasible == res.Scenarios[worstIdx].Feasible && sc.WorstHeadroomGiB < worstHeadroom) {
			worstIdx = idx
			worstHeadroom = sc.WorstHeadroomGiB
		}
	}

	res.ScenariosEvaluated = len(res.Scenarios)
	res.Feasible = allFeasible && len(res.Scenarios) > 0
	if worstIdx >= 0 {
		w := res.Scenarios[worstIdx]
		res.WorstScenario = &w
	}
	return res
}

func evalEvacuationScenario(online []HostCapacity, failedSet map[string]struct{}, failedIDs []string, guests []GuestPlacement, haOnly bool) EvacuationScenario {
	type simHost struct {
		base       HostCapacity
		memCapGiB  float64
		memUsedGiB float64
		vcpusUsed  float64
		diskUsed   float64
		maxMemPct  float64
		maxCPUOver float64
		added      int
	}

	survivors := make([]*simHost, 0, len(online)-len(failedSet))
	for _, n := range online {
		if _, failed := failedSet[n.ID]; failed {
			continue
		}
		physMem := finiteNonNeg(n.PhysicalMemGiB)
		reserve := finiteNonNeg(n.HostReserveGiB)
		zfsARC := finiteNonNeg(n.ZFSARCGiB)
		memCap := physMem - reserve - zfsARC
		if memCap < 0 {
			memCap = 0
		}
		usedMem := finiteNonNeg(n.GuestRSSGiB)
		if usedMem == 0 && n.AllocatedMemGiB > 0 {
			usedMem = finiteNonNeg(n.AllocatedMemGiB)
		}
		maxMem := n.MaxMemUtilPct
		if !isFinite(maxMem) || maxMem <= 0 || maxMem > 100 {
			maxMem = defaultEvacMaxMemUtilPct
		}
		maxCPU := n.MaxCPUOvercommit
		if !isFinite(maxCPU) || maxCPU <= 0 {
			maxCPU = defaultMaxCPUOvercommit
		}
		survivors = append(survivors, &simHost{
			base:       n,
			memCapGiB:  memCap,
			memUsedGiB: usedMem,
			vcpusUsed:  finiteNonNeg(n.AllocatedVCPUs),
			diskUsed:   finiteNonNeg(n.DiskUsedGiB),
			maxMemPct:  maxMem,
			maxCPUOver: maxCPU,
		})
	}

	displaced := make([]GuestPlacement, 0)
	for _, g := range guests {
		if !g.Running {
			continue
		}
		if haOnly && !g.HA {
			continue
		}
		if _, failed := failedSet[g.NodeID]; failed {
			displaced = append(displaced, g)
		}
	}
	// First-fit decreasing by RAM, then vCPU, then ID for deterministic packing.
	sort.Slice(displaced, func(i, j int) bool {
		mi, mj := finiteNonNeg(displaced[i].MemoryGiB), finiteNonNeg(displaced[j].MemoryGiB)
		if mi != mj {
			return mi > mj
		}
		ci, cj := finiteNonNeg(displaced[i].VCPUs), finiteNonNeg(displaced[j].VCPUs)
		if ci != cj {
			return ci > cj
		}
		return displaced[i].ID < displaced[j].ID
	})

	unplaced := make([]string, 0)
	placed := 0
	var primaryBottleneck string

	for _, g := range displaced {
		gMem := finiteNonNeg(g.MemoryGiB)
		gCPU := finiteNonNeg(g.VCPUs)
		gDisk := finiteNonNeg(g.DiskGiB)

		var best *simHost
		var bestUtil = math.Inf(1)
		memBlocked, cpuBlocked, diskBlocked := false, false, false

		for _, s := range survivors {
			if s.memCapGiB <= 0 {
				memBlocked = true
				continue
			}
			projMemUtil := ((s.memUsedGiB + gMem) / s.memCapGiB) * 100.0
			if projMemUtil > s.maxMemPct {
				memBlocked = true
				continue
			}
			if s.base.PhysicalCPUs > 0 {
				projOver := (s.vcpusUsed + gCPU) / s.base.PhysicalCPUs
				if projOver > s.maxCPUOver {
					cpuBlocked = true
					continue
				}
			}
			if s.base.DiskTotalGiB > 0 && gDisk > 0 {
				if (s.diskUsed + gDisk) > s.base.DiskTotalGiB {
					diskBlocked = true
					continue
				}
			}
			if projMemUtil < bestUtil || (projMemUtil == bestUtil && best != nil && s.base.ID < best.base.ID) {
				best = s
				bestUtil = projMemUtil
			}
		}

		if best == nil {
			unplaced = append(unplaced, g.ID)
			switch {
			case memBlocked && primaryBottleneck == "":
				primaryBottleneck = "memory"
			case cpuBlocked && primaryBottleneck == "":
				primaryBottleneck = "cpu_overcommit"
			case diskBlocked && primaryBottleneck == "":
				primaryBottleneck = "disk"
			}
			continue
		}
		best.memUsedGiB += gMem
		best.vcpusUsed += gCPU
		best.diskUsed += gDisk
		best.added++
		placed++
	}

	deltas := make([]EvacuationNodeDelta, 0, len(survivors))
	worstHeadroom := math.Inf(1)
	for _, s := range survivors {
		beforeMem := finiteNonNeg(s.base.GuestRSSGiB)
		if beforeMem == 0 && s.base.AllocatedMemGiB > 0 {
			beforeMem = finiteNonNeg(s.base.AllocatedMemGiB)
		}
		availAfter := s.memCapGiB - s.memUsedGiB
		memUtilAfter := safeDiv(s.memUsedGiB, s.memCapGiB) * 100.0
		cpuOverAfter := safeDiv(s.vcpusUsed, s.base.PhysicalCPUs)
		diskFreeAfter := 0.0
		if s.base.DiskTotalGiB > 0 {
			diskFreeAfter = s.base.DiskTotalGiB - s.diskUsed
		}
		var bn string
		switch {
		case memUtilAfter >= s.maxMemPct:
			bn = "memory"
		case s.base.PhysicalCPUs > 0 && cpuOverAfter >= s.maxCPUOver:
			bn = "cpu_overcommit"
		case s.base.DiskTotalGiB > 0 && diskFreeAfter <= 0:
			bn = "disk"
		}
		if availAfter < worstHeadroom {
			worstHeadroom = availAfter
		}
		deltas = append(deltas, EvacuationNodeDelta{
			NodeID:             s.base.ID,
			Hostname:           s.base.Hostname,
			MemUsedBeforeGiB:   beforeMem,
			MemUsedAfterGiB:    s.memUsedGiB,
			MemAvailableAfter:  availAfter,
			MemUtilAfterPct:    memUtilAfter,
			VCPUsBefore:        finiteNonNeg(s.base.AllocatedVCPUs),
			VCPUsAfter:         s.vcpusUsed,
			CPUOvercommitAfter: cpuOverAfter,
			DiskFreeAfterGiB:   diskFreeAfter,
			AddedGuests:        s.added,
			Bottleneck:         bn,
		})
	}
	if !isFinite(worstHeadroom) {
		worstHeadroom = 0
	}

	return EvacuationScenario{
		FailedNodes:      failedIDs,
		Feasible:         len(unplaced) == 0,
		PlacedGuests:     placed,
		UnplacedGuests:   unplaced,
		Bottleneck:       primaryBottleneck,
		NodeDeltas:       deltas,
		WorstHeadroomGiB: worstHeadroom,
	}
}
