// Package ha implements SparkVE's fail-closed High Availability state machine and N+1 admission check.
// Policy: HA Restart != vSphere FT. Heartbeat loss alone never proves a node is dead;
// workloads may transition to Recovering ONLY after FencingConfirmed.
package ha

import (
	"errors"
	"fmt"
	"time"
)

// State represents a managed workload's HA lifecycle state.
type State string

// Supported HA lifecycle states.
const (
	StateHealthy          State = "Healthy"
	StateSuspected        State = "Suspected"
	StateFencingPending   State = "FencingPending"
	StateFencingConfirmed State = "FencingConfirmed"
	StateRecovering       State = "Recovering"
	StateRecovered        State = "Recovered"
	StateFailed           State = "Failed"
)

// ErrInvalidTransition is returned when a state change violates HA safety invariants.
var ErrInvalidTransition = errors.New("invalid HA state transition")

var allowedTransitions = map[State]map[State]bool{
	StateHealthy: {
		StateSuspected: true,
	},
	StateSuspected: {
		StateHealthy:        true,
		StateFencingPending: true,
	},
	StateFencingPending: {
		StateFencingConfirmed: true,
		StateFailed:           true,
	},
	StateFencingConfirmed: {
		StateRecovering: true,
		StateFailed:     true,
	},
	StateRecovering: {
		StateRecovered: true,
		StateFailed:    true,
	},
	StateRecovered: {
		StateHealthy:   true,
		StateSuspected: true,
	},
	StateFailed: {
		StateSuspected: true,
		StateHealthy:   true,
	},
}

// TransitionEvent records an auditable HA state change.
type TransitionEvent struct {
	From      State     `json:"from"`
	To        State     `json:"to"`
	Reason    string    `json:"reason"`
	Timestamp time.Time `json:"timestamp"`
}

// ResourceState tracks one HA-protected VM's current safety state.
type ResourceState struct {
	VMID    string            `json:"vmId"`
	NodeID  string            `json:"nodeId"`
	State   State             `json:"state"`
	History []TransitionEvent `json:"history"`
}

// NewResourceState initializes a protected VM in StateHealthy.
func NewResourceState(vmID, nodeID string) *ResourceState {
	return &ResourceState{
		VMID:    vmID,
		NodeID:  nodeID,
		State:   StateHealthy,
		History: make([]TransitionEvent, 0, 8),
	}
}

// Transition applies a guarded state transition, strictly enforcing fencing before recovery.
func (r *ResourceState) Transition(next State, reason string, now time.Time) error {
	if r == nil {
		return ErrInvalidTransition
	}
	if !allowedTransitions[r.State][next] {
		return fmt.Errorf("%w: %s -> %s", ErrInvalidTransition, r.State, next)
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	ev := TransitionEvent{
		From:      r.State,
		To:        next,
		Reason:    reason,
		Timestamp: now.UTC(),
	}
	r.State = next
	r.History = append(r.History, ev)
	return nil
}

// NodeCapacity represents allocatable CPU/RAM on a healthy cluster node.
type NodeCapacity struct {
	ID            string
	TotalMemoryGB float64
	UsedMemoryGB  float64
	TotalVCPUs    int
	UsedVCPUs     int
}

// AdmissionResult describes whether a cluster satisfies N+1 HA failover capacity.
type AdmissionResult struct {
	Satisfied        bool    `json:"satisfied"`
	MinFreeMemAfter  float64 `json:"minFreeMemAfterGb"`
	MaxFailureNodeID string  `json:"worstCaseNodeId"`
	Reason           string  `json:"reason"`
}

// CheckNPlusOne verifies that losing any single node still leaves enough RAM across
// the surviving nodes to host all workloads from that failed node.
func CheckNPlusOne(nodes []NodeCapacity) AdmissionResult {
	if len(nodes) < 2 {
		return AdmissionResult{
			Satisfied: false,
			Reason:    "N+1 admission control requires at least 2 online nodes",
		}
	}
	totalFree := 0.0
	for _, n := range nodes {
		free := n.TotalMemoryGB - n.UsedMemoryGB
		if free > 0 {
			totalFree += free
		}
	}

	worstNode := ""
	worstSurplus := 0.0
	first := true
	for _, failed := range nodes {
		failedFree := failed.TotalMemoryGB - failed.UsedMemoryGB
		if failedFree < 0 {
			failedFree = 0
		}
		survivingFree := totalFree - failedFree
		surplus := survivingFree - failed.UsedMemoryGB
		if first || surplus < worstSurplus {
			worstSurplus = surplus
			worstNode = failed.ID
			first = false
		}
	}

	if worstSurplus < 0 {
		return AdmissionResult{
			Satisfied:        false,
			MinFreeMemAfter:  worstSurplus,
			MaxFailureNodeID: worstNode,
			Reason:           fmt.Sprintf("losing node %s causes %.1f GiB RAM deficit", worstNode, -worstSurplus),
		}
	}
	return AdmissionResult{
		Satisfied:        true,
		MinFreeMemAfter:  worstSurplus,
		MaxFailureNodeID: worstNode,
		Reason:           "cluster meets N+1 memory failover reserve",
	}
}
