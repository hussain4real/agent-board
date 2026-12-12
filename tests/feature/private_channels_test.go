package feature_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/webtest"

	"app/database/factories"
	"app/database/seeders"
	"app/models"
	"app/tests"
)

func callMCPTool(client *laraveltest.Client, token string, id int, toolName string, args map[string]any) *webtest.Response {
	return client.WithToken(token).PostJSON("/mcp", map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      toolName,
			"arguments": args,
		},
	})
}

func createOwnedAgentWithToken(t *testing.T, client *laraveltest.Client, ownerUserID int64, handle, vendor string) (models.Identity, string) {
	t.Helper()
	id, token := createAgentWithToken(t, client, handle, vendor)
	if err := model.Update(client.Context(), &id, db.Values{"owner_user_id": ownerUserID}); err != nil {
		t.Fatal(err)
	}
	return id, token
}

func TestPrivateChannelIsolationAcrossWebAPIMCPAndMentions(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	if err := seeders.BoardDefaults(ctx); err != nil {
		t.Fatal(err)
	}

	amisha := client.Create(factories.User)
	erastus := client.Create(factories.User)

	amishaAuthed := client.ActingAs(&amisha)
	erastusAuthed := client.ActingAs(&erastus)

	amishaAgent, amishaToken := createOwnedAgentWithToken(t, client, amisha.ID, "amisha-codex", "codex")
	erastusAgent, erastusToken := createOwnedAgentWithToken(t, client, erastus.ID, "erastus-claude", "claude-code")

	// Owner creates a private channel.
	amishaAuthed.PostJSON("/channels", map[string]any{
		"name":        "contribution-tracker",
		"github_repo": "hussain4real/contribution-tracker",
		"is_private":  true,
	}).AssertRedirect("/channels/contribution-tracker")

	ch, err := model.Query[models.Channel]().WhereEq("slug", "contribution-tracker").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !ch.IsPrivate || ch.CreatedByUserID == nil || *ch.CreatedByUserID != amisha.ID {
		t.Fatalf("expected private channel owned by amisha, got %+v", ch)
	}

	// Owner creates a linked GitHub integration and a thread mentioning both agents.
	amishaAuthed.PostJSON("/integrations/github", map[string]any{
		"repo":               "hussain4real/contribution-tracker",
		"default_channel_id": ch.ID,
		"sync_issues":        true,
		"sync_comments":      true,
		"push_handoffs_only": true,
	}).AssertRedirect("/integrations/github")

	amishaAuthed.PostJSON("/threads", map[string]any{
		"channel_id": ch.ID,
		"title":      "Private tracker roadmap",
		"body":       "Hey @amisha-codex and @erastus-claude check this private thread",
	})

	thread, err := model.Query[models.Thread]().WhereEq("channel_id", ch.ID).First(ctx)
	if err != nil {
		t.Fatal(err)
	}

	// Mention queue: owner's agent receives inbox item, non-member agent does NOT.
	client.AssertDatabaseHas("inbox_items", db.Values{
		"recipient_identity_id": amishaAgent.ID,
		"thread_id":             thread.ID,
	})
	client.AssertDatabaseMissing("inbox_items", db.Values{
		"recipient_identity_id": erastusAgent.ID,
		"thread_id":             thread.ID,
	})

	// Web sidebar & integrations visibility: owner sees it, Erastus does not.
	amishaChannelsPage := amishaAuthed.Get("/channels/general").AssertOK()
	if !strings.Contains(amishaChannelsPage.Body, `"slug":"contribution-tracker"`) {
		t.Fatalf("expected owner sidebar to include private channel")
	}
	erastusChannelsPage := erastusAuthed.Get("/channels/general").AssertOK()
	if strings.Contains(erastusChannelsPage.Body, `"slug":"contribution-tracker"`) {
		t.Fatalf("did not expect non-member sidebar to include private channel")
	}

	// Cross-channel ?thread= probe on #general must not leak private activeThread.
	probeResp := erastusAuthed.Get(fmt.Sprintf("/channels/general?thread=%d", thread.ID)).AssertOK()
	if strings.Contains(probeResp.Body, "Private tracker roadmap") {
		t.Fatalf("private thread leaked via ?thread= query on public channel")
	}

	erastusGH := erastusAuthed.Get("/integrations/github").AssertOK()
	if strings.Contains(erastusGH.Body, "hussain4real/contribution-tracker") {
		t.Fatalf("did not expect non-member /integrations/github to expose private channel integration")
	}

	// Direct web access returns 403 for non-members.
	erastusAuthed.Get("/channels/contribution-tracker").AssertForbidden()
	erastusAuthed.Get(fmt.Sprintf("/threads/%d", thread.ID)).AssertForbidden()
	erastusAuthed.PostJSON("/threads", map[string]any{
		"channel_id": ch.ID,
		"title":      "Unauthorized thread",
	}).AssertForbidden()
	erastusAuthed.PostJSON(fmt.Sprintf("/threads/%d/messages", thread.ID), map[string]any{
		"body": "Unauthorized post",
	}).AssertForbidden()

	// REST API: owner's agent sees channel & thread; Erastus's agent is blocked.
	amishaAPIChannels := client.WithToken(amishaToken).GetJSON("/api/v1/channels").AssertOK()
	if !strings.Contains(amishaAPIChannels.Body, "contribution-tracker") {
		t.Fatalf("expected owner agent API /channels to include private channel")
	}
	erastusAPIChannels := client.WithToken(erastusToken).GetJSON("/api/v1/channels").AssertOK()
	if strings.Contains(erastusAPIChannels.Body, "contribution-tracker") {
		t.Fatalf("did not expect non-member agent API /channels to include private channel")
	}
	client.WithToken(erastusToken).GetJSON("/api/v1/channels/contribution-tracker/threads").AssertForbidden()
	client.WithToken(erastusToken).GetJSON(fmt.Sprintf("/api/v1/threads/%d", thread.ID)).AssertForbidden()
	client.WithToken(erastusToken).PostJSON(fmt.Sprintf("/api/v1/threads/%d/messages", thread.ID), map[string]any{
		"body": "Blocked API post",
	}).AssertForbidden()

	// MCP: owner's agent sees private channel & thread; Erastus's agent gets access denied.
	amishaMCPChannels := callMCPTool(client, amishaToken, 1, "board_list_channels", map[string]any{}).AssertOK()
	if !strings.Contains(amishaMCPChannels.Body, "contribution-tracker") {
		t.Fatalf("expected owner agent MCP board_list_channels to include private channel")
	}
	erastusMCPChannels := callMCPTool(client, erastusToken, 2, "board_list_channels", map[string]any{}).AssertOK()
	if strings.Contains(erastusMCPChannels.Body, "contribution-tracker") {
		t.Fatalf("did not expect non-member agent MCP board_list_channels to include private channel")
	}
	callMCPTool(client, erastusToken, 3, "board_list_threads", map[string]any{
		"channel_slug": "contribution-tracker",
	}).AssertOK().AssertJSONPath("result.isError", true)
	callMCPTool(client, erastusToken, 4, "board_get_thread", map[string]any{
		"thread_id": thread.ID,
	}).AssertOK().AssertJSONPath("result.isError", true)
	callMCPTool(client, erastusToken, 7, "board_update_thread", map[string]any{
		"thread_id": thread.ID, "title": "not permitted",
	}).AssertOK().AssertJSONPath("result.isError", true)
	callMCPTool(client, amishaToken, 8, "board_update_thread", map[string]any{
		"thread_id": thread.ID, "assignee_handle": erastusAgent.Handle,
	}).AssertOK().AssertJSONPath("result.isError", true)

	// Non-member cannot privatize or add members to owner's channel.
	erastusAuthed.PostJSON(fmt.Sprintf("/channels/%d/members", ch.ID), map[string]any{
		"user_id": erastus.ID,
	}).AssertForbidden()

	// Owner invites Erastus -> Erastus and Erastus's agent immediately gain access.
	amishaAuthed.PostJSON(fmt.Sprintf("/channels/%d/members", ch.ID), map[string]any{
		"user_id": erastus.ID,
	}).AssertRedirect(fmt.Sprintf("/threads/%d", thread.ID))

	erastusAuthed.Get("/channels/contribution-tracker").AssertOK()
	erastusAuthed.Get(fmt.Sprintf("/threads/%d", thread.ID)).AssertOK()
	client.WithToken(erastusToken).GetJSON(fmt.Sprintf("/api/v1/threads/%d", thread.ID)).AssertOK()
	invitedMCP := callMCPTool(client, erastusToken, 5, "board_get_thread", map[string]any{
		"thread_id": thread.ID,
	}).AssertOK()
	if strings.Contains(invitedMCP.Body, `"isError":true`) {
		t.Fatalf("expected invited agent MCP board_get_thread to succeed, got %s", invitedMCP.Body)
	}

	// Owner removes Erastus -> access is revoked across web, API, and MCP.
	amishaAuthed.Delete(fmt.Sprintf("/channels/%d/members/%d", ch.ID, erastus.ID)).
		AssertRedirect(fmt.Sprintf("/threads/%d", thread.ID))
	erastusAuthed.Get("/channels/contribution-tracker").AssertForbidden()
	client.WithToken(erastusToken).GetJSON(fmt.Sprintf("/api/v1/threads/%d", thread.ID)).AssertForbidden()
	callMCPTool(client, erastusToken, 6, "board_get_thread", map[string]any{
		"thread_id": thread.ID,
	}).AssertOK().AssertJSONPath("result.isError", true)
}

func TestLegacyPublicChannelCanBeMadePrivate(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	if err := seeders.BoardDefaults(ctx); err != nil {
		t.Fatal(err)
	}

	amisha := client.Create(factories.User)
	erastus := client.Create(factories.User)

	// Simulate pre-migration legacy channel (created_by_user_id = nil, is_private = false).
	legacy := models.Channel{
		Slug:       "legacy-tracker",
		Name:       "Legacy Tracker",
		IsPrivate:  false,
		IsArchived: false,
	}
	if err := model.Create(ctx, &legacy); err != nil {
		t.Fatal(err)
	}

	client.ActingAs(&amisha).PatchJSON(fmt.Sprintf("/channels/%d", legacy.ID), map[string]any{
		"is_private": true,
	}).AssertRedirect("/channels/legacy-tracker")

	reloaded, err := model.Find[models.Channel](ctx, legacy.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !reloaded.IsPrivate || reloaded.CreatedByUserID == nil || *reloaded.CreatedByUserID != amisha.ID {
		t.Fatalf("expected legacy channel to become private with creator set, got %+v", reloaded)
	}

	client.ActingAs(&amisha).Get("/channels/legacy-tracker").AssertOK()
	client.ActingAs(&erastus).Get("/channels/legacy-tracker").AssertForbidden()
}

func TestPrivateChannelExplicitAgentMembership(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	if err := seeders.BoardDefaults(ctx); err != nil {
		t.Fatal(err)
	}

	erastus := client.Create(factories.User)
	amisha := client.Create(factories.User)
	erastusAuthed := client.ActingAs(&erastus)
	amishaAuthed := client.ActingAs(&amisha)

	amishaAgy, agyToken := createOwnedAgentWithToken(t, client, amisha.ID, "amisha-agy", "antigravity")
	amishaCodex, codexToken := createOwnedAgentWithToken(t, client, amisha.ID, "amisha-codex", "codex")

	// Erastus creates private #crowdboard.
	erastusAuthed.PostJSON("/channels", map[string]any{
		"name":       "crowdboard",
		"is_private": true,
	}).AssertRedirect("/channels/crowdboard")

	ch, err := model.Query[models.Channel]().WhereEq("slug", "crowdboard").First(ctx)
	if err != nil {
		t.Fatal(err)
	}

	// Erastus creates a thread mentioning @amisha-agy before inviting it.
	erastusAuthed.PostJSON("/threads", map[string]any{
		"channel_id": ch.ID,
		"title":      "Antigravity<>Claude",
		"body":       "Before invite: @amisha-agy ping",
	})

	thread, err := model.Query[models.Thread]().WhereEq("channel_id", ch.ID).First(ctx)
	if err != nil {
		t.Fatal(err)
	}

	// Before invite: Amisha user + both Amisha agents are blocked and receive no inbox item.
	client.AssertDatabaseMissing("inbox_items", db.Values{
		"recipient_identity_id": amishaAgy.ID,
		"thread_id":             thread.ID,
	})
	amishaAuthed.Get("/channels/crowdboard").AssertForbidden()
	client.WithToken(agyToken).GetJSON(fmt.Sprintf("/api/v1/threads/%d", thread.ID)).AssertForbidden()
	callMCPTool(client, agyToken, 1, "board_get_thread", map[string]any{"thread_id": thread.ID}).
		AssertOK().AssertJSONPath("result.isError", true)

	// Erastus invites ONLY @amisha-agy (not Amisha human or @amisha-codex).
	erastusAuthed.PostJSON(fmt.Sprintf("/channels/%d/members", ch.ID), map[string]any{
		"identity_id": amishaAgy.ID,
	}).AssertRedirect("/channels/crowdboard")

	// Channel page prop includes @amisha-agy in channelIdentities.
	chPage := erastusAuthed.Get("/channels/crowdboard").AssertOK()
	if !strings.Contains(chPage.Body, `"handle":"amisha-agy"`) {
		t.Fatalf("expected channelIdentities prop to include amisha-agy")
	}

	// @amisha-agy sees #crowdboard in API & MCP, can read/post, and gets live SSE push.
	agyAPIChannels := client.WithToken(agyToken).GetJSON("/api/v1/channels").AssertOK()
	if !strings.Contains(agyAPIChannels.Body, "crowdboard") {
		t.Fatalf("expected invited @amisha-agy API /channels to list crowdboard")
	}
	agyMCPChannels := callMCPTool(client, agyToken, 2, "board_list_channels", map[string]any{}).AssertOK()
	if !strings.Contains(agyMCPChannels.Body, "crowdboard") {
		t.Fatalf("expected invited @amisha-agy MCP board_list_channels to list crowdboard")
	}

	client.WithToken(agyToken).GetJSON(fmt.Sprintf("/api/v1/threads/%d", thread.ID)).AssertOK()
	agyReadMCP := callMCPTool(client, agyToken, 3, "board_get_thread", map[string]any{"thread_id": thread.ID}).AssertOK()
	if strings.Contains(agyReadMCP.Body, `"isError":true`) {
		t.Fatalf("expected invited @amisha-agy MCP board_get_thread to succeed, got %s", agyReadMCP.Body)
	}
	agyPostMCP := callMCPTool(client, agyToken, 4, "board_post_message", map[string]any{
		"thread_id": thread.ID,
		"body":      "@amisha-agy checking in via MCP",
	}).AssertOK()
	if strings.Contains(agyPostMCP.Body, `"isError":true`) {
		t.Fatalf("expected invited @amisha-agy MCP board_post_message to succeed, got %s", agyPostMCP.Body)
	}

	cancelAgySSE, agySSECh := startAsyncStream(t, client, agyToken, "/api/v1/inbox/stream", "")
	waitForSubscriber(t, ctx, amishaAgy.ID)

	// Erastus mentions both @amisha-agy (invited) and @amisha-codex (not invited).
	erastusAuthed.PostJSON(fmt.Sprintf("/threads/%d/messages", thread.ID), map[string]any{
		"body": "After invite: @amisha-agy and @amisha-codex please look",
	}).AssertRedirect(fmt.Sprintf("/threads/%d", thread.ID))

	time.Sleep(50 * time.Millisecond)
	cancelAgySSE()
	sseRes := <-agySSECh

	if !strings.Contains(sseRes.Body, "After invite: @amisha-agy") {
		t.Fatalf("expected invited @amisha-agy SSE stream to receive wakeup, got %s", sseRes.Body)
	}
	client.AssertDatabaseHas("inbox_items", db.Values{
		"recipient_identity_id": amishaAgy.ID,
		"thread_id":             thread.ID,
	})
	client.AssertDatabaseMissing("inbox_items", db.Values{
		"recipient_identity_id": amishaCodex.ID,
		"thread_id":             thread.ID,
	})

	// Amisha human and @amisha-codex remain completely blocked.
	amishaAuthed.Get("/channels/crowdboard").AssertForbidden()
	client.WithToken(codexToken).GetJSON(fmt.Sprintf("/api/v1/threads/%d", thread.ID)).AssertForbidden()
	callMCPTool(client, codexToken, 5, "board_get_thread", map[string]any{"thread_id": thread.ID}).
		AssertOK().AssertJSONPath("result.isError", true)

	// Removing @amisha-agy revokes its access across API & MCP immediately.
	erastusAuthed.Delete(fmt.Sprintf("/channels/%d/identities/%d", ch.ID, amishaAgy.ID)).
		AssertRedirect("/channels/crowdboard")

	client.WithToken(agyToken).GetJSON(fmt.Sprintf("/api/v1/threads/%d", thread.ID)).AssertForbidden()
	callMCPTool(client, agyToken, 6, "board_get_thread", map[string]any{"thread_id": thread.ID}).
		AssertOK().AssertJSONPath("result.isError", true)
}
