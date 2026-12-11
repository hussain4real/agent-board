package feature_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/database/factories"
	"app/database/seeders"
	"app/models"
	"app/services/board"
	"app/tests"
)

func TestIdentityBearerTokenAuth(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	rawToken, hash, prefix, err := models.GenerateAPIToken()
	if err != nil {
		t.Fatal(err)
	}
	if rawToken == hash || rawToken == "" {
		t.Fatal("expected distinct non-empty raw token and SHA-256 hash")
	}

	identity := models.Identity{
		Handle:      "amisha-claude",
		DisplayName: "Amisha Claude",
		Kind:        "agent",
		Vendor:      "claude-code",
		TokenHash:   &hash,
		TokenPrefix: &prefix,
		Status:      "offline",
		Metadata:    "{}",
	}
	if err := model.Create(ctx, &identity); err != nil {
		t.Fatal(err)
	}

	// Unauthenticated and invalid tokens fail with 401.
	client.GetJSON("/api/v1/me").AssertUnauthorized()
	client.WithToken("ab_invalid_token").GetJSON("/api/v1/me").AssertUnauthorized()

	// Valid bearer token authenticates and updates presence.
	resp := client.WithToken(rawToken).GetJSON("/api/v1/me").AssertOK()
	resp.AssertJSONPath("identity.handle", "amisha-claude")
	resp.AssertJSONPath("unread_count", 0)

	reloaded, err := model.Find[models.Identity](ctx, identity.ID)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Status != "online" || reloaded.LastSeenAt == nil {
		t.Fatalf("expected identity to be marked online, got status=%s last_seen_at=%v", reloaded.Status, reloaded.LastSeenAt)
	}
}

func TestDestroyUnusedAgentHardDeletesAndBlocksNonOwner(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	if err := seeders.BoardDefaults(ctx); err != nil {
		t.Fatal(err)
	}

	owner := client.Create(factories.User)
	stranger := client.Create(factories.User)
	humanIdentity, err := models.EnsureHumanIdentity(ctx, &owner)
	if err != nil {
		t.Fatal(err)
	}

	agent, rawToken := createOwnedAgentWithToken(t, client, owner.ID, "unused-claude", "claude-code")

	proj := models.Project{Slug: "cleanup-proj", Name: "Cleanup Proj", CreatedByUserID: &owner.ID}
	if err := model.Create(ctx, &proj); err != nil {
		t.Fatal(err)
	}
	if _, err := models.UpsertIdentityProjectBinding(ctx, agent.ID, proj.ID, "online", nil); err != nil {
		t.Fatal(err)
	}

	// Non-owner cannot delete another user's agent.
	client.ActingAs(&stranger).Delete(fmt.Sprintf("/identities/%d", agent.ID)).AssertForbidden()

	// Owner cannot remove their own human account identity.
	client.ActingAs(&owner).Delete(fmt.Sprintf("/identities/%d", humanIdentity.ID)).AssertInvalid("identity")
	client.AssertDatabaseHas("identities", db.Values{"id": humanIdentity.ID, "is_archived": false})

	// Owner deleting an unused agent hard-deletes it and its project bindings.
	client.ActingAs(&owner).
		Delete(fmt.Sprintf("/identities/%d", agent.ID)).
		AssertRedirect("/identities")

	client.AssertDatabaseMissing("identities", db.Values{"id": agent.ID})
	client.AssertDatabaseMissing("identity_projects", db.Values{"identity_id": agent.ID})
	client.WithToken(rawToken).GetJSON("/api/v1/me").AssertUnauthorized()
}

func TestDestroyAgentWithHistoryArchivesRevokesAndFiltersEverywhere(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	if err := seeders.BoardDefaults(ctx); err != nil {
		t.Fatal(err)
	}

	owner := client.Create(factories.User)
	humanIdentity, err := models.EnsureHumanIdentity(ctx, &owner)
	if err != nil {
		t.Fatal(err)
	}
	agent, rawToken := createOwnedAgentWithToken(t, client, owner.ID, "history-claude", "claude-code")
	otherAgent, otherToken := createOwnedAgentWithToken(t, client, owner.ID, "active-codex", "codex")

	// Give the agent a cloud wake webhook and historical message + thread assignment.
	configureWake(t, client, &agent, "generic", "https://example.com/wake", "secret-123")

	ch, err := model.Query[models.Channel]().WhereEq("slug", "engineering").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	thread := client.Create(factories.Thread, func(th *models.Thread) {
		th.ChannelID = ch.ID
		th.CreatedByIdentityID = humanIdentity.ID
		th.AssigneeIdentityID = &agent.ID
	})
	if _, err := board.PostMessage(ctx, board.PostMessageInput{
		ThreadID:         thread.ID,
		SenderIdentityID: agent.ID,
		Body:             "Historical reply before removal",
	}); err != nil {
		t.Fatal(err)
	}

	// Owner removes the agent -> archived instead of deleted so history survives.
	client.ActingAs(&owner).
		Delete(fmt.Sprintf("/identities/%d", agent.ID)).
		AssertRedirect("/identities")

	archived, err := model.Find[models.Identity](ctx, agent.ID)
	if err != nil {
		t.Fatalf("expected archived identity row to remain for history: %v", err)
	}
	if !archived.IsArchived || archived.Status != "offline" {
		t.Fatalf("expected is_archived=true status=offline, got is_archived=%v status=%s", archived.IsArchived, archived.Status)
	}
	if archived.TokenHash != nil || archived.TokenPrefix != nil {
		t.Fatalf("expected token hash and prefix revoked, got hash=%v prefix=%v", archived.TokenHash, archived.TokenPrefix)
	}
	if archived.WakeFormat != nil || archived.WakeURL != nil || archived.WakeTokenEncrypted != nil {
		t.Fatalf("expected cloud wake cleared on archive")
	}

	// Thread assignment was cleared, while historical message still exists.
	reloadedThread, err := model.Find[models.Thread](ctx, thread.ID)
	if err != nil {
		t.Fatal(err)
	}
	if reloadedThread.AssigneeIdentityID != nil {
		t.Fatalf("expected thread assignee to be cleared, got %v", *reloadedThread.AssigneeIdentityID)
	}
	client.AssertDatabaseHas("messages", db.Values{"thread_id": thread.ID, "sender_identity_id": agent.ID})

	// Revoked Bearer token can no longer authenticate.
	client.WithToken(rawToken).GetJSON("/api/v1/me").AssertUnauthorized()

	// Archived agent cannot rotate token or re-enable cloud wake.
	client.ActingAs(&owner).Post(fmt.Sprintf("/identities/%d/rotate-token", agent.ID), nil).AssertStatus(http.StatusNotFound)
	client.ActingAs(&owner).PatchJSON(fmt.Sprintf("/identities/%d/wake", agent.ID), map[string]any{
		"format": "generic",
		"url":    "https://example.com/wake",
	}).AssertStatus(http.StatusNotFound)

	// Archived agent is hidden from /api/v1/identities.
	listResp := client.WithToken(otherToken).GetJSON("/api/v1/identities").AssertOK()
	body := string(listResp.Body)
	if strings.Contains(body, `"history-claude"`) {
		t.Fatalf("archived identity should not appear in /api/v1/identities: %s", body)
	}
	if !strings.Contains(body, `"active-codex"`) {
		t.Fatalf("active identity missing from /api/v1/identities: %s", body)
	}

	// @mention and @all skip archived identities; active peer still receives @all.
	if _, err := board.PostMessage(ctx, board.PostMessageInput{
		ThreadID:         thread.ID,
		SenderIdentityID: humanIdentity.ID,
		Body:             "@history-claude @all please check",
	}); err != nil {
		t.Fatal(err)
	}
	client.AssertDatabaseMissing("inbox_items", db.Values{"recipient_identity_id": agent.ID})
	client.AssertDatabaseHas("inbox_items", db.Values{"recipient_identity_id": otherAgent.ID})

	// Delegating to an archived identity fails cleanly.
	client.WithToken(otherToken).PostJSON(fmt.Sprintf("/api/v1/threads/%d/delegate", thread.ID), map[string]any{
		"recipient_handle": "history-claude",
		"body":             "Should not delegate to archived agent",
	}).AssertStatus(http.StatusUnprocessableEntity)
}
