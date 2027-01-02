// Package cluster enforces majority quorum checks and monotonically fenced VM ownership leases.
package cluster

import (
	"errors"
	"sync"
	"time"
)

// QuorumRequired computes strict majority quorum size (floor(N/2) + 1).
func QuorumRequired(totalNodes int) int {
	if totalNodes <= 0 {
		return 1
	}
	return (totalNodes / 2) + 1
}

// HasQuorum reports whether healthyNodes satisfies strict majority for totalNodes.
func HasQuorum(totalNodes int, healthyNodes int) bool {
	if totalNodes <= 0 || healthyNodes <= 0 {
		return false
	}
	return healthyNodes >= QuorumRequired(totalNodes)
}

// Lease records exclusive node ownership of a VM protected by a monotonic fencing epoch.
type Lease struct {
	VMID      string    `json:"vmId"`
	OwnerNode string    `json:"ownerNode"`
	Epoch     uint64    `json:"epoch"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// LeaseManager serializes VM lease acquisitions and prevents dual ownership / stale-epoch writes.
type LeaseManager struct {
	mu     sync.Mutex
	leases map[string]Lease
}

// NewLeaseManager constructs an empty LeaseManager.
func NewLeaseManager() *LeaseManager {
	return &LeaseManager{leases: make(map[string]Lease)}
}

// Acquire grants or renews a lease if unexpired owner matches or previous lease expired/fenced.
func (m *LeaseManager) Acquire(vmID string, nodeID string, ttl time.Duration, now time.Time) (Lease, error) {
	if vmID == "" || nodeID == "" {
		return Lease{}, errors.New("vmId and nodeId required")
	}
	if ttl <= 0 {
		ttl = 15 * time.Second
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	now = now.UTC()
	cur, exists := m.leases[vmID]
	if exists && now.Before(cur.ExpiresAt) && cur.OwnerNode != nodeID {
		return Lease{}, errors.New("lease currently held by another node")
	}
	nextEpoch := cur.Epoch + 1
	l := Lease{
		VMID:      vmID,
		OwnerNode: nodeID,
		Epoch:     nextEpoch,
		ExpiresAt: now.Add(ttl),
	}
	m.leases[vmID] = l
	return l, nil
}

// Release frees a VM lease only when owner and epoch match (prevents stale fencing unlocks).
func (m *LeaseManager) Release(vmID string, nodeID string, epoch uint64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cur, exists := m.leases[vmID]
	if !exists {
		return nil
	}
	if cur.OwnerNode != nodeID || cur.Epoch != epoch {
		return errors.New("stale lease release rejected")
	}
	delete(m.leases, vmID)
	return nil
}

// DrainAllowed reports whether placing one more node into maintenance preserves majority quorum.
func DrainAllowed(totalNodes int, healthyNodes int) bool {
	return HasQuorum(totalNodes, healthyNodes-1)
}
