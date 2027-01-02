package ha

import (
	"errors"
	"testing"
	"time"
)

func TestStateMachineRequiresFencingBeforeRecovery(t *testing.T) {
	now := time.Now().UTC()
	res := NewResourceState("vm-01", "node1")

	if err := res.Transition(StateSuspected, "missed heartbeat", now); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Heartbeat loss alone MUST NOT allow recovery without confirmed fencing.
	if err := res.Transition(StateRecovering, "skip fence", now); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("expected ErrInvalidTransition when skipping fencing, got %v", err)
	}
	for _, step := range []State{StateFencingPending, StateFencingConfirmed, StateRecovering, StateRecovered, StateHealthy} {
		if err := res.Transition(step, "verified step", now); err != nil {
			t.Fatalf("transition to %s failed: %v", step, err)
		}
	}
	if len(res.History) != 6 {
		t.Fatalf("expected 6 audit history entries, got %d", len(res.History))
	}
}

func TestCheckNPlusOne(t *testing.T) {
	ok := CheckNPlusOne([]NodeCapacity{
		{ID: "node1", TotalMemoryGB: 64, UsedMemoryGB: 24},
		{ID: "node2", TotalMemoryGB: 64, UsedMemoryGB: 24},
		{ID: "node3", TotalMemoryGB: 64, UsedMemoryGB: 24},
	})
	if !ok.Satisfied {
		t.Fatalf("expected N+1 satisfied, got %+v", ok)
	}

	fail := CheckNPlusOne([]NodeCapacity{
		{ID: "node1", TotalMemoryGB: 64, UsedMemoryGB: 52},
		{ID: "node2", TotalMemoryGB: 64, UsedMemoryGB: 50},
	})
	if fail.Satisfied || fail.MaxFailureNodeID != "node1" {
		t.Fatalf("expected N+1 failure on node1, got %+v", fail)
	}
}
