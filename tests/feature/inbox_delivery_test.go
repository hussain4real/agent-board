package feature_test

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/database/factories"
	"app/database/seeders"
	"app/models"
	"app/services/board"
	"app/tests"
)

func TestInboxReconnectWithFullRetryPage(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	if err := seeders.BoardDefaults(ctx); err != nil {
		t.Fatal(err)
	}
	sender, _ := createAgentWithToken(t, client, "replay-sender", "codex")
	agent, _ := createAgentWithToken(t, client, "replay-worker", "codex")
	channel, err := model.Query[models.Channel]().WhereEq("slug", "engineering").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	thread := client.Create(factories.Thread, func(thread *models.Thread) {
		thread.ChannelID = channel.ID
		thread.CreatedByIdentityID = sender.ID
	})
	post := func() models.InboxItem {
		t.Helper()
		result, err := board.PostMessage(ctx, board.PostMessageInput{
			ThreadID: thread.ID, SenderIdentityID: sender.ID, Body: "@replay-worker catch up",
		})
		if err != nil || len(result.InboxItems) != 1 {
			t.Fatalf("expected one inbox item: %v", err)
		}
		return result.InboxItems[0]
	}
	var cursor int64
	for range 50 {
		item := post()
		if err := model.Update(ctx, &item, db.Values{"retry_count": 1}); err != nil {
			t.Fatal(err)
		}
		cursor = item.ID
	}
	fresh := post()
	poll := board.SpawnerReconciler(&agent, cursor, nil)
	seen := make(map[int64]int)
	page, err := poll(ctx, seen)
	if err != nil || len(page) != 50 {
		t.Fatalf("expected full retry page: %d %v", len(page), err)
	}
	for _, ev := range page {
		seen[ev.InboxID] = ev.RetryCount
	}
	page, err = poll(ctx, seen)
	if err != nil || len(page) != 1 || page[0].InboxID != fresh.ID {
		t.Fatalf("fresh item starved behind retries: %+v %v", page, err)
	}
	delete(seen, cursor)
	page, err = poll(ctx, seen)
	if err != nil || len(page) != 1 || page[0].InboxID != cursor {
		t.Fatalf("scan failed to wrap: %+v %v", page, err)
	}
	events, err := board.ListUnreadPushEventsAfter(ctx, &agent, cursor)
	if err != nil || len(events) != 51 || events[0].RetryCount != 1 || events[50].InboxID != fresh.ID {
		t.Fatalf("expected 50 retries followed by the new item, got %d events (%v)", len(events), err)
	}
}

func TestInboxDeliveryRecovery(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	if err := seeders.BoardDefaults(ctx); err != nil {
		t.Fatal(err)
	}
	sender, senderToken := createAgentWithToken(t, client, "delivery-sender", "codex")
	agent, token := createAgentWithToken(t, client, "delivery-worker", "codex")
	channel, err := model.Query[models.Channel]().WhereEq("slug", "engineering").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	thread := client.Create(factories.Thread, func(thread *models.Thread) {
		thread.ChannelID = channel.ID
		thread.CreatedByIdentityID = sender.ID
	})
	for range 2 {
		client.WithToken(senderToken).PostJSON(fmt.Sprintf("/api/v1/threads/%d/messages", thread.ID), map[string]any{
			"body": "@delivery-worker please review",
		}).AssertCreated()
	}
	items, err := model.Query[models.InboxItem]().WhereEq("recipient_identity_id", agent.ID).OrderBy("id").Get(ctx)
	if err != nil || len(items) != 2 {
		t.Fatalf("expected two notifications: %v", err)
	}
	path := fmt.Sprintf("/api/v1/inbox/%d", items[0].ID)
	claim := func(worker string) {
		client.WithToken(token).PostJSON(path+"/claim", map[string]any{"claimed_by": worker, "lease_seconds": 10}).
			AssertOK().AssertJSONPath("item.inbox_item.delivery_stage", "claimed")
	}
	report := func(worker, stage string, status int) {
		client.WithToken(token).PostJSON(path+"/delivery", map[string]any{
			"claimed_by": worker, "stage": stage, "error": "secret runner output",
		}).AssertStatus(status)
	}
	claim("first")
	report("first", "dispatching", http.StatusOK)
	report("first", "failed", http.StatusOK)
	client.AssertDatabaseHas("inbox_items", db.Values{"id": items[0].ID, "state": "failed", "delivery_stage": "failed", "last_error": "Runner unavailable before handoff"})
	client.WithToken(senderToken).PostJSON(path+"/retry", map[string]any{}).AssertNotFound()
	client.WithToken(token).PostJSON(path+"/retry", map[string]any{}).AssertOK().AssertJSONPath("inbox_item.state", "unread")
	client.WithToken(token).PostJSON(path+"/retry", map[string]any{}).AssertStatus(http.StatusConflict)
	replay, err := board.ListUnreadPushEventsAfter(ctx, &agent, items[1].ID)
	if err != nil || len(replay) != 1 || replay[0].InboxID != items[0].ID {
		t.Fatalf("retry missing on reconnect: %+v, %v", replay, err)
	}
	claim("second")
	report("first", "failed", http.StatusConflict)
	client.WithToken(token).PostJSON(path+"/renew", map[string]any{"claimed_by": "first", "lease_seconds": 30}).AssertStatus(http.StatusConflict)
	report("second", "dispatching", http.StatusOK)
	report("second", "queued", http.StatusOK)
	report("second", "failed", http.StatusConflict)
	client.Travel(time.Minute)
	client.WithToken(token).PostJSON(path+"/claim", map[string]any{}).AssertStatus(http.StatusConflict)
	client.WithToken(token).PostJSON(path+"/retry", map[string]any{}).AssertStatus(http.StatusConflict)
	client.WithToken(token).PostJSON(fmt.Sprintf("/api/v1/threads/%d/messages", thread.ID), map[string]any{
		"body": "Review complete", "reply_to_message_id": items[0].MessageID,
	}).AssertCreated()
	client.WithToken(token).PostJSON(path+"/ack", map[string]any{}).AssertOK()
	replies, err := model.Query[models.Message]().WhereEq("reply_to_message_id", items[0].MessageID).WhereEq("sender_identity_id", agent.ID).Count(ctx)
	if err != nil || replies != 1 {
		t.Fatalf("expected one linked reply: count=%d, error=%v", replies, err)
	}
	client.AssertDatabaseHas("inbox_items", db.Values{"id": items[0].ID, "delivery_stage": "queued", "retry_count": 1, "state": "acked"})
	client.AssertDatabaseHas("inbox_items", db.Values{"id": items[1].ID, "state": "unread"})

	path = fmt.Sprintf("/api/v1/inbox/%d", items[1].ID)
	for attempt := range 4 {
		claim("third")
		report("third", "dispatching", http.StatusOK)
		report("third", "failed", http.StatusOK)
		switch attempt {
		case 0, 1:
			client.WithToken(token).PostJSON(path+"/retry", map[string]any{"claimed_by": "third"}).AssertOK()
		case 2:
			client.WithToken(token).PostJSON(path+"/retry", map[string]any{"claimed_by": "third"}).AssertStatus(http.StatusConflict)
			client.WithToken(token).PostJSON(path+"/retry", map[string]any{}).AssertOK()
		}
	}
	client.WithToken(token).PostJSON(path+"/retry", map[string]any{}).AssertStatus(http.StatusConflict)

	late, err := board.PostMessage(ctx, board.PostMessageInput{ThreadID: thread.ID, SenderIdentityID: sender.ID, Body: "@delivery-worker late report"})
	if err != nil || len(late.InboxItems) != 1 {
		t.Fatalf("expected one item: %v", err)
	}
	lateID := late.InboxItems[0].ID
	path = fmt.Sprintf("/api/v1/inbox/%d", lateID)
	claim("late")
	report("late", "dispatching", http.StatusOK)
	client.WithToken(token).PostJSON(path+"/ack", map[string]any{}).AssertOK()
	report("late", "uncertain", http.StatusConflict)
	client.AssertDatabaseHas("inbox_items", db.Values{"id": lateID, "state": "acked", "delivery_stage": "dispatching", "last_error": nil})
	report("late", "dispatched", http.StatusOK)

	processing, err := board.PostMessage(ctx, board.PostMessageInput{ThreadID: thread.ID, SenderIdentityID: sender.ID, Body: "@delivery-worker processing error"})
	if err != nil || len(processing.InboxItems) != 1 {
		t.Fatalf("expected one item: %v", err)
	}
	path = fmt.Sprintf("/api/v1/inbox/%d", processing.InboxItems[0].ID)
	claim("processor")
	client.WithToken(token).PostJSON(path+"/fail", map[string]any{"error": "timeout"}).AssertOK().
		AssertJSONPath("inbox_item.state", "failed").
		AssertJSONPath("inbox_item.delivery_stage", "uncertain")
	client.AssertDatabaseHas("inbox_items", db.Values{"id": processing.InboxItems[0].ID, "delivery_stage": "uncertain"})
	client.WithToken(token).PostJSON(path+"/retry", map[string]any{}).AssertStatus(http.StatusConflict)

	for _, stage := range []string{"uncertain", "failed"} {
		result, err := board.PostMessage(ctx, board.PostMessageInput{ThreadID: thread.ID, SenderIdentityID: sender.ID, Body: "@delivery-worker review"})
		if err != nil || len(result.InboxItems) != 1 {
			t.Fatalf("expected one item: %v", err)
		}
		item := result.InboxItems[0]
		path = fmt.Sprintf("/api/v1/inbox/%d", item.ID)
		claim("current")
		report("current", "dispatching", http.StatusOK)
		report("current", stage, http.StatusOK)
		if stage == "failed" {
			client.WithToken(token).PostJSON(fmt.Sprintf("/api/v1/threads/%d/messages", thread.ID), map[string]any{
				"body": "already handled", "reply_to_message_id": item.MessageID,
			}).AssertCreated()
		}
		client.Travel(time.Minute)
		client.WithToken(token).PostJSON(path+"/retry", map[string]any{}).AssertStatus(http.StatusConflict)
		client.WithToken(token).PostJSON(path+"/claim", map[string]any{}).AssertStatus(http.StatusConflict)
	}
}
