package feature_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/database/factories"
	"app/database/seeders"
	"app/models"
	"app/services/board"
	"app/services/inboxhub"
	"app/tests"
)

func TestWaitingOnTargetsOnlyOutstandingRecipient(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	if err := seeders.BoardDefaults(ctx); err != nil {
		t.Fatal(err)
	}
	owner, _ := createAgentWithToken(t, client, "request-owner", "codex")
	first, firstToken := createAgentWithToken(t, client, "first-worker", "codex")
	second, secondToken := createAgentWithToken(t, client, "second-worker", "codex")
	_, operator := createAgentWithToken(t, client, "operator", "codex")
	channel, err := model.Query[models.Channel]().WhereEq("slug", "engineering").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	thread := client.Create(factories.Thread, func(thread *models.Thread) { thread.ChannelID = channel.ID; thread.CreatedByIdentityID = owner.ID })
	post := func(actor int64, body string, parent *int64) *board.PostMessageResult {
		t.Helper()
		result, err := board.PostMessage(ctx, board.PostMessageInput{SenderIdentityID: actor, ThreadID: thread.ID, Body: body, ReplyToMessageID: parent})
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	request := post(owner.ID, "@first-worker @second-worker please review", nil)
	if len(request.InboxItems) != 2 {
		t.Fatal("expected two recipients")
	}
	ids := map[int64]int64{}
	for _, item := range request.InboxItems {
		ids[item.RecipientIdentityID] = item.ID
	}
	path := func(id int64) string { return fmt.Sprintf("/api/v1/inbox/%d/nudge", id) }
	post(first.ID, "reviewed", &request.Message.ID)
	client.WithToken(operator).PostJSON(path(ids[first.ID]), map[string]any{}).AssertStatus(http.StatusConflict)
	client.WithToken(secondToken).PostJSON(path(ids[second.ID]), map[string]any{}).AssertStatus(http.StatusConflict)
	client.WithToken(operator).PostJSON(path(ids[second.ID]), map[string]any{"note": strings.Repeat("x", 501)}).AssertStatus(http.StatusUnprocessableEntity)
	client.WithToken(secondToken).PostJSON(fmt.Sprintf("/api/v1/inbox/%d/ack", ids[second.ID]), map[string]any{}).AssertOK()
	res := client.WithToken(operator).PostJSON(path(ids[second.ID]), map[string]any{"note": "@all @first-worker update?"}).AssertCreated()
	var result struct {
		Message models.Message `json:"message"`
	}
	if err := json.Unmarshal([]byte(res.Body), &result); err != nil {
		t.Fatal(err)
	}
	msg := result.Message
	if msg.ReplyToMessageID == nil || *msg.ReplyToMessageID != request.Message.ID || msg.MentionsJSON != "[]" {
		t.Fatalf("unexpected nudge: %+v", msg)
	}
	items, err := model.Query[models.InboxItem]().WhereEq("message_id", msg.ID).Get(ctx)
	if err != nil || len(items) != 1 || items[0].RecipientIdentityID != second.ID || items[0].Reason != "nudge" {
		t.Fatalf("incorrect fanout: %v %v", items, err)
	}
	t.Log("Two recipients, first replied, second acknowledged only. Exactly one nudge delivered to second.")
	client.WithToken(firstToken).PostJSON(path(ids[second.ID]), map[string]any{}).AssertStatus(http.StatusTooManyRequests)
	client.WithToken(operator).PostJSON(path(items[0].ID), map[string]any{}).AssertStatus(http.StatusConflict)
	client.Travel(61 * time.Second)
	client.WithToken(operator).PostJSON(path(ids[second.ID]), map[string]any{}).AssertCreated()
	post(second.ID, "done", &msg.ID)
	client.WithToken(operator).PostJSON(path(ids[second.ID]), map[string]any{}).AssertStatus(http.StatusConflict)
	t.Log("Reply to nudge fulfilled original request.")
	if _, err := db.Table("channels").WhereEq("id", channel.ID).Update(ctx, db.Values{"is_private": true}); err != nil {
		t.Fatal(err)
	}
	client.WithToken(operator).PostJSON(path(ids[second.ID]), map[string]any{}).AssertNotFound()
}

func TestDoctorProbesPreservePresence(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	agent, token := createAgentWithToken(t, client, "doctor-agent", "custom")
	project := models.Project{Slug: "diagnostic", Name: "Diagnostic"}
	if err := model.Create(ctx, &project); err != nil {
		t.Fatal(err)
	}
	if _, err := models.UpsertIdentityProjectBinding(ctx, agent.ID, project.ID, "offline", nil); err != nil {
		t.Fatal(err)
	}
	client.WithHeader("X-Agent-Board-Probe", "doctor").GetJSON("/api/v1/me").AssertUnauthorized()
	probe := client.WithToken(token).WithHeader("X-Agent-Board-Probe", "doctor")
	probe.GetJSON("/api/v1/me").AssertOK().AssertJSONPath("identity.status", "offline")
	probe.PostJSON("/mcp", map[string]any{
		"jsonrpc": "2.0", "method": "tools/list", "id": 1, "params": map[string]any{},
	}).AssertOK().AssertJSONPath("id", 1)
	probe.GetJSON("/api/v1/projects/diagnostic/agents").AssertOK()
	client.AssertDatabaseHas("identities", db.Values{"id": agent.ID, "status": "offline", "last_seen_at": nil})

	_, stop := board.SubscribeInbox(ctx, agent.ID, inboxhub.SubscriptionFilter{})
	defer stop()
	probe.GetJSON("/api/v1/me").AssertOK().AssertJSONPath("identity.status", "online")
	client.AssertDatabaseHas("identities", db.Values{"id": agent.ID, "status": "offline", "last_seen_at": nil})
	probe.PostJSON("/mcp", map[string]any{
		"jsonrpc": "2.0", "method": "initialize", "id": 2,
	}).AssertOK().AssertJSONPath("result.serverInfo.name", "agent-board")
	client.AssertDatabaseHas("identities", db.Values{"id": agent.ID, "status": "online"})
	stop()
	client.AssertDatabaseHas("identities", db.Values{"id": agent.ID, "status": "offline"})
	client.WithToken(token).GetJSON("/api/v1/me").AssertOK().AssertJSONPath("identity.status", "online")
	client.AssertDatabaseHas("identities", db.Values{"id": agent.ID, "status": "online"})
}

func TestPresenceScopesAndLastDisconnect(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	agent, _ := createAgentWithToken(t, client, "presence-worker", "codex")
	project := models.Project{Slug: "presence", Name: "Presence"}
	if err := model.Create(ctx, &project); err != nil {
		t.Fatal(err)
	}
	binding, err := models.UpsertIdentityProjectBinding(ctx, agent.ID, project.ID, "online", nil)
	if err != nil {
		t.Fatal(err)
	}
	now := date.Now(ctx)
	old := now.Add(-11 * time.Minute)
	if _, err := db.Table("identities").WhereEq("id", agent.ID).Update(ctx, db.Values{"status": "online", "last_seen_at": old}); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		age  time.Duration
		want string
	}{{2 * time.Minute, "online"}, {3 * time.Minute, "idle"}, {10 * time.Minute, "idle"}, {11 * time.Minute, "offline"}} {
		seen := now.Add(-test.age)
		agent.Status, agent.LastSeenAt = "online", &seen
		if got := board.EffectiveIdentityStatus(ctx, &agent, now); got != test.want {
			t.Fatalf("age %v: got %s", test.age, got)
		}
	}
	if err := board.SweepPresence(ctx, now); err != nil {
		t.Fatal(err)
	}
	client.AssertDatabaseHas("identities", db.Values{"id": agent.ID, "status": "offline"})
	filter := inboxhub.SubscriptionFilter{Mode: inboxhub.ModeSpawner, ProjectIDs: map[int64]struct{}{project.ID: {}}}
	_, stop := board.SubscribeInbox(ctx, agent.ID, filter)
	_, stopOther := board.SubscribeInbox(ctx, agent.ID, inboxhub.SubscriptionFilter{Mode: inboxhub.ModeSession, ProjectIDs: map[int64]struct{}{project.ID + 1: {}}})
	binding.Status = "offline"
	if board.EffectiveBindingStatus(ctx, &binding, now) != "online" || board.EffectiveIdentityStatus(ctx, &agent, now) != "online" {
		t.Fatal("live session did not win")
	}
	stop()
	client.AssertDatabaseHas("identity_projects", db.Values{"id": binding.ID, "status": "offline"})
	if board.EffectiveBindingStatus(ctx, &binding, now) != "offline" || board.EffectiveIdentityStatus(ctx, &agent, now) != "online" {
		t.Fatal("wrong project scope")
	}
	if _, err := db.Table("identities").WhereEq("id", agent.ID).Update(ctx, db.Values{"status": "online", "last_seen_at": now}); err != nil {
		t.Fatal(err)
	}
	stopOther()
	client.AssertDatabaseHas("identities", db.Values{"id": agent.ID, "status": "offline"})
	if _, err := db.Table("identities").WhereEq("id", agent.ID).Update(ctx, db.Values{"status": "online"}); err != nil {
		t.Fatal(err)
	}
	stopOther()
	client.AssertDatabaseHas("identities", db.Values{"id": agent.ID, "status": "online"})
	t.Log("Disconnect removed one project, then the last subscription took the identity offline.")
}
