package cluster

import (
	"testing"
	"time"
)

func TestQuorumAndFencedLeases(t *testing.T) {
	if QuorumRequired(3) != 2 || !HasQuorum(3, 2) || HasQuorum(3, 1) {
		t.Fatal("unexpected 3-node quorum math")
	}
	if !DrainAllowed(3, 3) || DrainAllowed(3, 2) {
		t.Fatal("unexpected drain guard")
	}
	lm := NewLeaseManager()
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	l1, err := lm.Acquire("vm-1", "node-a", 15*time.Second, now)
	if err != nil || l1.Epoch != 1 {
		t.Fatalf("Acquire failed: %v %+v", err, l1)
	}
	if _, err := lm.Acquire("vm-1", "node-b", 15*time.Second, now.Add(5*time.Second)); err == nil {
		t.Fatal("expected dual-ownership rejection")
	}
	if err := lm.Release("vm-1", "node-a", 99); err == nil {
		t.Fatal("expected stale epoch rejection")
	}
	l2, err := lm.Acquire("vm-1", "node-b", 15*time.Second, now.Add(20*time.Second))
	if err != nil || l2.Epoch != 2 {
		t.Fatalf("expected fenced takeover epoch 2: %v %+v", err, l2)
	}
}
