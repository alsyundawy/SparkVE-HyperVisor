// Package analytics provides capacity forecasting, contention, CRS, rightsizing, root-cause, and showback analysis.
package analytics

import (
	"errors"
	"math"
	"sort"
)

// CRSMode controls how cluster nodes are scored during placement ranking.
type CRSMode string

const (
	// CRSModeBasic balances primarily by guest count with resource tie-breaking.
	CRSModeBasic CRSMode = "basic"
	// CRSModeStatic scores based on statically allocated vCPU and memory quotas.
	CRSModeStatic CRSMode = "static"
	// CRSModeDynamic scores based on live observed CPU/memory/disk/network utilization.
	CRSModeDynamic CRSMode = "dynamic"

	// DefaultCRSImbalanceThresholdPct is the default cluster imbalance threshold (0-100%).
	DefaultCRSImbalanceThresholdPct = 30.0
	// DefaultCRSHoldRounds is the default number of consecutive imbalanced rounds before triggering.
	DefaultCRSHoldRounds = 3
	// DefaultCRSMaxMemoryUtilPct prevents placing a workload onto a node exceeding this memory ratio.
	DefaultCRSMaxMemoryUtilPct = 90.0
)

// CRSNode captures observed and allocated node capacity for TOPSIS placement ranking.
type CRSNode struct {
	ID                 string  `json:"id"`
	Hostname           string  `json:"hostname"`
	Online             bool    `json:"online"`
	Maintenance        bool    `json:"maintenance"`
	GuestCount         int     `json:"guestCount"`
	CPUCores           float64 `json:"cpuCores"`
	CPUAllocated       float64 `json:"cpuAllocated"`
	CPULoadPct         float64 `json:"cpuLoadPct"`
	MemoryTotalGiB     float64 `json:"memoryTotalGib"`
	MemoryAllocatedGiB float64 `json:"memoryAllocatedGib"`
	MemoryUsedGiB      float64 `json:"memoryUsedGib"`
	DiskFreeRatio      float64 `json:"diskFreeRatio"`
	NetworkLoadPct     float64 `json:"networkLoadPct"`
}

// CRSWorkload describes the guest resource demand to be placed.
type CRSWorkload struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	VCPUs          float64  `json:"vcpus"`
	MemoryGiB      float64  `json:"memoryGib"`
	ExcludeNodeIDs []string `json:"excludeNodeIds,omitempty"`
}

// CRSWeights specifies relative criterion importance; values are normalized to sum to 1.
type CRSWeights struct {
	CPU     float64 `json:"cpu"`
	Memory  float64 `json:"memory"`
	Disk    float64 `json:"disk"`
	Network float64 `json:"network"`
}

// CRSConfig configures TOPSIS placement ranking and imbalance thresholds.
type CRSConfig struct {
	Mode                  CRSMode    `json:"mode"`
	Weights               CRSWeights `json:"weights"`
	ImbalanceThresholdPct float64    `json:"imbalanceThresholdPct,omitempty"`
	MaxMemoryUtilPct      float64    `json:"maxMemoryUtilPct,omitempty"`
	HoldRounds            int        `json:"holdRounds,omitempty"`
}

// CRSCandidate describes one node's TOPSIS score, distances, and eligibility.
type CRSCandidate struct {
	NodeID          string  `json:"nodeId"`
	Hostname        string  `json:"hostname"`
	Score           float64 `json:"score"`
	DistanceBest    float64 `json:"distanceBest"`
	DistanceWorst   float64 `json:"distanceWorst"`
	ProjectedCPUPct float64 `json:"projectedCpuPct"`
	ProjectedMemPct float64 `json:"projectedMemPct"`
	Rank            int     `json:"rank"`
	Eligible        bool    `json:"eligible"`
	Reason          string  `json:"reason,omitempty"`
}

// CRSResult holds ranked candidates and current cluster imbalance status.
type CRSResult struct {
	Mode                CRSMode        `json:"mode"`
	Candidates          []CRSCandidate `json:"candidates"`
	RecommendedNodeID   string         `json:"recommendedNodeId,omitempty"`
	ClusterImbalancePct float64        `json:"clusterImbalancePct"`
	ThresholdPct        float64        `json:"thresholdPct"`
	Imbalanced          bool           `json:"imbalanced"`
}

// ImbalanceTracker implements consecutive-round anti-flap hold logic for rebalancing alerts.
type ImbalanceTracker struct {
	ThresholdPct     float64 `json:"thresholdPct"`
	HoldRounds       int     `json:"holdRounds"`
	ConsecutiveAbove int     `json:"consecutiveAbove"`
}

// NewImbalanceTracker builds a tracker using default threshold (30%) and hold rounds (3)
// when inputs are zero or unset.
func NewImbalanceTracker(thresholdPct float64, holdRounds int) *ImbalanceTracker {
	if !isFinite(thresholdPct) || thresholdPct <= 0 || thresholdPct > 100 {
		thresholdPct = DefaultCRSImbalanceThresholdPct
	}
	if holdRounds <= 0 {
		holdRounds = DefaultCRSHoldRounds
	}
	return &ImbalanceTracker{
		ThresholdPct: thresholdPct,
		HoldRounds:   holdRounds,
	}
}

// Step advances the anti-flap state by one evaluation round. Non-finite inputs reset the streak.
func (t *ImbalanceTracker) Step(imbalancePct float64) (triggered bool, streak int) {
	if t == nil {
		return false, 0
	}
	if !isFinite(imbalancePct) || imbalancePct < t.ThresholdPct {
		t.ConsecutiveAbove = 0
		return false, 0
	}
	t.ConsecutiveAbove++
	return t.ConsecutiveAbove >= t.HoldRounds, t.ConsecutiveAbove
}

func safeRatioPct(used, total float64) float64 {
	if !isFinite(used) || !isFinite(total) || total <= 0 {
		return 0
	}
	if used < 0 {
		used = 0
	}
	pct := (used / total) * 100.0
	if !isFinite(pct) {
		return 0
	}
	return pct
}

func normalizeWeights(mode CRSMode, w CRSWeights) [4]float64 {
	vals := [4]float64{w.CPU, w.Memory, w.Disk, w.Network}
	for i := range vals {
		if !isFinite(vals[i]) || vals[i] < 0 {
			vals[i] = 0
		}
	}
	sum := vals[0] + vals[1] + vals[2] + vals[3]
	if sum <= 0 {
		switch mode {
		case CRSModeBasic:
			// Basic mode prioritizes guest count in column 0 with light resource tie-breaks.
			vals = [4]float64{0.70, 0.15, 0.15, 0.0}
		default:
			vals = [4]float64{0.40, 0.40, 0.10, 0.10}
		}
		sum = vals[0] + vals[1] + vals[2] + vals[3]
	}
	for i := range vals {
		vals[i] /= sum
	}
	return vals
}

// ClusterImbalance computes a 0-100% imbalance spread across online non-maintenance nodes.
// For basic mode it measures relative guest-count spread ((max-min)/max * 100).
// For static/dynamic modes it takes the larger of CPU and memory utilization spreads.
func ClusterImbalance(nodes []CRSNode, mode CRSMode) float64 {
	if mode == "" {
		mode = CRSModeDynamic
	}
	active := make([]CRSNode, 0, len(nodes))
	for _, n := range nodes {
		if n.Online && !n.Maintenance {
			active = append(active, n)
		}
	}
	if len(active) < 2 {
		return 0
	}

	if mode == CRSModeBasic {
		minC, maxC := active[0].GuestCount, active[0].GuestCount
		if minC < 0 {
			minC = 0
		}
		if maxC < 0 {
			maxC = 0
		}
		for _, n := range active[1:] {
			c := n.GuestCount
			if c < 0 {
				c = 0
			}
			if c < minC {
				minC = c
			}
			if c > maxC {
				maxC = c
			}
		}
		if maxC == 0 {
			return 0
		}
		return clampFloat(float64(maxC-minC)/float64(maxC)*100.0, 0, 100)
	}

	cpuPct := func(n CRSNode) float64 {
		if mode == CRSModeStatic {
			return clampFloat(safeRatioPct(n.CPUAllocated, n.CPUCores), 0, 100)
		}
		if !isFinite(n.CPULoadPct) {
			return 0
		}
		return clampFloat(n.CPULoadPct, 0, 100)
	}
	memPct := func(n CRSNode) float64 {
		if mode == CRSModeStatic {
			return clampFloat(safeRatioPct(n.MemoryAllocatedGiB, n.MemoryTotalGiB), 0, 100)
		}
		return clampFloat(safeRatioPct(n.MemoryUsedGiB, n.MemoryTotalGiB), 0, 100)
	}

	minCPU, maxCPU := cpuPct(active[0]), cpuPct(active[0])
	minMem, maxMem := memPct(active[0]), memPct(active[0])
	for _, n := range active[1:] {
		c := cpuPct(n)
		m := memPct(n)
		if c < minCPU {
			minCPU = c
		}
		if c > maxCPU {
			maxCPU = c
		}
		if m < minMem {
			minMem = m
		}
		if m > maxMem {
			maxMem = m
		}
	}
	return clampFloat(math.Max(maxCPU-minCPU, maxMem-minMem), 0, 100)
}

// RankPlacement runs a clean-room TOPSIS (Hwang & Yoon 1981) multi-criteria ranking
// across candidate cluster nodes without any external dependencies.
// Criteria columns:
//   - Column 0 (cost, lower is better): guest count+1 (basic) or projected CPU % (static/dynamic)
//   - Column 1 (cost, lower is better): projected memory %
//   - Column 2 (benefit, higher is better): free disk ratio (0..1)
//   - Column 3 (cost, lower is better): network load % (0..100)
func RankPlacement(nodes []CRSNode, workload CRSWorkload, cfg CRSConfig) (CRSResult, error) {
	mode := cfg.Mode
	if mode == "" {
		mode = CRSModeDynamic
	}
	if mode != CRSModeBasic && mode != CRSModeStatic && mode != CRSModeDynamic {
		return CRSResult{}, errors.New("unsupported CRS mode")
	}

	threshold := cfg.ImbalanceThresholdPct
	if !isFinite(threshold) || threshold <= 0 || threshold > 100 {
		threshold = DefaultCRSImbalanceThresholdPct
	}
	maxMemPct := cfg.MaxMemoryUtilPct
	if !isFinite(maxMemPct) || maxMemPct <= 0 || maxMemPct > 100 {
		maxMemPct = DefaultCRSMaxMemoryUtilPct
	}

	wVCPUs := workload.VCPUs
	if !isFinite(wVCPUs) || wVCPUs < 0 {
		wVCPUs = 0
	}
	wMem := workload.MemoryGiB
	if !isFinite(wMem) || wMem < 0 {
		wMem = 0
	}

	excluded := make(map[string]struct{}, len(workload.ExcludeNodeIDs))
	for _, id := range workload.ExcludeNodeIDs {
		excluded[id] = struct{}{}
	}

	imbalance := ClusterImbalance(nodes, mode)
	res := CRSResult{
		Mode:                mode,
		Candidates:          make([]CRSCandidate, 0, len(nodes)),
		ClusterImbalancePct: imbalance,
		ThresholdPct:        threshold,
		Imbalanced:          imbalance >= threshold,
	}

	type eligibleRow struct {
		cand   CRSCandidate
		matrix [4]float64
	}
	eligible := make([]eligibleRow, 0, len(nodes))
	ineligible := make([]CRSCandidate, 0)

	for _, n := range nodes {
		cand := CRSCandidate{
			NodeID:   n.ID,
			Hostname: n.Hostname,
		}
		if !n.Online {
			cand.Reason = "node_offline"
			ineligible = append(ineligible, cand)
			continue
		}
		if n.Maintenance {
			cand.Reason = "node_maintenance"
			ineligible = append(ineligible, cand)
			continue
		}
		if _, skip := excluded[n.ID]; skip {
			cand.Reason = "node_excluded"
			ineligible = append(ineligible, cand)
			continue
		}
		if !isFinite(n.MemoryTotalGiB) || n.MemoryTotalGiB <= 0 {
			cand.Reason = "invalid_memory_capacity"
			ineligible = append(ineligible, cand)
			continue
		}

		var projCPU, projMem float64
		switch mode {
		case CRSModeBasic:
			gc := n.GuestCount
			if gc < 0 {
				gc = 0
			}
			projCPU = float64(gc + 1)
			projMem = safeRatioPct(n.MemoryUsedGiB+wMem, n.MemoryTotalGiB)
		case CRSModeStatic:
			projCPU = safeRatioPct(n.CPUAllocated+wVCPUs, n.CPUCores)
			projMem = safeRatioPct(n.MemoryAllocatedGiB+wMem, n.MemoryTotalGiB)
		case CRSModeDynamic:
			baseCPU := 0.0
			if isFinite(n.CPULoadPct) && n.CPULoadPct > 0 {
				baseCPU = n.CPULoadPct
			}
			projCPU = baseCPU + safeRatioPct(wVCPUs, n.CPUCores)
			projMem = safeRatioPct(n.MemoryUsedGiB+wMem, n.MemoryTotalGiB)
		}

		if projMem > maxMemPct {
			cand.ProjectedCPUPct = projCPU
			cand.ProjectedMemPct = projMem
			cand.Reason = "memory_headroom_exceeded"
			ineligible = append(ineligible, cand)
			continue
		}

		diskFree := 0.0
		if isFinite(n.DiskFreeRatio) {
			diskFree = clampFloat(n.DiskFreeRatio, 0, 1)
		}
		netLoad := 0.0
		if isFinite(n.NetworkLoadPct) {
			netLoad = clampFloat(n.NetworkLoadPct, 0, 100)
		}

		cand.Eligible = true
		cand.ProjectedCPUPct = projCPU
		cand.ProjectedMemPct = projMem
		eligible = append(eligible, eligibleRow{
			cand:   cand,
			matrix: [4]float64{projCPU, projMem, diskFree, netLoad},
		})
	}

	if len(eligible) == 1 {
		eligible[0].cand.Score = 1.0
		eligible[0].cand.Rank = 1
		res.RecommendedNodeID = eligible[0].cand.NodeID
		res.Candidates = append(res.Candidates, eligible[0].cand)
	} else if len(eligible) > 1 {
		weights := normalizeWeights(mode, cfg.Weights)
		// Vector normalization across each column.
		var norms [4]float64
		for j := range 4 {
			var sumSq float64
			for i := range eligible {
				val := eligible[i].matrix[j]
				sumSq += val * val
			}
			if sumSq > 0 && isFinite(sumSq) {
				norms[j] = math.Sqrt(sumSq)
			}
		}

		weighted := make([][4]float64, len(eligible))
		for i := range eligible {
			for j := range 4 {
				if norms[j] > 0 {
					weighted[i][j] = (eligible[i].matrix[j] / norms[j]) * weights[j]
				}
			}
		}

		// Column 2 (DiskFreeRatio) is a benefit criterion (higher is better); others are costs.
		isBenefit := [4]bool{false, false, true, false}
		var idealBest, idealWorst [4]float64
		for j := range 4 {
			minV, maxV := weighted[0][j], weighted[0][j]
			for i := 1; i < len(weighted); i++ {
				v := weighted[i][j]
				if v < minV {
					minV = v
				}
				if v > maxV {
					maxV = v
				}
			}
			if isBenefit[j] {
				idealBest[j] = maxV
				idealWorst[j] = minV
			} else {
				idealBest[j] = minV
				idealWorst[j] = maxV
			}
		}

		for i := range eligible {
			var sqBest, sqWorst float64
			for j := range 4 {
				db := weighted[i][j] - idealBest[j]
				dw := weighted[i][j] - idealWorst[j]
				sqBest += db * db
				sqWorst += dw * dw
			}
			dBest := math.Sqrt(sqBest)
			dWorst := math.Sqrt(sqWorst)
			denom := dBest + dWorst
			score := 0.5
			if denom > 0 && isFinite(denom) {
				score = clampFloat(dWorst/denom, 0, 1)
			}
			eligible[i].cand.DistanceBest = dBest
			eligible[i].cand.DistanceWorst = dWorst
			eligible[i].cand.Score = score
		}

		sort.Slice(eligible, func(i, j int) bool {
			if eligible[i].cand.Score != eligible[j].cand.Score {
				return eligible[i].cand.Score > eligible[j].cand.Score
			}
			return eligible[i].cand.NodeID < eligible[j].cand.NodeID
		})
		for i := range eligible {
			eligible[i].cand.Rank = i + 1
			res.Candidates = append(res.Candidates, eligible[i].cand)
		}
		res.RecommendedNodeID = eligible[0].cand.NodeID
	}

	sort.Slice(ineligible, func(i, j int) bool {
		return ineligible[i].NodeID < ineligible[j].NodeID
	})
	res.Candidates = append(res.Candidates, ineligible...)
	return res, nil
}
