package feature_test

import (
	"encoding/json"
	"fmt"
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
