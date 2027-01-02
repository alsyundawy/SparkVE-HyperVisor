// Package events provides a bounded Server-Sent Events hub with replay support.
package events

import (
	"sync"
	"time"
)

// Event represents a real control-plane event streamed over SSE (monotonic Seq).
type Event struct {
	Seq           int64     `json:"seq"`
	Type          string    `json:"type"`
	AggregateType string    `json:"aggregateType"`
	AggregateID   string    `json:"aggregateId"`
	CorrelationID string    `json:"correlationId,omitempty"`
	Detail        string    `json:"detail,omitempty"`
	Timestamp     time.Time `json:"timestamp"`
}

// Hub fans out real control-plane events with bounded history for Last-Event-ID replay.
type Hub struct {
	mu          sync.RWMutex
	seq         int64
	maxHistory  int
	history     []Event
	subscribers map[chan Event]struct{}
	dropped     int64
}

// NewHub constructs an event Hub retaining up to maxHistory recent events.
func NewHub(maxHistory int) *Hub {
	if maxHistory < 16 {
		maxHistory = 16
	}
	return &Hub{
		maxHistory:  maxHistory,
		history:     make([]Event, 0, maxHistory),
		subscribers: make(map[chan Event]struct{}),
	}
}

// Publish appends an event with the next monotonic sequence number and broadcasts non-blockingly.
func (h *Hub) Publish(evt Event) Event {
	h.mu.Lock()
	h.seq++
	evt.Seq = h.seq
	if evt.Timestamp.IsZero() {
		evt.Timestamp = time.Now().UTC()
	}
	h.history = append(h.history, evt)
	if len(h.history) > h.maxHistory {
		copy(h.history, h.history[len(h.history)-h.maxHistory:])
		h.history = h.history[:h.maxHistory]
	}
	for ch := range h.subscribers {
		select {
		case ch <- evt:
		default:
			h.dropped++
		}
	}
	h.mu.Unlock()
	return evt
}

// Subscribe registers a buffered subscriber channel and returns events newer than lastSeq.
func (h *Hub) Subscribe(lastSeq int64, bufSize int) (chan Event, []Event, func()) {
	if bufSize < 8 {
		bufSize = 8
	}
	ch := make(chan Event, bufSize)
	h.mu.Lock()
	replay := make([]Event, 0)
	if lastSeq > 0 {
		for _, e := range h.history {
			if e.Seq > lastSeq {
				replay = append(replay, e)
			}
		}
	}
	h.subscribers[ch] = struct{}{}
	h.mu.Unlock()

	var once sync.Once
	cancel := func() {
		once.Do(func() {
			h.mu.Lock()
			delete(h.subscribers, ch)
			close(ch)
			h.mu.Unlock()
		})
	}
	return ch, replay, cancel
}

// Stats returns the current sequence cursor, subscriber count, and dropped broadcast count.
func (h *Hub) Stats() (seq int64, subscribers int, dropped int64) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.seq, len(h.subscribers), h.dropped
}
