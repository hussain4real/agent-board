package livehub

import (
	"sync"
	"testing"
)

func TestRoutingAndSlowClientReconnect(t *testing.T) {
	h := New()
	filter := Filter{ThreadID: 3, IdentityIDs: []int64{5}}
	ch, stop := h.Subscribe(filter)
	defer stop()
	filter.IdentityIDs[0] = 9
	for _, e := range []Event{
		{Type: "inbox.updated", ChannelID: 1, ThreadID: 3, IdentityID: 9},
		{Type: "message.posted", ChannelID: 1, ThreadID: 4},
		{Type: "message.posted", ThreadID: 3},
	} {
		h.Publish(e)
	}
	if len(ch) != 0 {
		t.Fatal("unrelated event reached subscriber")
	}
	h.Publish(Event{Type: "inbox.updated", ChannelID: 1, IdentityID: 5})
	if len(ch) != 1 || (<-ch).IdentityID != 5 {
		t.Fatal("lost subscribed identity")
	}
	for range cap(ch) + 1 {
		h.Publish(Event{Type: "message.posted", ChannelID: 1, ThreadID: 3})
	}
	if len(h.subscribers) != 0 {
		t.Fatal("slow subscriber retained")
	}
	stop()
}

func TestConcurrentPublishUnsubscribe(t *testing.T) {
	h := New()
	var wg sync.WaitGroup
	for range 30 {
		ch, stop := h.Subscribe(Filter{ChannelID: 7})
		wg.Go(func() { h.Publish(Event{Type: "thread.updated", ChannelID: 7}) })
		wg.Go(func() {
			stop()
			stop()
			for range ch {
			}
		})
	}
	wg.Wait()
	if len(h.subscribers) != 0 {
		t.Fatal("subscriber leak")
	}
}
