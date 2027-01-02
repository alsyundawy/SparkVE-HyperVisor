// Package drs implements SparkVE's advisory-first Distributed Resource Scheduler.
// Recommendations are strictly read-only proposals; automatic migration is never forced.
package drs

import (
	"fmt"
	"sort"
)

const (
	defaultHighMemPercent = 80.0
	defaultHighCPUPercent = 80.0
	defaultImbalanceDelta = 15.0
)

// NodeState captures observed capacity and load metrics for a single cluster node.
type NodeState struct {
	ID            string  `json:"id"`
	Hostname      string  `json:"hostname"`
	Status        string  `json:"status"`
	CPUCores      int     `json:"cpuCores"`
	CPUPercent    float64 `json:"cpuPercent"`
	MemoryTotalGB float64 `json:"memoryTotalGb"`
	MemoryUsedGB  float64 `json:"memoryUsedGb"`
}

// VMState captures minimal live VM attributes relevant to placement scoring.
type VMState struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	NodeID     string  `json:"nodeId"`
	Status     string  `json:"status"`
	VCPUs      int     `json:"vcpus"`
	MemoryGB   float64 `json:"memoryGb"`
	AntiAffTag string  `json:"antiAffinityTag,omitempty"`
}

// Recommendation describes a single advisory VM placement action.
type Recommendation struct {
	VMID           string  `json:"vmId"`
	VMName         string  `json:"vmName"`
	FromNode       string  `json:"fromNode"`
	ToNode         string  `json:"toNode"`
	Priority       string  `json:"priority"`
	Reason         string  `json:"reason"`
	SourceMemAfter float64 `json:"sourceMemPercentAfter"`
	TargetMemAfter float64 `json:"targetMemPercentAfter"`
}

// Report summarizes cluster balance and advisory migration suggestions.
type Report struct {
	Mode            string           `json:"mode"`
	Balanced        bool             `json:"balanced"`
	NodesEvaluated  int              `json:"nodesEvaluated"`
	VMsEvaluated    int              `json:"vmsEvaluated"`
	Recommendations []Recommendation `json:"recommendations"`
}

func memPct(used, total float64) float64 {
	if total <= 0 {
		return 0
	}
	return (used / total) * 100.0
}

// Recommend computes deterministic advisory-mode VM placement suggestions.
// It prioritizes maintenance-mode evacuation, then memory/CPU pressure rebalancing,
// and never executes migrations automatically.
func Recommend(nodes []NodeState, vms []VMState) Report {
	report := Report{
		Mode:            "advisory",
		Balanced:        true,
		NodesEvaluated:  len(nodes),
		VMsEvaluated:    len(vms),
		Recommendations: make([]Recommendation, 0),
	}
	if len(nodes) < 2 || len(vms) == 0 {
		return report
	}

	sim := make(map[string]*NodeState, len(nodes))
	for i := range nodes {
		n := nodes[i]
		sim[n.ID] = &n
	}

	eligibleTargets := func(excludeID string, vm VMState) []*NodeState {
		out := make([]*NodeState, 0, len(sim))
		for _, n := range sim {
			if n.ID == excludeID || n.Status != "online" {
				continue
			}
			if n.MemoryTotalGB > 0 && (n.MemoryUsedGB+vm.MemoryGB) > (n.MemoryTotalGB*0.90) {
				continue
			}
			if vm.AntiAffTag != "" && hasTagOnNode(vms, n.ID, vm.ID, vm.AntiAffTag) {
				continue
			}
			out = append(out, n)
		}
		sort.Slice(out, func(i, j int) bool {
			return memPct(out[i].MemoryUsedGB, out[i].MemoryTotalGB) < memPct(out[j].MemoryUsedGB, out[j].MemoryTotalGB)
		})
		return out
	}

	// Copy running VMs sorted descending by RAM so heavy workloads relieve pressure in fewest moves.
	running := make([]VMState, 0, len(vms))
	for _, vm := range vms {
		if vm.Status == "running" {
			running = append(running, vm)
		}
	}
	sort.Slice(running, func(i, j int) bool {
		if running[i].MemoryGB != running[j].MemoryGB {
			return running[i].MemoryGB > running[j].MemoryGB
		}
		return running[i].ID < running[j].ID
	})

	for _, vm := range running {
		src, ok := sim[vm.NodeID]
		if !ok {
			continue
		}
		srcMem := memPct(src.MemoryUsedGB, src.MemoryTotalGB)
		maintenance := src.Status == "maintenance"
		overloaded := srcMem >= defaultHighMemPercent || src.CPUPercent >= defaultHighCPUPercent
		if !maintenance && !overloaded {
			continue
		}

		targets := eligibleTargets(src.ID, vm)
		if len(targets) == 0 {
			continue
		}
		dst := targets[0]
		dstMem := memPct(dst.MemoryUsedGB, dst.MemoryTotalGB)
		if !maintenance && (srcMem-dstMem) < defaultImbalanceDelta {
			continue
		}

		src.MemoryUsedGB -= vm.MemoryGB
		if src.MemoryUsedGB < 0 {
			src.MemoryUsedGB = 0
		}
		dst.MemoryUsedGB += vm.MemoryGB

		priority := "medium"
		reason := fmt.Sprintf("rebalance %.1f%% -> %.1f%% RAM", srcMem, dstMem)
		if maintenance {
			priority = "high"
			reason = fmt.Sprintf("evacuate node %s (maintenance mode)", src.Hostname)
		} else if src.CPUPercent >= defaultHighCPUPercent {
			reason = fmt.Sprintf("relieve high CPU (%.1f%%) on %s", src.CPUPercent, src.Hostname)
		}

		report.Recommendations = append(report.Recommendations, Recommendation{
			VMID:           vm.ID,
			VMName:         vm.Name,
			FromNode:       src.Hostname,
			ToNode:         dst.Hostname,
			Priority:       priority,
			Reason:         reason,
			SourceMemAfter: memPct(src.MemoryUsedGB, src.MemoryTotalGB),
			TargetMemAfter: memPct(dst.MemoryUsedGB, dst.MemoryTotalGB),
		})
	}

	report.Balanced = len(report.Recommendations) == 0
	return report
}

func hasTagOnNode(vms []VMState, nodeID, excludeVMID, tag string) bool {
	for _, other := range vms {
		if other.ID != excludeVMID && other.NodeID == nodeID && other.AntiAffTag == tag && other.Status == "running" {
			return true
		}
	}
	return false
}
