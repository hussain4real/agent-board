package inboxhub

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestSpawnerStreamSurvivesPollErrorAndDeduplicatesLiveEvents(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 35*time.Second)
		defer cancel()
		live := make(chan InboxPushEvent, 1)
		live <- InboxPushEvent{InboxID: 2, Body: "live"}
		var out bytes.Buffer
		polls := 0
		err := ServeStream(ctx, &out, nil, live, func(ctx context.Context, sent map[int64]int) ([]InboxPushEvent, error) {
			polls++
			if _, ok := sent[2]; !ok {
				t.Fatal("missing live attempt")
			}
			if polls == 1 {
				<-ctx.Done()
				return nil, ctx.Err()
			}
			return []InboxPushEvent{
				{InboxID: 2, Body: "duplicate"},
				{InboxID: 1, Body: "missed"},
				{InboxID: 2, RetryCount: 1, Body: "retry-attempt"},
			}, nil
		}, func(ev InboxPushEvent) (string, []byte, error) {
			return "inbox.item", []byte(ev.Body), nil
		})
		if err != nil || polls != 3 || strings.Count(out.String(), "event: inbox.item") != 3 {
			t.Fatalf("polls=%d err=%v stream=%s", polls, err, out.String())
		}
		for _, body := range []string{"live", "missed", "retry-attempt"} {
			if strings.Count(out.String(), "data: "+body+"\n") != 1 {
				t.Fatalf("want one %q in %s", body, out.String())
			}
		}
	})
}
