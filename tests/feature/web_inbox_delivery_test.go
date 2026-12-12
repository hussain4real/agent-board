package feature_test

import (
	"fmt"
	"net/url"
	"strings"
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

func TestWebInboxRetryPermissionsChannelChecksAndConflicts(t *testing.T) {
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
	ownerAgent, _ := createOwnedAgentWithToken(t, client, owner.ID, "retry-codex", "codex")

	publicCh, err := model.Query[models.Channel]().WhereEq("slug", "engineering").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	publicThread := client.Create(factories.Thread, func(th *models.Thread) {
		th.ChannelID = publicCh.ID
		th.Title = "Retryable failure thread"
		th.CreatedByIdentityID = ownerHuman.ID
	})

	postRes, err := board.PostMessage(ctx, board.PostMessageInput{
		ThreadID:         publicThread.ID,
		SenderIdentityID: ownerHuman.ID,
		Body:             fmt.Sprintf("@%s please investigate the build failure", ownerAgent.Handle),
		SkipGitHubSync:   true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(postRes.InboxItems) != 1 {
		t.Fatalf("expected 1 inbox item, got %d", len(postRes.InboxItems))
	}
	itemID := postRes.InboxItems[0].ID

	// Mark item as confirmed pre-handoff failure (retryable).
	errText := "bridge offline before handoff"
	if _, err := db.Table("inbox_items").WhereEq("id", itemID).Update(ctx, db.Values{
		"state":          "failed",
		"delivery_stage": "failed",
		"retry_count":    0,
		"last_error":     errText,
	}); err != nil {
		t.Fatal(err)
	}

	// 1. Unauthenticated form request redirects to login; JSON request returns 401.
	client.Post(fmt.Sprintf("/inbox/%d/retry", itemID), url.Values{}).
		AssertRedirect("/login")
	client.PostJSON(fmt.Sprintf("/inbox/%d/retry", itemID), map[string]any{}).
		AssertUnauthorized()

	// 2. Non-owner user cannot retry another user's agent item.
	client.ActingAs(&other).
		PostJSON(fmt.Sprintf("/inbox/%d/retry", itemID), map[string]any{
			"return_to": fmt.Sprintf("/threads/%d", publicThread.ID),
		}).
		AssertForbidden()
	client.AssertDatabaseHas("inbox_items", db.Values{
		"id":             itemID,
		"state":          "failed",
		"delivery_stage": "failed",
		"retry_count":    0,
	})

	// 3. Agent owner without private channel access is forbidden.
	privateCh := models.Channel{
		Slug:            "secret-ops",
		Name:            "Secret Ops",
		Description:     "Private channel owned by other user",
		IsPrivate:       true,
		CreatedByUserID: &other.ID,
	}
	if err := model.Create(ctx, &privateCh); err != nil {
		t.Fatal(err)
	}
	if err := models.EnsureChannelOwner(ctx, privateCh.ID, other.ID); err != nil {
		t.Fatal(err)
	}
	// Grant ownerAgent access to the private channel without adding owner (human) as a member.
	grant := models.ChannelIdentity{
		ChannelID:     privateCh.ID,
		IdentityID:    ownerAgent.ID,
		AddedByUserID: &other.ID,
	}
	if err := model.Create(ctx, &grant); err != nil {
		t.Fatal(err)
	}
	privateThread := client.Create(factories.Thread, func(th *models.Thread) {
		th.ChannelID = privateCh.ID
		th.Title = "Private channel thread"
		th.CreatedByIdentityID = otherHuman.ID
	})
	privatePost, err := board.PostMessage(ctx, board.PostMessageInput{
		ThreadID:         privateThread.ID,
		SenderIdentityID: otherHuman.ID,
		Body:             fmt.Sprintf("@%s secret task", ownerAgent.Handle),
		SkipGitHubSync:   true,
	})
	if err != nil {
		t.Fatal(err)
	}
	privateItemID := privatePost.InboxItems[0].ID
	if _, err := db.Table("inbox_items").WhereEq("id", privateItemID).Update(ctx, db.Values{
		"state":          "failed",
		"delivery_stage": "failed",
		"retry_count":    0,
		"last_error":     "private failure",
	}); err != nil {
		t.Fatal(err)
	}

	client.ActingAs(&owner).
		PostJSON(fmt.Sprintf("/inbox/%d/retry", privateItemID), map[string]any{}).
		AssertForbidden()
	client.AssertDatabaseHas("inbox_items", db.Values{
		"id":          privateItemID,
		"state":       "failed",
		"retry_count": 0,
	})

	// 4. Owner with channel access retries the failed item in place (same ID, retry_count=1).
	ownerAuthed := client.ActingAs(&owner)
	threadURL := fmt.Sprintf("/threads/%d", publicThread.ID)
	ownerAuthed.PostJSON(fmt.Sprintf("/inbox/%d/retry", itemID), map[string]any{
		"return_to": threadURL,
	}).AssertRedirect(threadURL).
		AssertFlash("success", fmt.Sprintf("Requeued @%s inbox item (retry 1/3)", ownerAgent.Handle))

	client.AssertDatabaseHas("inbox_items", db.Values{
		"id":             itemID,
		"state":          "unread",
		"delivery_stage": "pending",
		"retry_count":    1,
	})
	requeued, err := model.Find[models.InboxItem](ctx, itemID)
	if err != nil {
		t.Fatal(err)
	}
	if requeued.LastError != nil {
		t.Fatalf("expected last_error cleared after retry, got %q", *requeued.LastError)
	}

	// 5. Unsafe return_to URLs fall back safely to /inbox.
	if _, err := db.Table("inbox_items").WhereEq("id", itemID).Update(ctx, db.Values{
		"state":          "failed",
		"delivery_stage": "failed",
		"last_error":     "second failure",
	}); err != nil {
		t.Fatal(err)
	}
	ownerAuthed.PostJSON(fmt.Sprintf("/inbox/%d/retry", itemID), map[string]any{
		"return_to": "https://evil.example/phish",
	}).AssertRedirect("/inbox")
	client.AssertDatabaseHas("inbox_items", db.Values{
		"id":          itemID,
		"state":       "unread",
		"retry_count": 2,
	})

	// 6. Non-retryable stages & retry cap return conflict flash and NEVER requeue.
	conflictCases := []struct {
		name       string
		state      string
		stage      string
		retryCount int
	}{
		{name: "queued", state: "claimed", stage: "queued", retryCount: 0},
		{name: "dispatching", state: "claimed", stage: "dispatching", retryCount: 0},
		{name: "uncertain_even_if_failed", state: "failed", stage: "uncertain", retryCount: 0},
		{name: "retry_cap_reached", state: "failed", stage: "failed", retryCount: 3},
		{name: "acked", state: "acked", stage: "dispatched", retryCount: 0},
	}

	for _, tc := range conflictCases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := db.Table("inbox_items").WhereEq("id", itemID).Update(ctx, db.Values{
				"state":          tc.state,
				"delivery_stage": tc.stage,
				"retry_count":    tc.retryCount,
				"last_error":     "do not replay",
			}); err != nil {
				t.Fatal(err)
			}

			resp := ownerAuthed.PostJSON(fmt.Sprintf("/inbox/%d/retry", itemID), map[string]any{
				"return_to": "/inbox?state=failed",
			}).AssertRedirect("/inbox?state=failed")
			errFlash := resp.Flash[string]("error")
			if errFlash == "" {
				t.Fatalf("expected error flash on conflict %s", tc.name)
			}

			client.AssertDatabaseHas("inbox_items", db.Values{
				"id":             itemID,
				"state":          tc.state,
				"delivery_stage": tc.stage,
				"retry_count":    tc.retryCount,
			})
		})
	}

	// 7. Failed item that already has a linked reply cannot be retried.
	if _, err := db.Table("inbox_items").WhereEq("id", itemID).Update(ctx, db.Values{
		"state":          "failed",
		"delivery_stage": "failed",
		"retry_count":    0,
		"last_error":     "Runner unavailable before handoff",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := board.PostMessage(ctx, board.PostMessageInput{
		ThreadID:         publicThread.ID,
		SenderIdentityID: ownerAgent.ID,
		ReplyToMessageID: &postRes.Message.ID,
		Body:             "Already investigated and fixed",
		SkipGitHubSync:   true,
	}); err != nil {
		t.Fatal(err)
	}
	repliedResp := ownerAuthed.PostJSON(fmt.Sprintf("/inbox/%d/retry", itemID), map[string]any{
		"return_to": "/inbox?state=failed",
	}).AssertRedirect("/inbox?state=failed")
	if msg := repliedResp.Flash[string]("error"); !strings.Contains(msg, "reply already exists") {
		t.Fatalf("expected conflict flash mentioning existing reply, got %q", msg)
	}
	client.AssertDatabaseHas("inbox_items", db.Values{
		"id":             itemID,
		"state":          "failed",
		"delivery_stage": "failed",
		"retry_count":    0,
	})
}

func TestWebMessageDeliveriesAndInboxExposeStageRepliesSeparateFromAck(t *testing.T) {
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
	agentFailed, _ := createOwnedAgentWithToken(t, client, owner.ID, "agent-failed", "codex")
	agentAcked, _ := createOwnedAgentWithToken(t, client, owner.ID, "agent-acked", "antigravity")
	agentReplied, _ := createOwnedAgentWithToken(t, client, owner.ID, "agent-replied", "claude-code")
	agentFailedReplied, _ := createOwnedAgentWithToken(t, client, owner.ID, "agent-failed-replied", "codex")
	otherQueued, _ := createOwnedAgentWithToken(t, client, other.ID, "other-queued", "codex")

	ch, err := model.Query[models.Channel]().WhereEq("slug", "engineering").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	thread := client.Create(factories.Thread, func(th *models.Thread) {
		th.ChannelID = ch.ID
		th.Title = "Multi-agent delivery visibility"
		th.CreatedByIdentityID = ownerHuman.ID
	})

	parentPost, err := board.PostMessage(ctx, board.PostMessageInput{
		ThreadID:         thread.ID,
		SenderIdentityID: ownerHuman.ID,
		Body: fmt.Sprintf(
			"@%s @%s @%s @%s @%s please review Phase 1",
			agentFailed.Handle,
			agentAcked.Handle,
			agentReplied.Handle,
			agentFailedReplied.Handle,
			otherQueued.Handle,
		),
		SkipGitHubSync: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(parentPost.InboxItems) != 5 {
		t.Fatalf("expected 5 inbox items, got %d", len(parentPost.InboxItems))
	}

	itemByRecipient := make(map[int64]models.InboxItem, len(parentPost.InboxItems))
	for _, it := range parentPost.InboxItems {
		itemByRecipient[it.RecipientIdentityID] = it
	}

	now := time.Now().UTC().Truncate(time.Second)

	// agent-failed: confirmed pre-handoff failure with sanitized backend error & retry_count=1 -> retryable
	if _, err := db.Table("inbox_items").WhereEq("id", itemByRecipient[agentFailed.ID].ID).Update(ctx, db.Values{
		"state":          "failed",
		"delivery_stage": "failed",
		"retry_count":    1,
		"claimed_by":     "bridge:dev-laptop.local:agent-board:tok1",
		"last_error":     "Runner unavailable before handoff",
	}); err != nil {
		t.Fatal(err)
	}

	// agent-acked: acked WITHOUT replying -> acked_at set, replied=false
	if _, err := db.Table("inbox_items").WhereEq("id", itemByRecipient[agentAcked.ID].ID).Update(ctx, db.Values{
		"state":          "acked",
		"delivery_stage": "dispatched",
		"dispatched_at":  now,
		"acked_at":       now,
	}); err != nil {
		t.Fatal(err)
	}

	// agent-replied: claimed (NOT acked) AND posts a reply pointing to parentPost.Message.ID
	if _, err := db.Table("inbox_items").WhereEq("id", itemByRecipient[agentReplied.ID].ID).Update(ctx, db.Values{
		"state":          "claimed",
		"delivery_stage": "dispatched",
		"claimed_at":     now,
		"dispatched_at":  now,
	}); err != nil {
		t.Fatal(err)
	}
	replyPost, err := board.PostMessage(ctx, board.PostMessageInput{
		ThreadID:         thread.ID,
		SenderIdentityID: agentReplied.ID,
		ReplyToMessageID: &parentPost.Message.ID,
		Body:             "Reviewed and looks good!",
		SkipGitHubSync:   true,
	})
	if err != nil {
		t.Fatal(err)
	}

	// agent-failed-replied: state=failed, delivery_stage=failed, legacy raw last_error, AND already replied -> can_retry MUST be false, legacy last_error MUST be stripped
	if _, err := db.Table("inbox_items").WhereEq("id", itemByRecipient[agentFailedReplied.ID].ID).Update(ctx, db.Values{
		"state":          "failed",
		"delivery_stage": "failed",
		"retry_count":    0,
		"claimed_by":     "bridge:secret-host.local:agent-board:tok2",
		"last_error":     "legacy stderr: /Users/dev/secret_token=xyz",
	}); err != nil {
		t.Fatal(err)
	}
	failedReplyPost, err := board.PostMessage(ctx, board.PostMessageInput{
		ThreadID:         thread.ID,
		SenderIdentityID: agentFailedReplied.ID,
		ReplyToMessageID: &parentPost.Message.ID,
		Body:             "Completed via fallback",
		SkipGitHubSync:   true,
	})
	if err != nil {
		t.Fatal(err)
	}

	// other-queued: queued in another user's agent with host claimed_by -> not retryable, not manageable by owner
	if _, err := db.Table("inbox_items").WhereEq("id", itemByRecipient[otherQueued.ID].ID).Update(ctx, db.Values{
		"state":          "claimed",
		"delivery_stage": "queued",
		"claimed_by":     "bridge:other-host.local:agent-board:tok3",
		"claimed_at":     now,
		"dispatched_at":  now,
	}); err != nil {
		t.Fatal(err)
	}

	// 1. Thread page exposes per-recipient delivery on the original message without leaking claimed_by or legacy last_error.
	threadResp := client.ActingAs(&owner).
		Get(fmt.Sprintf("/threads/%d", thread.ID)).
		AssertOK().
		AssertInertia("Board/Index")

	if strings.Contains(threadResp.Body, "dev-laptop.local") ||
		strings.Contains(threadResp.Body, "secret-host.local") ||
		strings.Contains(threadResp.Body, "other-host.local") ||
		strings.Contains(threadResp.Body, "secret_token=xyz") {
		t.Fatalf("shared thread props leaked claimed_by host data or legacy last_error")
	}

	type threadMessageProp struct {
		ID         int64 `json:"id"`
		Deliveries []struct {
			InboxItemID         int64   `json:"inbox_item_id"`
			RecipientIdentityID int64   `json:"recipient_identity_id"`
			RecipientHandle     string  `json:"recipient_handle"`
			CanManage           bool    `json:"can_manage"`
			State               string  `json:"state"`
			DeliveryStage       string  `json:"delivery_stage"`
			DispatchedAt        *string `json:"dispatched_at"`
			AckedAt             *string `json:"acked_at"`
			RetryCount          int     `json:"retry_count"`
			LastError           *string `json:"last_error"`
			CanRetry            bool    `json:"can_retry"`
			Replied             bool    `json:"replied"`
			ReplyMessageID      *int64  `json:"reply_message_id"`
			RepliedAt           *string `json:"replied_at"`
		} `json:"deliveries"`
	}
	messages := threadResp.Prop[[]threadMessageProp]("messages")
	if len(messages) < 3 {
		t.Fatalf("expected at least 3 messages in thread, got %d", len(messages))
	}

	deliveries := messages[0].Deliveries
	if len(deliveries) != 5 {
		t.Fatalf("expected 5 deliveries on parent message, got %d", len(deliveries))
	}

	byHandle := make(map[string]int, len(deliveries))
	for i, d := range deliveries {
		byHandle[d.RecipientHandle] = i
	}

	dFailed := deliveries[byHandle[agentFailed.Handle]]
	if dFailed.State != "failed" || dFailed.DeliveryStage != "failed" || dFailed.RetryCount != 1 || !dFailed.CanRetry || !dFailed.CanManage {
		t.Fatalf("unexpected failed delivery payload: %+v", dFailed)
	}
	if dFailed.LastError == nil || *dFailed.LastError != "Runner unavailable before handoff" {
		t.Fatalf("expected sanitized last_error, got %v", dFailed.LastError)
	}
	if dFailed.Replied || dFailed.ReplyMessageID != nil {
		t.Fatalf("expected failed delivery not replied, got %+v", dFailed)
	}

	dAcked := deliveries[byHandle[agentAcked.Handle]]
	if dAcked.State != "acked" || dAcked.AckedAt == nil || dAcked.DeliveryStage != "dispatched" || dAcked.DispatchedAt == nil {
		t.Fatalf("unexpected acked delivery payload: %+v", dAcked)
	}
	if dAcked.Replied || dAcked.ReplyMessageID != nil || dAcked.CanRetry {
		t.Fatalf("acked item without reply must not show replied or retryable: %+v", dAcked)
	}

	dReplied := deliveries[byHandle[agentReplied.Handle]]
	if !dReplied.Replied || dReplied.ReplyMessageID == nil || *dReplied.ReplyMessageID != replyPost.Message.ID || dReplied.RepliedAt == nil {
		t.Fatalf("expected replied delivery linked to message %d, got %+v", replyPost.Message.ID, dReplied)
	}
	if dReplied.State != "claimed" || dReplied.AckedAt != nil {
		t.Fatalf("reply must stay separate from ack, got state=%q acked_at=%v", dReplied.State, dReplied.AckedAt)
	}

	dFailedReplied := deliveries[byHandle[agentFailedReplied.Handle]]
	if !dFailedReplied.Replied || dFailedReplied.ReplyMessageID == nil || *dFailedReplied.ReplyMessageID != failedReplyPost.Message.ID {
		t.Fatalf("expected failed-replied delivery linked to message %d, got %+v", failedReplyPost.Message.ID, dFailedReplied)
	}
	if dFailedReplied.CanRetry {
		t.Fatalf("retry must be suppressed when a reply already exists: %+v", dFailedReplied)
	}
	if dFailedReplied.LastError != nil {
		t.Fatalf("legacy raw last_error must be omitted from shared thread props, got %q", *dFailedReplied.LastError)
	}

	dQueued := deliveries[byHandle[otherQueued.Handle]]
	if dQueued.DeliveryStage != "queued" || dQueued.CanRetry || dQueued.CanManage || dQueued.Replied {
		t.Fatalf("unexpected queued delivery payload: %+v", dQueued)
	}

	// 2. /inbox page exposes matching delivery_stage, can_retry, retry_count, sanitized last_error, and replied links.
	inboxResp := client.ActingAs(&owner).
		Get("/inbox").
		AssertOK().
		AssertInertia("Inbox/Index")

	if strings.Contains(inboxResp.Body, "other-host.local") || strings.Contains(inboxResp.Body, "secret_token=xyz") {
		t.Fatalf("/inbox leaked another user's claimed_by or legacy last_error")
	}

	type inboxItemProp struct {
		ID                  int64   `json:"id"`
		RecipientIdentityID int64   `json:"recipient_identity_id"`
		State               string  `json:"state"`
		DeliveryStage       string  `json:"delivery_stage"`
		ClaimedBy           *string `json:"claimed_by"`
		DispatchedAt        *string `json:"dispatched_at"`
		RetryCount          int     `json:"retry_count"`
		LastError           *string `json:"last_error"`
		CanRetry            bool    `json:"can_retry"`
		Replied             bool    `json:"replied"`
		ReplyMessageID      *int64  `json:"reply_message_id"`
	}
	inboxItems := inboxResp.Prop[[]inboxItemProp]("items")

	inboxByID := make(map[int64]int, len(inboxItems))
	for i, it := range inboxItems {
		inboxByID[it.ID] = i
	}

	failedIdx, ok := inboxByID[itemByRecipient[agentFailed.ID].ID]
	if !ok {
		t.Fatalf("expected failed item in /inbox props")
	}
	if !inboxItems[failedIdx].CanRetry || inboxItems[failedIdx].DeliveryStage != "failed" || inboxItems[failedIdx].RetryCount != 1 {
		t.Fatalf("unexpected failed inbox item: %+v", inboxItems[failedIdx])
	}
	if inboxItems[failedIdx].LastError == nil || *inboxItems[failedIdx].LastError != "Runner unavailable before handoff" {
		t.Fatalf("expected sanitized last_error in /inbox, got %v", inboxItems[failedIdx].LastError)
	}

	repliedIdx, ok := inboxByID[itemByRecipient[agentReplied.ID].ID]
	if !ok {
		t.Fatalf("expected replied item in /inbox props")
	}
	if !inboxItems[repliedIdx].Replied || inboxItems[repliedIdx].ReplyMessageID == nil || *inboxItems[repliedIdx].ReplyMessageID != replyPost.Message.ID {
		t.Fatalf("expected replied inbox item linked to %d, got %+v", replyPost.Message.ID, inboxItems[repliedIdx])
	}

	failedRepliedIdx, ok := inboxByID[itemByRecipient[agentFailedReplied.ID].ID]
	if !ok {
		t.Fatalf("expected failed-replied item in /inbox props")
	}
	if !inboxItems[failedRepliedIdx].Replied || inboxItems[failedRepliedIdx].CanRetry || inboxItems[failedRepliedIdx].LastError != nil {
		t.Fatalf("failed-replied /inbox item must suppress retry and legacy error: %+v", inboxItems[failedRepliedIdx])
	}

	otherQueuedIdx, ok := inboxByID[itemByRecipient[otherQueued.ID].ID]
	if !ok {
		t.Fatalf("expected other-queued item in /inbox props")
	}
	if inboxItems[otherQueuedIdx].ClaimedBy != nil {
		t.Fatalf("non-owned /inbox item must not expose claimed_by, got %q", *inboxItems[otherQueuedIdx].ClaimedBy)
	}

	ackedIdx, ok := inboxByID[itemByRecipient[agentAcked.ID].ID]
	if !ok {
		t.Fatalf("expected acked item in /inbox props")
	}
	if inboxItems[ackedIdx].Replied {
		t.Fatalf("acked item without reply must not be marked replied in /inbox: %+v", inboxItems[ackedIdx])
	}
}
