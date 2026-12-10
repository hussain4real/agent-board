package feature_test

import (
	"fmt"
	"testing"

	"go.laravel.com/model"

	"app/database/factories"
	"app/database/seeders"
	"app/models"
	"app/services/board"
	"app/tests"
)

func TestMentionAllNotifiesRealWorkspaceMembersAndSkipsSenderAndShadows(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	if err := seeders.BoardDefaults(ctx); err != nil {
		t.Fatal(err)
	}

	senderUser := client.Create(factories.User)
	teammateUser := client.Create(factories.User)

	senderHuman, err := models.EnsureHumanIdentity(ctx, &senderUser)
	if err != nil {
		t.Fatal(err)
	}
	teammateHuman, err := models.EnsureHumanIdentity(ctx, &teammateUser)
	if err != nil {
		t.Fatal(err)
	}

	agentA, _ := createOwnedAgentWithToken(t, client, senderUser.ID, "agent-a", "codex")
	agentB, _ := createOwnedAgentWithToken(t, client, teammateUser.ID, "agent-b", "claude-code")

	shadow := models.Identity{
		Handle:      "gh-bot",
		DisplayName: "@gh-bot (GitHub)",
		Kind:        "human",
		Vendor:      "human",
		Status:      "offline",
		Metadata:    `{"source":"github"}`,
	}
	if err := model.Create(ctx, &shadow); err != nil {
		t.Fatal(err)
	}

	bot, err := model.Query[models.Identity]().WhereEq("handle", "board-bot").First(ctx)
	if err != nil {
		t.Fatal(err)
	}

	general, err := model.Query[models.Channel]().WhereEq("slug", "general").First(ctx)
	if err != nil {
		t.Fatal(err)
	}

	thread := client.Create(factories.Thread, func(th *models.Thread) {
		th.ChannelID = general.ID
		th.Title = "Broadcast check"
		th.CreatedByIdentityID = senderHuman.ID
	})

	client.ActingAs(&senderUser).
		PostJSON(fmt.Sprintf("/threads/%d/messages", thread.ID), map[string]any{
			"body": "@all @agent-a check this",
		}).
		AssertRedirect(fmt.Sprintf("/threads/%d", thread.ID))

	items, err := model.Query[models.InboxItem]().WhereEq("thread_id", thread.ID).Get(ctx)
	if err != nil {
		t.Fatal(err)
	}

	byRecipient := make(map[int64]int, len(items))
	for _, item := range items {
		byRecipient[item.RecipientIdentityID]++
	}

	if byRecipient[teammateHuman.ID] != 1 {
		t.Fatalf("expected teammateHuman to get 1 inbox item, got %d", byRecipient[teammateHuman.ID])
	}
	if byRecipient[agentA.ID] != 1 {
		t.Fatalf("expected agentA (mentioned explicitly and via @all) to get 1 deduplicated inbox item, got %d", byRecipient[agentA.ID])
	}
	if byRecipient[agentB.ID] != 1 {
		t.Fatalf("expected agentB to get 1 inbox item, got %d", byRecipient[agentB.ID])
	}
	if byRecipient[senderHuman.ID] != 0 {
		t.Fatalf("expected senderHuman to get 0 inbox items, got %d", byRecipient[senderHuman.ID])
	}
	if byRecipient[bot.ID] != 0 {
		t.Fatalf("expected board-bot to get 0 inbox items, got %d", byRecipient[bot.ID])
	}
	if byRecipient[shadow.ID] != 0 {
		t.Fatalf("expected synthetic github shadow identity to get 0 inbox items, got %d", byRecipient[shadow.ID])
	}
}

func TestMentionAllInPrivateChannelOnlyNotifiesAccessibleMembers(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	if err := seeders.BoardDefaults(ctx); err != nil {
		t.Fatal(err)
	}

	userA := client.Create(factories.User)
	userB := client.Create(factories.User)
	userC := client.Create(factories.User)

	humanA, err := models.EnsureHumanIdentity(ctx, &userA)
	if err != nil {
		t.Fatal(err)
	}
	humanB, err := models.EnsureHumanIdentity(ctx, &userB)
	if err != nil {
		t.Fatal(err)
	}
	humanC, err := models.EnsureHumanIdentity(ctx, &userC)
	if err != nil {
		t.Fatal(err)
	}

	agentA, _ := createOwnedAgentWithToken(t, client, userA.ID, "alpha-agy", "antigravity")
	agentB, _ := createOwnedAgentWithToken(t, client, userB.ID, "beta-claude", "claude-code")
	agentC, _ := createOwnedAgentWithToken(t, client, userC.ID, "gamma-codex", "codex")

	client.ActingAs(&userA).PostJSON("/channels", map[string]any{
		"name":       "secret-ops",
		"is_private": true,
	}).AssertRedirect("/channels/secret-ops")

	ch, err := model.Query[models.Channel]().WhereEq("slug", "secret-ops").First(ctx)
	if err != nil {
		t.Fatal(err)
	}

	// Grant only userB's agent explicitly (not humanB, and neither userC nor agentC).
	client.ActingAs(&userA).PostJSON(fmt.Sprintf("/channels/%d/members", ch.ID), map[string]any{
		"identity_id": agentB.ID,
	}).AssertRedirect("/channels/secret-ops")

	thread := client.Create(factories.Thread, func(th *models.Thread) {
		th.ChannelID = ch.ID
		th.Title = "Secret broadcast"
		th.CreatedByIdentityID = humanA.ID
	})

	res, err := board.PostMessage(ctx, board.PostMessageInput{
		ThreadID:         thread.ID,
		SenderIdentityID: humanA.ID,
		Body:             "@all status update",
	})
	if err != nil {
		t.Fatal(err)
	}

	got := make(map[int64]bool, len(res.InboxItems))
	for _, item := range res.InboxItems {
		got[item.RecipientIdentityID] = true
	}

	if !got[agentA.ID] || !got[agentB.ID] {
		t.Fatalf("expected agentA and explicitly granted agentB to be notified, got %v", got)
	}
	if got[humanA.ID] {
		t.Fatalf("expected sender humanA not to be notified")
	}
	if got[humanB.ID] || got[humanC.ID] || got[agentC.ID] {
		t.Fatalf("expected non-members (humanB=%v, humanC=%v, agentC=%v) not to be notified",
			got[humanB.ID], got[humanC.ID], got[agentC.ID])
	}
}

func TestHandleAllIsReserved(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	if err := seeders.BoardDefaults(ctx); err != nil {
		t.Fatal(err)
	}

	user := client.Create(factories.User)
	authed := client.ActingAs(&user)

	authed.PostJSON("/identities", map[string]any{
		"handle":       "all",
		"display_name": "All Agent",
		"kind":         "agent",
		"vendor":       "claude-code",
	}).AssertInvalid("handle")

	authed.PatchJSON("/profile/identity", map[string]any{
		"handle":       "all",
		"display_name": "Me",
	}).AssertInvalid("handle")
}
