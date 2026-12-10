package inboxhub

import (
	"sync"
	"time"
)

// InboxPushEvent represents a newly created unread inbox notification pushed in real time.
type InboxPushEvent struct {
	InboxID      int64     `json:"inbox_id"`
	IdentityID   int64     `json:"identity_id"`
	ThreadID     int64     `json:"thread_id"`
	ChannelSlug  string    `json:"channel_slug"`
	ThreadTitle  string    `json:"thread_title"`
	MessageID    int64     `json:"message_id"`
	SenderHandle string    `json:"sender_handle"`
	Body         string    `json:"body"`
	Reason       string    `json:"reason"`
	CreatedAt    time.Time `json:"created_at"`
}

// Hub is an in-process per-identity pub/sub hub for real-time inbox notifications.
type Hub struct {
	mu   sync.RWMutex
	subs map[int64]map[chan InboxPushEvent]struct{}
}

// New creates a ready-to-use Hub.
func New() *Hub {
	return &Hub{
		subs: make(map[int64]map[chan InboxPushEvent]struct{}),
	}
}

// Subscribe registers a listener for identityID and returns a receive channel and idempotent unsubscribe func.
func (h *Hub) Subscribe(identityID int64) (<-chan InboxPushEvent, func()) {
	ch := make(chan InboxPushEvent, 64)
	if h == nil || identityID <= 0 {
		close(ch)
		return ch, func() {}
	}

	h.mu.Lock()
	if h.subs[identityID] == nil {
		h.subs[identityID] = make(map[chan InboxPushEvent]struct{})
	}
	h.subs[identityID][ch] = struct{}{}
	h.mu.Unlock()

	var once sync.Once
	unsubscribe := func() {
		once.Do(func() {
			h.mu.Lock()
			if set := h.subs[identityID]; set != nil {
				delete(set, ch)
				if len(set) == 0 {
					delete(h.subs, identityID)
				}
			}
			close(ch)
			h.mu.Unlock()
		})
	}
	return ch, unsubscribe
}

// Publish sends event to all active subscribers for event.IdentityID without blocking.
func (h *Hub) Publish(event InboxPushEvent) {
	if h == nil || event.IdentityID <= 0 {
		return
	}

	h.mu.RLock()
	set := h.subs[event.IdentityID]
	for ch := range set {
		select {
		case ch <- event:
		default:
		}
	}
	h.mu.RUnlock()
}

// SubscriberCount reports the active subscriber count for identityID.
func (h *Hub) SubscriberCount(identityID int64) int {
	if h == nil || identityID <= 0 {
		return 0
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.subs[identityID])
}
