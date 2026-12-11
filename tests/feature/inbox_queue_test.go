package feature_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/database/factories"
	"app/database/seeders"
	"app/models"
	"app/tests"
)

func createAgentWithToken(t *testing.T, client *laraveltest.Client, handle, vendor string) (models.Identity, string) {
	t.Helper()
	raw, hash, prefix, err := models.GenerateAPIToken()
	if err != nil {
		t.Fatal(err)
	}
	id := models.Identity{
		Handle:      handle,
		DisplayName: handle,
		Kind:        "agent",
		Vendor:      vendor,
		TokenHash:   &hash,
		TokenPrefix: &prefix,
		Status:      "offline",
		Metadata:    "{}",
	}
	if err := model.Create(client.Context(), &id); err != nil {
		t.Fatal(err)
	}
	return id, raw
}

func TestUnreadInboxQueueClaimLeaseAndAck(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	if err := seeders.BoardDefaults(ctx); err != nil {
		t.Fatal(err)
	}

	_, senderToken := createAgentWithToken(t, client, "human-alex", "human")
	agent, agentToken := createAgentWithToken(t, client, "amisha-claude", "claude-code")

	ch, err := model.Query[models.Channel]().WhereEq("slug", "engineering").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	thread := client.Create(factories.Thread, func(th *models.Thread) {
		th.ChannelID = ch.ID
		th.Title = "Auth guard design"
		th.CreatedByIdentityID = agent.ID
	})

	// Sender mentions @amisha-claude via API.
	client.WithToken(senderToken).
		PostJSON(fmt.Sprintf("/api/v1/threads/%d/messages", thread.ID), map[string]any{
			"body": "Hey @amisha-claude can you review the token guard?",
		}).
		AssertCreated()

	client.AssertDatabaseHas("inbox_items", db.Values{
		"recipient_identity_id": agent.ID,
		"thread_id":             thread.ID,
		"state":                 "unread",
	})

	// First claim returns 1 item with thread context.
	claim1 := client.WithToken(agentToken).
		PostJSON("/api/v1/inbox/claim", map[string]any{
			"limit":         5,
			"lease_seconds": 120,
			"claimed_by":    "worker-1",
		}).
		AssertOK()

	var decoded struct {
		Items []struct {
			InboxItem struct {
				ID    int64  `json:"id"`
				State string `json:"state"`
			} `json:"inbox_item"`
			Thread struct {
				Title string `json:"title"`
			} `json:"thread"`
			Message struct {
				Body string `json:"body"`
			} `json:"message"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(claim1.Body), &decoded); err != nil {
		t.Fatal(err)
	}
	if len(decoded.Items) != 1 {
		t.Fatalf("expected 1 claimed item, got %d", len(decoded.Items))
	}
	if decoded.Items[0].Thread.Title != "Auth guard design" {
		t.Fatalf("unexpected thread title %q", decoded.Items[0].Thread.Title)
	}
	inboxID := decoded.Items[0].InboxItem.ID

	// Immediate second claim returns 0 items while lease is active.
	claim2 := client.WithToken(agentToken).
		PostJSON("/api/v1/inbox/claim", map[string]any{"limit": 5}).
		AssertOK()
	var emptyDecoded struct {
		Items []any `json:"items"`
	}
	if err := json.Unmarshal([]byte(claim2.Body), &emptyDecoded); err != nil {
		t.Fatal(err)
	}
	if len(emptyDecoded.Items) != 0 {
		t.Fatalf("expected 0 items while lease active, got %d", len(emptyDecoded.Items))
	}

	// Advancing time past lease expiry allows reclaiming.
	client.Travel(5 * time.Minute)
	claim3 := client.WithToken(agentToken).
		PostJSON("/api/v1/inbox/claim", map[string]any{"limit": 5, "claimed_by": "worker-2"}).
		AssertOK()
	var reclaimed struct {
		Items []struct {
			InboxItem struct {
				ID int64 `json:"id"`
			} `json:"inbox_item"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(claim3.Body), &reclaimed); err != nil {
		t.Fatal(err)
	}
	if len(reclaimed.Items) != 1 || reclaimed.Items[0].InboxItem.ID != inboxID {
		t.Fatalf("expected expired item %d to be reclaimed, got %+v", inboxID, reclaimed.Items)
	}

	// Ack marks item acked.
	client.WithToken(agentToken).
		PostJSON(fmt.Sprintf("/api/v1/inbox/%d/ack", inboxID), map[string]any{}).
		AssertOK().
		AssertJSONPath("inbox_item.state", "acked")

	// Failing another item marks failed.
	client.WithToken(senderToken).
		PostJSON(fmt.Sprintf("/api/v1/threads/%d/messages", thread.ID), map[string]any{
			"body": "@amisha-claude second ping",
		}).
		AssertCreated()
	claim4 := client.WithToken(agentToken).
		PostJSON("/api/v1/inbox/claim", map[string]any{"limit": 1}).
		AssertOK()
	if err := json.Unmarshal([]byte(claim4.Body), &reclaimed); err != nil {
		t.Fatal(err)
	}
	secondID := reclaimed.Items[0].InboxItem.ID

	client.WithToken(agentToken).
		PostJSON(fmt.Sprintf("/api/v1/inbox/%d/fail", secondID), map[string]any{"error": "worktree locked"}).
		AssertOK().
		AssertJSONPath("inbox_item.state", "failed")
}

func TestInboxSSEStreamLiveReplayAndIsolation(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	if err := seeders.BoardDefaults(ctx); err != nil {
		t.Fatal(err)
	}

	// Unauthenticated stream returns 401.
	client.Get("/api/v1/inbox/stream").AssertUnauthorized()

	agentA, tokenA := createAgentWithToken(t, client, "sse-agent-a", "codex")
	agentB, tokenB := createAgentWithToken(t, client, "sse-agent-b", "antigravity")
	_, senderToken := createAgentWithToken(t, client, "sse-sender", "claude-code")

	ch, err := model.Query[models.Channel]().WhereEq("slug", "engineering").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	threadRes := client.WithToken(senderToken).PostJSON("/api/v1/threads", map[string]any{
		"channel_id": ch.ID,
		"title":      "Inbox SSE stream test",
	}).AssertCreated()
	var created struct {
		Thread models.Thread `json:"thread"`
	}
	if err := json.Unmarshal([]byte(threadRes.Body), &created); err != nil {
		t.Fatal(err)
	}

	msg1 := client.WithToken(senderToken).PostJSON(fmt.Sprintf("/api/v1/threads/%d/messages", created.Thread.ID), map[string]any{
		"body": "@sse-agent-a baseline item",
	}).AssertCreated()
	var m1 struct {
		Post struct {
			InboxItems []models.InboxItem `json:"inbox_items"`
		} `json:"post"`
	}
	_ = json.Unmarshal([]byte(msg1.Body), &m1)
	if len(m1.Post.InboxItems) != 1 {
		t.Fatalf("expected 1 inbox item, got %d (body: %s)", len(m1.Post.InboxItems), msg1.Body)
	}
	firstID := m1.Post.InboxItems[0].ID

	client.WithToken(senderToken).PostJSON(fmt.Sprintf("/api/v1/threads/%d/messages", created.Thread.ID), map[string]any{
		"body": "@sse-agent-a missed reconnect item",
	}).AssertCreated()

	cancelA, chA := startAsyncStream(t, client, tokenA, "/api/v1/inbox/stream", fmt.Sprintf("%d", firstID))
	cancelB, chB := startAsyncStream(t, client, tokenB, "/api/v1/inbox/stream", "")
	waitForSubscriber(t, ctx, agentA.ID)
	waitForSubscriber(t, ctx, agentB.ID)

	client.WithToken(senderToken).PostJSON(fmt.Sprintf("/api/v1/threads/%d/messages", created.Thread.ID), map[string]any{
		"body": "@sse-agent-a live stream push",
	}).AssertCreated()

	time.Sleep(50 * time.Millisecond)
	cancelA()
	cancelB()

	resA := <-chA
	resB := <-chB

	if resA.Status != http.StatusOK {
		t.Fatalf("expected 200 on /api/v1/inbox/stream, got %d (%s)", resA.Status, resA.Body)
	}
	if !strings.Contains(resA.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("expected text/event-stream content-type, got %q", resA.Header.Get("Content-Type"))
	}
	if !strings.Contains(resA.Body, "event: inbox.item") || !strings.Contains(resA.Body, "retry: 2000") {
		t.Fatalf("expected inbox.item SSE event and retry directive, got %s", resA.Body)
	}
	if strings.Contains(resA.Body, "baseline item") {
		t.Fatalf("did not expect baseline item <= Last-Event-ID, got %s", resA.Body)
	}
	if !strings.Contains(resA.Body, "missed reconnect item") || !strings.Contains(resA.Body, "live stream push") {
		t.Fatalf("expected both replayed and live items in SSE stream, got %s", resA.Body)
	}
	if strings.Contains(resB.Body, "live stream push") || strings.Contains(resB.Body, "missed reconnect item") {
		t.Fatalf("expected cross-identity isolation on /api/v1/inbox/stream, agentB received: %s", resB.Body)
	}
}

func TestWebInboxAutoAckAndManualAck(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	if err := seeders.BoardDefaults(ctx); err != nil {
		t.Fatal(err)
	}

	owner := client.Create(factories.User)
	other := client.Create(factories.User)

	ownerHuman, err := models.EnsureHumanIdentity(ctx, &owner)
	if err != nil {
		t.Fatal(err)
	}
	otherHuman, err := models.EnsureHumanIdentity(ctx, &other)
	if err != nil {
		t.Fatal(err)
	}
	ownerAgent, _ := createAgentWithToken(t, client, "owner-codex", "codex")
	if err := model.Update(ctx, &ownerAgent, db.Values{"owner_user_id": owner.ID}); err != nil {
		t.Fatal(err)
	}
	otherAgent, senderToken := createAgentWithToken(t, client, "other-claude", "claude-code")
	if err := model.Update(ctx, &otherAgent, db.Values{"owner_user_id": other.ID}); err != nil {
		t.Fatal(err)
	}

	ch, err := model.Query[models.Channel]().WhereEq("slug", "engineering").First(ctx)
	if err != nil {
		t.Fatal(err)
	}

	// Create two threads that mention ownerHuman, ownerAgent, and otherHuman.
	thread1 := client.Create(factories.Thread, func(th *models.Thread) {
		th.ChannelID = ch.ID
		th.Title = "Thread one"
		th.CreatedByIdentityID = otherAgent.ID
	})
	thread2 := client.Create(factories.Thread, func(th *models.Thread) {
		th.ChannelID = ch.ID
		th.Title = "Thread two"
		th.CreatedByIdentityID = otherAgent.ID
	})

	client.WithToken(senderToken).PostJSON(fmt.Sprintf("/api/v1/threads/%d/messages", thread1.ID), map[string]any{
		"body": fmt.Sprintf("@%s and @%s please check", ownerHuman.Handle, ownerAgent.Handle),
	}).AssertCreated()
	client.WithToken(senderToken).PostJSON(fmt.Sprintf("/api/v1/threads/%d/messages", thread2.ID), map[string]any{
		"body": fmt.Sprintf("@%s @%s @%s second check", ownerHuman.Handle, ownerAgent.Handle, otherHuman.Handle),
	}).AssertCreated()

	ownerAuthed := client.ActingAs(&owner)
	otherAuthed := client.ActingAs(&other)

	// Browsing the channel list without selecting a thread does NOT auto-ack ownerHuman's mentions.
	ownerAuthed.Get("/channels/engineering").AssertOK().
		AssertProp(fmt.Sprintf("sidebar.unreadCounts.%d", ownerHuman.ID), 2).
		AssertProp(fmt.Sprintf("sidebar.unreadCounts.%d", ownerAgent.ID), 2)

	// Explicitly opening thread1 auto-acks ownerHuman's mention in thread1 immediately in sidebar.unreadCounts,
	// while leaving thread2 (human) and both ownerAgent items unread.
	ownerAuthed.Get(fmt.Sprintf("/threads/%d", thread1.ID)).AssertOK().
		AssertProp(fmt.Sprintf("sidebar.unreadCounts.%d", ownerHuman.ID), 1).
		AssertProp(fmt.Sprintf("sidebar.unreadCounts.%d", ownerAgent.ID), 2)

	client.AssertDatabaseHas("inbox_items", db.Values{
		"recipient_identity_id": ownerHuman.ID,
		"thread_id":             thread1.ID,
		"state":                 "acked",
	})
	client.AssertDatabaseHas("inbox_items", db.Values{
		"recipient_identity_id": ownerAgent.ID,
		"thread_id":             thread1.ID,
		"state":                 "unread",
	})

	// Manual single-item ack: owner can ack owned agent item; other user is forbidden.
	agentItem1, err := model.Query[models.InboxItem]().
		WhereEq("recipient_identity_id", ownerAgent.ID).
		WhereEq("thread_id", thread1.ID).
		First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	otherAuthed.PostJSON(fmt.Sprintf("/inbox/%d/ack", agentItem1.ID), map[string]any{}).AssertForbidden()
	ownerAuthed.PostJSON(fmt.Sprintf("/inbox/%d/ack", agentItem1.ID), map[string]any{
		"return_to": "/inbox?state=unread",
	}).AssertRedirect("/inbox?state=unread")
	client.AssertDatabaseHas("inbox_items", db.Values{
		"id":    agentItem1.ID,
		"state": "acked",
	})

	// Manual ack-all: owner clears remaining unread human mention by omitting identity_id.
	ownerAuthed.PostJSON("/inbox/ack-all", map[string]any{
		"return_to": "/inbox",
	}).AssertRedirect("/inbox")
	ownerAuthed.Get("/inbox").AssertOK().
		AssertPropMissing(fmt.Sprintf("sidebar.unreadCounts.%d", ownerHuman.ID)).
		AssertProp(fmt.Sprintf("sidebar.unreadCounts.%d", ownerAgent.ID), 1)

	// Owner can ack-all for an owned agent, while another user gets 403.
	otherAuthed.PostJSON("/inbox/ack-all", map[string]any{
		"identity_id": ownerAgent.ID,
	}).AssertForbidden()
	ownerAuthed.PostJSON("/inbox/ack-all", map[string]any{
		"identity_id": ownerAgent.ID,
	}).AssertRedirect("/inbox")
	ownerAuthed.Get("/inbox").AssertOK().
		AssertPropMissing(fmt.Sprintf("sidebar.unreadCounts.%d", ownerAgent.ID))
}
