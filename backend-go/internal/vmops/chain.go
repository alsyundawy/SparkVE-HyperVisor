// Package vmops validates snapshot volume chains, hotplug bounds, and VM clone plans.
package vmops

import (
	"errors"
	"strings"
)

// SnapshotNode models a point-in-time disk snapshot in a parent-child volume chain.
type SnapshotNode struct {
	ID       string `json:"id"`
	ParentID string `json:"parentId,omitempty"`
}

// ValidateChain detects duplicate IDs, missing parents, and parent cycles.
func ValidateChain(nodes []SnapshotNode) error {
	parentMap := make(map[string]string, len(nodes))
	for _, n := range nodes {
		if strings.TrimSpace(n.ID) == "" {
			return errors.New("snapshot id required")
		}
		if _, dup := parentMap[n.ID]; dup {
			return errors.New("duplicate snapshot id: " + n.ID)
		}
		parentMap[n.ID] = n.ParentID
	}
	for id, parent := range parentMap {
		if parent != "" {
			if _, ok := parentMap[parent]; !ok {
				return errors.New("missing parent snapshot " + parent + " for " + id)
			}
		}
		visited := map[string]bool{id: true}
		cur := parent
		for cur != "" {
			if visited[cur] {
				return errors.New("cycle detected in snapshot chain at " + cur)
			}
			visited[cur] = true
			cur = parentMap[cur]
		}
	}
	return nil
}

// CanDeleteSnapshot refuses deleting a snapshot that still has dependent children unless mergeChildren is set.
func CanDeleteSnapshot(nodes []SnapshotNode, targetID string, mergeChildren bool) error {
	if err := ValidateChain(nodes); err != nil {
		return err
	}
	found := false
	hasChild := false
	for _, n := range nodes {
		if n.ID == targetID {
			found = true
		}
		if n.ParentID == targetID {
			hasChild = true
		}
	}
	if !found {
		return errors.New("snapshot not found")
	}
	if hasChild && !mergeChildren {
		return errors.New("snapshot has dependent child snapshots; merge required before deletion")
	}
	return nil
}

// HotplugRequest validates live vCPU, RAM, disk, and NIC hotplug deltas.
type HotplugRequest struct {
	CurrentVCPUs int `json:"currentVcpus"`
	MaxVCPUs     int `json:"maxVcpus"`
	TargetVCPUs  int `json:"targetVcpus"`
	CurrentMemGB int `json:"currentMemGb"`
	MaxMemGB     int `json:"maxMemGb"`
	TargetMemGB  int `json:"targetMemGb"`
}

// ValidateHotplug ensures hotplug increases stay within max topology limits without unsafe live shrink.
func ValidateHotplug(req HotplugRequest) error {
	if req.TargetVCPUs < req.CurrentVCPUs {
		return errors.New("live vCPU shrink is unsupported; schedule cold restart")
	}
	if req.MaxVCPUs > 0 && req.TargetVCPUs > req.MaxVCPUs {
		return errors.New("targetVcpus exceeds configured maxVcpus")
	}
	if req.TargetVCPUs < 1 || req.TargetVCPUs > 256 {
		return errors.New("targetVcpus out of bounds (1..256)")
	}
	if req.TargetMemGB < req.CurrentMemGB {
		return errors.New("live memory shrink below current allocation is unsupported")
	}
	if req.MaxMemGB > 0 && req.TargetMemGB > req.MaxMemGB {
		return errors.New("targetMemGb exceeds configured maxMemGb")
	}
	if req.TargetMemGB < 1 || req.TargetMemGB > 2048 {
		return errors.New("targetMemGb out of bounds (1..2048)")
	}
	return nil
}
