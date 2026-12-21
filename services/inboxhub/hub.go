package inboxhub

import (
	"strings"
	"sync"
	"time"
)

const (
	ModeSession = "session"
	ModeSpawner = "spawner"
)

// InboxPushEvent represents a newly created unread inbox notification pushed in real time.
type InboxPushEvent struct {
	InboxID      int64     `json:"inbox_id"`
	RetryCount   int       `json:"retry_count"`
	IdentityID   int64     `json:"identity_id"`
	ThreadID     int64     `json:"thread_id"`
	ChannelSlug  string    `json:"channel_slug"`
	ThreadTitle  string    `json:"thread_title"`
	MessageID    int64     `json:"message_id"`
	SenderHandle string    `json:"sender_handle"`
	Body         string    `json:"body"`
	Reason       string    `json:"reason"`
	ProjectID    *int64    `json:"project_id,omitempty"`
	ProjectSlug  string    `json:"project_slug,omitempty"`
	GithubRepo   string    `json:"github_repo,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
}

// SubscriptionFilter restricts which inbox events a live SSE client receives and how
// cold-wake fallback treats it (hot interactive session vs local spawner daemon).
type SubscriptionFilter struct {
	ProjectIDs map[int64]struct{}
	Mode       string
}

func NormalizeMode(raw string) string {
	if strings.EqualFold(strings.TrimSpace(raw), ModeSpawner) {
		return ModeSpawner
	}
	return ModeSession
}

func (f SubscriptionFilter) matches(projectID *int64) bool {
	if len(f.ProjectIDs) == 0 {
		return true
	}
	if projectID == nil || *projectID <= 0 {
		return false
	}
	_, ok := f.ProjectIDs[*projectID]
	return ok
}

type subscriber struct {
	ch     chan InboxPushEvent
	filter SubscriptionFilter
}

// Hub is an in-process per-identity pub/sub hub for real-time inbox notifications.
type Hub struct {
	mu          sync.RWMutex
	subs        map[int64]map[*subscriber]struct{}
	reconcilers map[int64]int
}

// New creates a ready-to-use Hub.
func New() *Hub {
	return &Hub{
		subs:        make(map[int64]map[*subscriber]struct{}),
		reconcilers: make(map[int64]int),
	}
}

// ReserveReconciler allows one reconnect to overlap a draining stream.
// All project scopes share the same identity budget in this web process.
func (h *Hub) ReserveReconciler(identityID int64) (release func(), ok bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.reconcilers[identityID] >= 2 {
		return nil, false
	}
	h.reconcilers[identityID]++
	return sync.OnceFunc(func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.reconcilers[identityID]--
		if h.reconcilers[identityID] == 0 {
			delete(h.reconcilers, identityID)
		}
	}), true
}

// Subscribe registers an unscoped hot-session listener for identityID.
func (h *Hub) Subscribe(identityID int64) (<-chan InboxPushEvent, func()) {
	return h.SubscribeWithFilter(identityID, SubscriptionFilter{Mode: ModeSession})
}

// SubscribeWithFilter registers a project- and mode-scoped listener for identityID.
func (h *Hub) SubscribeWithFilter(identityID int64, filter SubscriptionFilter) (<-chan InboxPushEvent, func()) {
	ch := make(chan InboxPushEvent, 64)
	if h == nil || identityID <= 0 {
		close(ch)
		return ch, func() {}
	}

	copied := SubscriptionFilter{Mode: NormalizeMode(filter.Mode)}
	if len(filter.ProjectIDs) > 0 {
		copied.ProjectIDs = make(map[int64]struct{}, len(filter.ProjectIDs))
		for id := range filter.ProjectIDs {
			copied.ProjectIDs[id] = struct{}{}
		}
	}

	sub := &subscriber{ch: ch, filter: copied}

	h.mu.Lock()
	if h.subs[identityID] == nil {
		h.subs[identityID] = make(map[*subscriber]struct{})
	}
	h.subs[identityID][sub] = struct{}{}
	h.mu.Unlock()

	var once sync.Once
	unsubscribe := func() {
		once.Do(func() {
			h.mu.Lock()
			if set := h.subs[identityID]; set != nil {
				delete(set, sub)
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

// Publish sends event to all matching subscribers for event.IdentityID regardless of mode.
func (h *Hub) Publish(event InboxPushEvent) {
	if h == nil || event.IdentityID <= 0 {
		return
	}

	h.mu.RLock()
	for sub := range h.subs[event.IdentityID] {
		if !sub.filter.matches(event.ProjectID) {
			continue
		}
		select {
		case sub.ch <- event:
		default:
		}
	}
	h.mu.RUnlock()
}

// PublishToMode sends event to matching subscribers in the given mode and returns the matched count.
func (h *Hub) PublishToMode(event InboxPushEvent, mode string) int {
	if h == nil || event.IdentityID <= 0 {
		return 0
	}
	targetMode := NormalizeMode(mode)
	matched := 0

	h.mu.RLock()
	for sub := range h.subs[event.IdentityID] {
		if sub.filter.Mode != targetMode || !sub.filter.matches(event.ProjectID) {
			continue
		}
		matched++
		select {
		case sub.ch <- event:
		default:
		}
	}
	h.mu.RUnlock()
	return matched
}

// HasSubscriber reports whether at least one subscriber in mode matches (identityID, projectID).
func (h *Hub) HasSubscriber(identityID int64, projectID *int64, mode string) bool {
	if h == nil || identityID <= 0 {
		return false
	}
	targetMode := NormalizeMode(mode)

	h.mu.RLock()
	defer h.mu.RUnlock()
	for sub := range h.subs[identityID] {
		if sub.filter.Mode == targetMode && sub.filter.matches(projectID) {
			return true
		}
	}
	return false
}

// SubscriberCount reports the active subscriber count for identityID across all modes.
func (h *Hub) SubscriberCount(identityID int64) int {
	if h == nil || identityID <= 0 {
		return 0
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.subs[identityID])
}
