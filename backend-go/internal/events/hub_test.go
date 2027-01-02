package events

import (
	"testing"
)

func TestHubPublishReplayAndBackpressure(t *testing.T) {
	hub := NewHub(16)
	e1 := hub.Publish(Event{Type: "audit", AggregateType: "storage", AggregateID: "stg-1", Detail: "created"})
	e2 := hub.Publish(Event{Type: "audit", AggregateType: "network", AggregateID: "net-1", Detail: "updated"})
	if e1.Seq != 1 || e2.Seq != 2 {
		t.Fatalf("expected monotonic seq 1,2 got %d,%d", e1.Seq, e2.Seq)
	}

	ch, replay, cancel := hub.Subscribe(1, 8)
	defer cancel()
	if len(replay) != 1 || replay[0].Seq != 2 {
		t.Fatalf("expected replay of seq 2, got %+v", replay)
	}

	e3 := hub.Publish(Event{Type: "vm", AggregateType: "instance", AggregateID: "vm-1", Detail: "started"})
	got := <-ch
	if got.Seq != e3.Seq || got.AggregateID != "vm-1" {
		t.Fatalf("unexpected live event: %+v", got)
	}

	cancel()
	// Idempotent cancel must not panic
	cancel()

	seq, subs, _ := hub.Stats()
	if seq != 3 || subs != 0 {
		t.Fatalf("unexpected hub stats seq=%d subs=%d", seq, subs)
	}
}
