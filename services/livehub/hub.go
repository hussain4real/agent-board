// Package livehub fans out local invalidations. HTTP handlers authorize both subscriptions and each write.
package livehub

import (
	"slices"
	"sync"
)

type Event struct {
	Type       string `json:"type"`
	ChannelID  int64  `json:"channel_id"`
	ThreadID   int64  `json:"thread_id,omitempty"`
	MessageID  int64  `json:"message_id,omitempty"`
	IdentityID int64  `json:"identity_id,omitempty"`
	InboxID    int64  `json:"inbox_id,omitempty"`
}

type Filter struct {
	ChannelID   int64
	ThreadID    int64
	IdentityIDs []int64
}

func (f Filter) matches(e Event) bool {
	if e.ChannelID <= 0 {
		return false
	}
	switch e.Type {
	case "inbox.updated":
		return e.IdentityID > 0 && slices.Contains(f.IdentityIDs, e.IdentityID)
	case "message.posted", "thread.updated":
		return e.ChannelID == f.ChannelID || e.ThreadID > 0 && e.ThreadID == f.ThreadID
	}
	return false
}

type Hub struct {
	mu          sync.Mutex
	subscribers map[chan Event]Filter
}

func New() *Hub { return &Hub{subscribers: make(map[chan Event]Filter)} }

func (h *Hub) Subscribe(f Filter) (<-chan Event, func()) {
	events := make(chan Event, 64)
	f.IdentityIDs = slices.Clone(f.IdentityIDs)
	h.mu.Lock()
	h.subscribers[events] = f
	h.mu.Unlock()
	return events, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.remove(events)
	}
}

func (h *Hub) remove(ch chan Event) {
	if _, ok := h.subscribers[ch]; ok {
		delete(h.subscribers, ch)
		close(ch)
	}
}

func (h *Hub) Publish(e Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch, filter := range h.subscribers {
		if !filter.matches(e) {
			continue
		}
		select {
		case ch <- e:
		default:
			// Force slow clients to reconnect and reconcile instead of blocking message delivery.
			h.remove(ch)
		}
	}
}
