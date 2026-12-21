package inboxhub

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// ParseAfterEventID resolves a resume cursor from Last-Event-ID header or after_id query param.
func ParseAfterEventID(headerVal, queryVal string) int64 {
	raw := strings.TrimSpace(headerVal)
	if raw == "" {
		raw = strings.TrimSpace(queryVal)
	}
	if raw == "" {
		return 0
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id < 0 {
		return 0
	}
	return id
}

// SetSSEHeaders configures standard Server-Sent Events headers and disables proxy buffering.
func SetSSEHeaders(h http.Header) {
	h.Set("Content-Type", "text/event-stream; charset=utf-8")
	h.Set("Cache-Control", "no-cache, no-transform")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
}

// Reconcile finds missed events using the attempts already written on this stream.
type Reconcile func(context.Context, map[int64]int) ([]InboxPushEvent, error)

// ServeStream writes SSE retry directive, replays catchUp events, and streams live events
// until ctx cancels or the client disconnects.
func ServeStream(
	ctx context.Context,
	w io.Writer,
	catchUp []InboxPushEvent,
	subCh <-chan InboxPushEvent,
	reconcile Reconcile,
	encode func(InboxPushEvent) (eventName string, payload []byte, err error),
) error {
	if _, err := io.WriteString(w, "retry: 2000\n\n"); err != nil {
		return nil
	}

	sent := make(map[int64]int, len(catchUp))
	emit := func(ev InboxPushEvent) bool {
		if ev.InboxID > 0 {
			if attempt, alreadySent := sent[ev.InboxID]; alreadySent && attempt >= ev.RetryCount {
				return true
			}
		}
		eventName, payload, err := encode(ev)
		if err != nil {
			return false
		}
		if _, err := fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", ev.InboxID, eventName, payload); err != nil {
			return false
		}
		if ev.InboxID > 0 {
			sent[ev.InboxID] = ev.RetryCount
		}
		return true
	}

	for _, ev := range catchUp {
		if !emit(ev) {
			return nil
		}
	}

	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case ev, ok := <-subCh:
			if !ok || !emit(ev) {
				return nil
			}
		case <-ticker.C:
			if _, err := io.WriteString(w, ": keepalive\n\n"); err != nil {
				return nil
			}
			if reconcile == nil {
				continue
			}
			poll, cancel := context.WithTimeout(ctx, 5*time.Second)
			missed, err := reconcile(poll, sent)
			cancel()
			if ctx.Err() != nil {
				return nil
			}
			if err != nil {
				slog.WarnContext(ctx, "Could not reconcile spawner inbox", "error", err)
				continue
			}
			for _, ev := range missed {
				if !emit(ev) {
					return nil
				}
			}
		}
	}
}
