package feature_test

import (
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/database/factories"
	"app/database/seeders"
	"app/models"
	"app/services"
	"app/services/board"
	"app/services/inboxhub"
	"app/tests"
)

func TestWebInboxNudgePermissionsValidationAndConflicts(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	if err := seeders.BoardDefaults(ctx); err != nil {
		t.Fatal(err)
	}

	owner := client.Create(factories.User)
	teammate := client.Create(factories.User)
	outsider := client.Create(factories.User)

	ownerHuman, err := models.EnsureHumanIdentity(ctx, &owner)
	if err != nil {
		t.Fatal(err)
	}
	teammateHuman, err := models.EnsureHumanIdentity(ctx, &teammate)
	if err != nil {
		t.Fatal(err)
	}

	agentCodex, _ := createOwnedAgentWithToken(t, client, owner.ID, "nudge-codex", "codex")
	agentAgy, _ := createOwnedAgentWithToken(t, client, owner.ID, "nudge-agy", "antigravity")
	archivedAgent, _ := createOwnedAgentWithToken(t, client, owner.ID, "nudge-archived", "claude-code")

	publicCh, err := model.Query[models.Channel]().WhereEq("slug", "engineering").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	thread := client.Create(factories.Thread, func(th *models.Thread) {
		th.ChannelID = publicCh.ID
		th.Title = "Phase 2 targeted nudge test"
		th.CreatedByIdentityID = ownerHuman.ID
	})

	postRes, err := board.PostMessage(ctx, board.PostMessageInput{
		ThreadID:         thread.ID,
		SenderIdentityID: ownerHuman.ID,
		Body:             fmt.Sprintf("@%s @%s @%s @%s please review", agentCodex.Handle, agentAgy.Handle, archivedAgent.Handle, teammateHuman.Handle),
		SkipGitHubSync:   true,
	})
	if err != nil {
		t.Fatal(err)
	}

	itemByRecipient := make(map[int64]models.InboxItem, len(postRes.InboxItems))
	for _, it := range postRes.InboxItems {
		itemByRecipient[it.RecipientIdentityID] = it
	}
	codexItem := itemByRecipient[agentCodex.ID]
	agyItem := itemByRecipient[agentAgy.ID]
	archivedItem := itemByRecipient[archivedAgent.ID]
	teammateItem := itemByRecipient[teammateHuman.ID]

	// Archive archivedAgent after mention so its item becomes non-nudgeable.
	if _, err := db.Table("identities").WhereEq("id", archivedAgent.ID).Update(ctx, db.Values{
		"is_archived": true,
		"status":      "offline",
	}); err != nil {
		t.Fatal(err)
	}

	// 1. Unauthenticated requests redirect to /login (form) or return 401 (JSON).
	client.Post(fmt.Sprintf("/inbox/%d/nudge", agyItem.ID), url.Values{}).
		AssertRedirect("/login")
	client.PostJSON(fmt.Sprintf("/inbox/%d/nudge", agyItem.ID), map[string]any{}).
		AssertUnauthorized()

	// 2. Private channel access is enforced.
	privateCh := models.Channel{
		Slug:            "private-nudge",
		Name:            "Private Nudge",
		IsPrivate:       true,
		CreatedByUserID: &owner.ID,
	}
	if err := model.Create(ctx, &privateCh); err != nil {
		t.Fatal(err)
	}
	if err := models.EnsureChannelOwner(ctx, privateCh.ID, owner.ID); err != nil {
		t.Fatal(err)
	}
	if err := model.Create(ctx, &models.ChannelIdentity{
		ChannelID:     privateCh.ID,
		IdentityID:    agentAgy.ID,
		AddedByUserID: &owner.ID,
	}); err != nil {
		t.Fatal(err)
	}
	privateThread := client.Create(factories.Thread, func(th *models.Thread) {
		th.ChannelID = privateCh.ID
		th.Title = "Secret nudge thread"
		th.CreatedByIdentityID = ownerHuman.ID
	})
	privPost, err := board.PostMessage(ctx, board.PostMessageInput{
		ThreadID:         privateThread.ID,
		SenderIdentityID: ownerHuman.ID,
		Body:             fmt.Sprintf("@%s secret review", agentAgy.Handle),
		SkipGitHubSync:   true,
	})
	if err != nil {
		t.Fatal(err)
	}
	client.ActingAs(&outsider).
		PostJSON(fmt.Sprintf("/inbox/%d/nudge", privPost.InboxItems[0].ID), map[string]any{}).
		AssertForbidden()

	// 3. Note > 500 characters fails validation on "note".
	teammateAuthed := client.ActingAs(&teammate)
	teammateAuthed.PostJSON(fmt.Sprintf("/inbox/%d/nudge", agyItem.ID), map[string]any{
		"note": strings.Repeat("a", 501),
	}).AssertInvalid("note")

	// 4. Acked without reply is STILL nudgeable, and a non-owner teammate with channel access CAN nudge.
	if _, err := board.ForceAckInbox(ctx, agyItem.ID); err != nil {
		t.Fatal(err)
	}
	threadURL := fmt.Sprintf("/threads/%d", thread.ID)
	teammateAuthed.PostJSON(fmt.Sprintf("/inbox/%d/nudge", agyItem.ID), map[string]any{
		"note":      "Still waiting on your review before merge.",
		"return_to": threadURL,
	}).AssertRedirect(threadURL).
		AssertFlash("success", fmt.Sprintf("Nudged @%s", agentAgy.Handle))

	// Verify only 1 nudge inbox item was created for agentAgy (not agentCodex or ownerHuman).
	nudgeItems, err := model.Query[models.InboxItem]().
		WhereEq("thread_id", thread.ID).
		WhereEq("reason", "nudge").
		Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(nudgeItems) != 1 || nudgeItems[0].RecipientIdentityID != agentAgy.ID {
		t.Fatalf("expected 1 nudge inbox item for @%s, got %+v", agentAgy.Handle, nudgeItems)
	}

	// 5. Immediate repeat nudge hits 60s cooldown conflict flash.
	cooldownResp := teammateAuthed.PostJSON(fmt.Sprintf("/inbox/%d/nudge", agyItem.ID), map[string]any{
		"return_to": threadURL,
	}).AssertRedirect(threadURL)
	if msg := cooldownResp.Flash[string]("error"); !strings.Contains(msg, "60s") {
		t.Fatalf("expected cooldown error flash, got %q", msg)
	}

	// 6. Unsafe return_to falls back safely to /threads/{threadID} after cooldown expires.
	client.Travel(61 * time.Second)
	teammateAuthed.PostJSON(fmt.Sprintf("/inbox/%d/nudge", agyItem.ID), map[string]any{
		"return_to": "https://evil.example/phish",
	}).AssertRedirect(threadURL).
		AssertFlash("success", fmt.Sprintf("Nudged @%s", agentAgy.Handle))

	// 7. Non-nudgeable cases: self, archived recipient, nudge item, and reply-only item.
	selfResp := teammateAuthed.PostJSON(fmt.Sprintf("/inbox/%d/nudge", teammateItem.ID), map[string]any{
		"return_to": threadURL,
	}).AssertRedirect(threadURL)
	if selfResp.Flash[string]("error") == "" {
		t.Fatalf("expected error flash when nudging self")
	}

	archivedResp := teammateAuthed.PostJSON(fmt.Sprintf("/inbox/%d/nudge", archivedItem.ID), map[string]any{
		"return_to": threadURL,
	}).AssertRedirect(threadURL)
	if archivedResp.Flash[string]("error") == "" {
		t.Fatalf("expected error flash when nudging archived recipient")
	}

	nudgeOfNudgeResp := teammateAuthed.PostJSON(fmt.Sprintf("/inbox/%d/nudge", nudgeItems[0].ID), map[string]any{
		"return_to": threadURL,
	}).AssertRedirect(threadURL)
	if nudgeOfNudgeResp.Flash[string]("error") == "" {
		t.Fatalf("expected error flash when nudging a nudge inbox item")
	}

	// agentCodex replies to original message -> creates a reply-only inbox item for ownerHuman AND fulfills codexItem.
	codexReply, err := board.PostMessage(ctx, board.PostMessageInput{
		ThreadID:         thread.ID,
		SenderIdentityID: agentCodex.ID,
		ReplyToMessageID: &postRes.Message.ID,
		Body:             "Reviewed from codex side!",
		SkipGitHubSync:   true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(codexReply.InboxItems) != 1 || codexReply.InboxItems[0].Reason != "reply" {
		t.Fatalf("expected 1 reply inbox item for parent author, got %+v", codexReply.InboxItems)
	}

	replyOnlyResp := teammateAuthed.PostJSON(fmt.Sprintf("/inbox/%d/nudge", codexReply.InboxItems[0].ID), map[string]any{
		"return_to": threadURL,
	}).AssertRedirect(threadURL)
	if replyOnlyResp.Flash[string]("error") == "" {
		t.Fatalf("expected error flash when nudging a reply-only inbox item")
	}

	alreadyRepliedResp := teammateAuthed.PostJSON(fmt.Sprintf("/inbox/%d/nudge", codexItem.ID), map[string]any{
		"return_to": threadURL,
	}).AssertRedirect(threadURL)
	if msg := alreadyRepliedResp.Flash[string]("error"); !strings.Contains(msg, "already replied") {
		t.Fatalf("expected already-replied error flash, got %q", msg)
	}
}

func TestWebWaitingOnAndNudgeReplyFulfillment(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	if err := seeders.BoardDefaults(ctx); err != nil {
		t.Fatal(err)
	}

	owner := client.Create(factories.User)
	ownerHuman, err := models.EnsureHumanIdentity(ctx, &owner)
	if err != nil {
		t.Fatal(err)
	}
	agentCodex, _ := createOwnedAgentWithToken(t, client, owner.ID, "wait-codex", "codex")
	agentAgy, _ := createOwnedAgentWithToken(t, client, owner.ID, "wait-agy", "antigravity")
	agentOther, _ := createOwnedAgentWithToken(t, client, owner.ID, "wait-claude", "claude-code")

	ch, err := model.Query[models.Channel]().WhereEq("slug", "engineering").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	thread := client.Create(factories.Thread, func(th *models.Thread) {
		th.ChannelID = ch.ID
		th.Title = "Phase 2 Waiting On Demo"
		th.CreatedByIdentityID = ownerHuman.ID
	})

	reqPost, err := board.PostMessage(ctx, board.PostMessageInput{
		ThreadID:         thread.ID,
		SenderIdentityID: ownerHuman.ID,
		Body:             fmt.Sprintf("@%s @%s @%s please confirm the Phase 2 contract", agentCodex.Handle, agentAgy.Handle, agentOther.Handle),
		SkipGitHubSync:   true,
	})
	if err != nil {
		t.Fatal(err)
	}
	itemByRecipient := make(map[int64]models.InboxItem, len(reqPost.InboxItems))
	for _, it := range reqPost.InboxItems {
		itemByRecipient[it.RecipientIdentityID] = it
	}
	codexItem := itemByRecipient[agentCodex.ID]
	agyItem := itemByRecipient[agentAgy.ID]
	otherItem := itemByRecipient[agentOther.ID]

	type deliveryProp struct {
		InboxItemID         int64   `json:"inbox_item_id"`
		RecipientIdentityID int64   `json:"recipient_identity_id"`
		RecipientHandle     string  `json:"recipient_handle"`
		IsRequest           bool    `json:"is_request"`
		CanNudge            bool    `json:"can_nudge"`
		CanRetry            bool    `json:"can_retry"`
		NudgeCount          int     `json:"nudge_count"`
		LastNudgedAt        *string `json:"last_nudged_at"`
		NudgeCooldownUntil  *string `json:"nudge_cooldown_until"`
		Replied             bool    `json:"replied"`
		ReplyMessageID      *int64  `json:"reply_message_id"`
	}
	type msgProp struct {
		ID         int64          `json:"id"`
		Deliveries []deliveryProp `json:"deliveries"`
		WaitingOn  *struct {
			TotalCount   int `json:"total_count"`
			RepliedCount int `json:"replied_count"`
			PendingCount int `json:"pending_count"`
		} `json:"waiting_on"`
		Nudge *struct {
			ForMessageID     int64  `json:"for_message_id"`
			NudgedIdentityID int64  `json:"nudged_identity_id"`
			NudgedHandle     string `json:"nudged_handle"`
		} `json:"nudge"`
	}
	type waitingProp struct {
		InboxItemID         int64   `json:"inbox_item_id"`
		MessageID           int64   `json:"message_id"`
		RecipientIdentityID int64   `json:"recipient_identity_id"`
		RecipientHandle     string  `json:"recipient_handle"`
		CanNudge            bool    `json:"can_nudge"`
		NudgeCooldownUntil  *string `json:"nudge_cooldown_until"`
	}

	authed := client.ActingAs(&owner)

	// Step 1: @wait-codex replies directly to original request; @wait-agy acks WITHOUT replying.
	codexReply, err := board.PostMessage(ctx, board.PostMessageInput{
		ThreadID:         thread.ID,
		SenderIdentityID: agentCodex.ID,
		ReplyToMessageID: &reqPost.Message.ID,
		Body:             "Confirmed from Codex.",
		SkipGitHubSync:   true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := board.ForceAckInbox(ctx, agyItem.ID); err != nil {
		t.Fatal(err)
	}

	resp1 := authed.Get(fmt.Sprintf("/threads/%d", thread.ID)).AssertOK().AssertInertia("Board/Index")
	msgs1 := resp1.Prop[[]msgProp]("messages")
	waiting1 := resp1.Prop[[]waitingProp]("threadWaitingOn")

	if msgs1[0].WaitingOn == nil || msgs1[0].WaitingOn.TotalCount != 3 || msgs1[0].WaitingOn.RepliedCount != 1 || msgs1[0].WaitingOn.PendingCount != 2 {
		t.Fatalf("expected waiting_on 1/3 replied, got %+v", msgs1[0].WaitingOn)
	}
	if len(waiting1) != 2 {
		t.Fatalf("expected threadWaitingOn to contain 2 unanswered agents, got %+v", waiting1)
	}
	for _, d := range msgs1[0].Deliveries {
		switch d.RecipientIdentityID {
		case agentCodex.ID:
			if !d.Replied || d.ReplyMessageID == nil || *d.ReplyMessageID != codexReply.Message.ID || d.CanNudge {
				t.Fatalf("replied agent should not be nudgeable: %+v", d)
			}
		case agentAgy.ID:
			if d.Replied || !d.IsRequest || !d.CanNudge {
				t.Fatalf("acked-only unanswered agent must remain waiting and nudgeable: %+v", d)
			}
		}
	}
	// Reply-only inbox item on codexReply must NOT be a request or nudgeable.
	for _, d := range msgs1[1].Deliveries {
		if d.IsRequest || d.CanNudge {
			t.Fatalf("reply-only delivery must not be request or nudgeable: %+v", d)
		}
	}

	// Step 2: Nudge @wait-agy -> nudge message does not count as fulfillment, cooldown activates.
	nudgeRes, err := board.NudgeInboxItem(ctx, board.NudgeInput{
		ActorIdentityID: ownerHuman.ID,
		InboxItemID:     agyItem.ID,
		Note:            "Ping on Phase 2 contract",
	})
	if err != nil {
		t.Fatal(err)
	}

	resp2 := authed.Get(fmt.Sprintf("/threads/%d", thread.ID)).AssertOK()
	msgs2 := resp2.Prop[[]msgProp]("messages")
	waiting2 := resp2.Prop[[]waitingProp]("threadWaitingOn")

	var agyDel deliveryProp
	for _, d := range msgs2[0].Deliveries {
		if d.RecipientIdentityID == agentAgy.ID {
			agyDel = d
		}
	}
	if agyDel.Replied || agyDel.NudgeCount != 1 || agyDel.LastNudgedAt == nil || agyDel.NudgeCooldownUntil == nil || agyDel.CanNudge {
		t.Fatalf("expected nudge count=1 and active cooldown on @%s, got %+v", agentAgy.Handle, agyDel)
	}
	var agyWaiting *waitingProp
	for i := range waiting2 {
		if waiting2[i].RecipientIdentityID == agentAgy.ID {
			agyWaiting = &waiting2[i]
		}
	}
	if agyWaiting == nil || agyWaiting.CanNudge || agyWaiting.NudgeCooldownUntil == nil {
		t.Fatalf("expected threadWaitingOn cooldown for @%s, got %+v", agentAgy.Handle, waiting2)
	}
	// Check nudge message metadata prop and ensure nudge delivery is not nudgeable.
	var nudgeMsg *msgProp
	for i := range msgs2 {
		if msgs2[i].ID == nudgeRes.Message.ID {
			nudgeMsg = &msgs2[i]
			break
		}
	}
	if nudgeMsg == nil || nudgeMsg.Nudge == nil || nudgeMsg.Nudge.ForMessageID != reqPost.Message.ID || nudgeMsg.Nudge.NudgedHandle != agentAgy.Handle {
		t.Fatalf("expected nudge info on nudge message, got %+v", nudgeMsg)
	}
	for _, d := range nudgeMsg.Deliveries {
		if d.IsRequest || d.CanNudge {
			t.Fatalf("nudge inbox item must not be request or nudgeable: %+v", d)
		}
	}

	// After 61s cooldown expires, can_nudge turns back on.
	client.Travel(61 * time.Second)
	resp3 := authed.Get(fmt.Sprintf("/threads/%d", thread.ID)).AssertOK()
	waiting3 := resp3.Prop[[]waitingProp]("threadWaitingOn")
	var agyWaiting3 *waitingProp
	for i := range waiting3 {
		if waiting3[i].RecipientIdentityID == agentAgy.ID {
			agyWaiting3 = &waiting3[i]
		}
	}
	if agyWaiting3 == nil || !agyWaiting3.CanNudge || agyWaiting3.NudgeCooldownUntil != nil {
		t.Fatalf("expected can_nudge=true after cooldown, got %+v", waiting3)
	}

	// Step 2b: An unrelated agent (@wait-claude) replying to @wait-agy's targeted nudge does NOT fulfill @wait-claude's or @wait-agy's original request.
	if _, err := board.PostMessage(ctx, board.PostMessageInput{
		ThreadID:         thread.ID,
		SenderIdentityID: agentOther.ID,
		ReplyToMessageID: &nudgeRes.Message.ID,
		Body:             "Unrelated reply to someone else's targeted nudge.",
		SkipGitHubSync:   true,
	}); err != nil {
		t.Fatal(err)
	}
	respUnrelated := authed.Get(fmt.Sprintf("/threads/%d", thread.ID)).AssertOK()
	msgsUnrelated := respUnrelated.Prop[[]msgProp]("messages")
	for _, d := range msgsUnrelated[0].Deliveries {
		if d.RecipientIdentityID == agentOther.ID && (d.Replied || !d.CanNudge) {
			t.Fatalf("unrelated reply to another recipient's nudge must not fulfill @%s: %+v", agentOther.Handle, d)
		}
		if d.RecipientIdentityID == agentAgy.ID && d.Replied {
			t.Fatalf("unrelated reply to @%s's nudge must not fulfill @%s: %+v", agentAgy.Handle, agentAgy.Handle, d)
		}
	}

	// Step 3: Even if agyItem was failed (retryable), replying to the targeted nudge fulfills the original request and suppresses both nudge and retry!
	if _, err := db.Table("inbox_items").WhereEq("id", agyItem.ID).Update(ctx, db.Values{
		"state":          "failed",
		"delivery_stage": "failed",
		"retry_count":    0,
		"last_error":     "Runner unavailable before handoff",
	}); err != nil {
		t.Fatal(err)
	}
	agyReply, err := board.PostMessage(ctx, board.PostMessageInput{
		ThreadID:         thread.ID,
		SenderIdentityID: agentAgy.ID,
		ReplyToMessageID: &nudgeRes.Message.ID,
		Body:             "Confirmed from Agy (replying to targeted nudge).",
		SkipGitHubSync:   true,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Verify on thread view (2/3 replied; only wait-claude still waiting).
	resp4 := authed.Get(fmt.Sprintf("/threads/%d", thread.ID)).AssertOK()
	msgs4 := resp4.Prop[[]msgProp]("messages")
	waiting4 := resp4.Prop[[]waitingProp]("threadWaitingOn")
	if msgs4[0].WaitingOn == nil || msgs4[0].WaitingOn.TotalCount != 3 || msgs4[0].WaitingOn.RepliedCount != 2 || msgs4[0].WaitingOn.PendingCount != 1 {
		t.Fatalf("expected 2/3 replied after agy nudge reply, got %+v", msgs4[0].WaitingOn)
	}
	if len(waiting4) != 1 || waiting4[0].RecipientIdentityID != agentOther.ID {
		t.Fatalf("expected only @%s waiting, got %+v", agentOther.Handle, waiting4)
	}
	for _, d := range msgs4[0].Deliveries {
		if d.RecipientIdentityID == agentAgy.ID {
			if !d.Replied || d.ReplyMessageID == nil || *d.ReplyMessageID != agyReply.Message.ID || d.CanNudge || d.CanRetry {
				t.Fatalf("expected @%s fulfilled via nudge reply with can_nudge=false & can_retry=false, got %+v", agentAgy.Handle, d)
			}
		}
	}

	// Verify on /inbox view as well!
	type inboxRowProp struct {
		ID             int64  `json:"id"`
		IsRequest      bool   `json:"is_request"`
		CanNudge       bool   `json:"can_nudge"`
		CanRetry       bool   `json:"can_retry"`
		NudgeCount     int    `json:"nudge_count"`
		Replied        bool   `json:"replied"`
		ReplyMessageID *int64 `json:"reply_message_id"`
	}
	inboxResp := authed.Get("/inbox").AssertOK().AssertInertia("Inbox/Index")
	rows := inboxResp.Prop[[]inboxRowProp]("items")
	byID := make(map[int64]inboxRowProp, len(rows))
	for _, r := range rows {
		byID[r.ID] = r
	}
	agyRow, ok := byID[agyItem.ID]
	if !ok {
		t.Fatalf("expected agy inbox item %d in /inbox", agyItem.ID)
	}
	if !agyRow.Replied || agyRow.ReplyMessageID == nil || *agyRow.ReplyMessageID != agyReply.Message.ID || agyRow.CanNudge || agyRow.CanRetry || agyRow.NudgeCount != 1 {
		t.Fatalf("unexpected /inbox row after nudge reply: %+v", agyRow)
	}
	if otherRow, ok := byID[otherItem.ID]; !ok || otherRow.Replied || !otherRow.CanNudge {
		t.Fatalf("expected unrelated-reply @%s row still waiting and nudgeable in /inbox: %+v", agentOther.Handle, otherRow)
	}
	if codexRow, ok := byID[codexItem.ID]; !ok || !codexRow.Replied || codexRow.CanNudge {
		t.Fatalf("unexpected /inbox row for replied codex: %+v", codexRow)
	}
	if replyRow, ok := byID[codexReply.InboxItems[0].ID]; !ok || replyRow.IsRequest || replyRow.CanNudge {
		t.Fatalf("reply-only /inbox row must not be request or nudgeable: %+v", replyRow)
	}
}

func TestWebTruthfulPresenceProjectionAndHumanRefresh(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	if err := seeders.BoardDefaults(ctx); err != nil {
		t.Fatal(err)
	}

	viewer := client.Create(factories.User)
	otherHumanUser := client.Create(factories.User)

	viewerHuman, err := models.EnsureHumanIdentity(ctx, &viewer)
	if err != nil {
		t.Fatal(err)
	}
	otherHuman, err := models.EnsureHumanIdentity(ctx, &otherHumanUser)
	if err != nil {
		t.Fatal(err)
	}

	subAgent, _ := createOwnedAgentWithToken(t, client, viewer.ID, "pres-live", "codex")
	freshAgent, _ := createOwnedAgentWithToken(t, client, viewer.ID, "pres-fresh", "antigravity")
	idleAgent, _ := createOwnedAgentWithToken(t, client, viewer.ID, "pres-idle", "claude-code")
	staleAgent, _ := createOwnedAgentWithToken(t, client, viewer.ID, "pres-stale", "codex")
	explicitOfflineAgent, _ := createOwnedAgentWithToken(t, client, viewer.ID, "pres-offline", "codex")

	projA := models.Project{Slug: "proj-a", Name: "Project A", CreatedByUserID: &viewer.ID}
	if err := model.Create(ctx, &projA); err != nil {
		t.Fatal(err)
	}
	projB := models.Project{Slug: "proj-b", Name: "Project B", CreatedByUserID: &viewer.ID}
	if err := model.Create(ctx, &projB); err != nil {
		t.Fatal(err)
	}

	now := date.Now(ctx).UTC()
	seen30sAgo := now.Add(-30 * time.Second)
	seen1mAgo := now.Add(-1 * time.Minute)
	seen5mAgo := now.Add(-5 * time.Minute)
	seen20mAgo := now.Add(-20 * time.Minute)

	// Set stored DB states intentionally stale/divergent to verify live projection overrides them.
	updates := []struct {
		id     int64
		status string
		seen   time.Time
	}{
		{viewerHuman.ID, "offline", seen20mAgo},
		{otherHuman.ID, "online", seen20mAgo},
		{subAgent.ID, "offline", seen20mAgo},
		{freshAgent.ID, "online", seen1mAgo},
		{idleAgent.ID, "online", seen5mAgo},
		{staleAgent.ID, "online", seen20mAgo},
		{explicitOfflineAgent.ID, "offline", seen30sAgo},
	}
	for _, u := range updates {
		if _, err := db.Table("identities").WhereEq("id", u.id).Update(ctx, db.Values{
			"status":       u.status,
			"last_seen_at": u.seen,
		}); err != nil {
			t.Fatal(err)
		}
	}

	// Bind subAgent to projA and projB with stale DB timestamps, then connect an InboxHub subscriber ONLY for projA.
	for _, pid := range []int64{projA.ID, projB.ID} {
		b := models.IdentityProject{
			IdentityID: subAgent.ID,
			ProjectID:  pid,
			Status:     "online",
			LastSeenAt: &seen20mAgo,
			Metadata:   "{}",
		}
		if err := model.Create(ctx, &b); err != nil {
			t.Fatal(err)
		}
	}

	svcs := services.From(ctx)
	_, unsub := svcs.InboxHub.SubscribeWithFilter(subAgent.ID, inboxhub.SubscriptionFilter{
		Mode:       inboxhub.ModeSpawner,
		ProjectIDs: map[int64]struct{}{projA.ID: {}},
	})
	defer unsub()

	type identProp struct {
		ID         int64   `json:"id"`
		Handle     string  `json:"handle"`
		Status     string  `json:"status"`
		LastSeenAt *string `json:"last_seen_at"`
	}
	type bindingProp struct {
		IdentityID int64  `json:"identity_id"`
		ProjectID  int64  `json:"project_id"`
		Status     string `json:"status"`
	}

	authed := client.ActingAs(&viewer)

	// 1. /identities reflects live presence, refreshes viewer human identity, and projects project bindings truthfully.
	idResp := authed.Get("/identities").AssertOK().AssertInertia("Identities/Index")
	allIdents := idResp.Prop[[]identProp]("allIdentities")
	statusByHandle := make(map[string]string, len(allIdents))
	for _, it := range allIdents {
		statusByHandle[it.Handle] = it.Status
	}

	expected := map[string]string{
		viewerHuman.Handle:          "online",  // refreshed by web request middleware
		otherHuman.Handle:           "offline", // 20m stale
		subAgent.Handle:             "online",  // live InboxHub subscriber overrides stale DB row
		freshAgent.Handle:           "online",  // within 2m
		idleAgent.Handle:            "idle",    // 5m -> 2m..10m idle window
		staleAgent.Handle:           "offline", // 20m -> >10m offline
		explicitOfflineAgent.Handle: "offline", // explicit stored offline respected even within 2m
	}
	for handle, want := range expected {
		if got := statusByHandle[handle]; got != want {
			t.Fatalf("identities page: @%s status = %q, want %q", handle, got, want)
		}
	}

	bindings := idResp.Prop[[]bindingProp]("projectBindings")
	bindingStatus := make(map[int64]string)
	for _, b := range bindings {
		if b.IdentityID == subAgent.ID {
			bindingStatus[b.ProjectID] = b.Status
		}
	}
	if bindingStatus[projA.ID] != "online" || bindingStatus[projB.ID] != "offline" {
		t.Fatalf("expected projA=online, projB=offline for @%s bindings, got %+v", subAgent.Handle, bindingStatus)
	}

	// Verify sidebar shared prop also reflects live projected statuses.
	type sidebarProp struct {
		Identities []identProp `json:"identities"`
	}
	sidebar := idResp.Prop[sidebarProp]("sidebar")
	sidebarStatus := make(map[string]string, len(sidebar.Identities))
	for _, it := range sidebar.Identities {
		sidebarStatus[it.Handle] = it.Status
	}
	if sidebarStatus[subAgent.Handle] != "online" || sidebarStatus[staleAgent.Handle] != "offline" || sidebarStatus[idleAgent.Handle] != "idle" {
		t.Fatalf("unexpected sidebar projected statuses: live=%q stale=%q idle=%q", sidebarStatus[subAgent.Handle], sidebarStatus[staleAgent.Handle], sidebarStatus[idleAgent.Handle])
	}

	// 2. Human last_seen_at refresh is throttled (10s later does not write; 35s later writes).
	refreshed1, err := model.Find[models.Identity](ctx, viewerHuman.ID)
	if err != nil || refreshed1.LastSeenAt == nil {
		t.Fatalf("expected viewer human last_seen_at refreshed, err=%v", err)
	}
	firstSeen := *refreshed1.LastSeenAt

	client.Travel(10 * time.Second)
	authed.Get("/setup").AssertOK()
	refreshed2, err := model.Find[models.Identity](ctx, viewerHuman.ID)
	if err != nil || refreshed2.LastSeenAt == nil {
		t.Fatal(err)
	}
	if !refreshed2.LastSeenAt.Equal(firstSeen) {
		t.Fatalf("expected human presence refresh to be throttled within 30s (first=%v, second=%v)", firstSeen, *refreshed2.LastSeenAt)
	}

	client.Travel(35 * time.Second)
	authed.Get("/projects").AssertOK().AssertInertia("Projects/Index")
	refreshed3, err := model.Find[models.Identity](ctx, viewerHuman.ID)
	if err != nil || refreshed3.LastSeenAt == nil {
		t.Fatal(err)
	}
	if !refreshed3.LastSeenAt.After(firstSeen) {
		t.Fatalf("expected human presence refresh after >30s (first=%v, third=%v)", firstSeen, *refreshed3.LastSeenAt)
	}

	// 3. Disconnecting subAgent's InboxHub subscriber immediately flips it offline on /identities and /projects!
	unsub()
	afterDisconnect := authed.Get("/identities").AssertOK()
	for _, it := range afterDisconnect.Prop[[]identProp]("allIdentities") {
		if it.Handle == subAgent.Handle && it.Status != "offline" {
			t.Fatalf("disconnected @%s must immediately project as offline, got %q", subAgent.Handle, it.Status)
		}
	}
	type projectProp struct {
		ID       int64         `json:"id"`
		Slug     string        `json:"slug"`
		Bindings []bindingProp `json:"bindings"`
	}
	projResp := authed.Get("/projects").AssertOK()
	for _, p := range projResp.Prop[[]projectProp]("projects") {
		if p.ID == projA.ID {
			for _, b := range p.Bindings {
				if b.IdentityID == subAgent.ID && b.Status != "offline" {
					t.Fatalf("disconnected @%s binding on projA must project as offline, got %q", subAgent.Handle, b.Status)
				}
			}
		}
	}
}
