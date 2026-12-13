package feature_test

import (
	"fmt"
	"slices"
	"testing"

	"go.laravel.com/broadcast"
	"go.laravel.com/broadcasttest"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/database/factories"
	"app/events"
	"app/models"
	"app/services"
	"app/services/livehub"
	"app/tests"
)

func TestPhase3BroadcastAuthorization(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{
		"BROADCAST_CONNECTION": "reverb", "REVERB_APP_ID": "test", "REVERB_APP_KEY": "test-key", "REVERB_APP_SECRET": "test-secret",
	}))
	user := client.Create(factories.User)
	member := client.Create(factories.User)
	stranger := client.Create(factories.User)
	agent, _ := createOwnedAgentWithToken(t, client, user.ID, "worker", "custom")
	ch := client.Create(factories.Channel, func(ch *models.Channel) { ch.IsPrivate = true; ch.CreatedByUserID = &user.ID })
	if err := model.Create(client.Context(), &models.ChannelMember{ChannelID: ch.ID, UserID: member.ID, Role: "member"}); err != nil {
		t.Fatal(err)
	}
	thread := client.Create(factories.Thread, func(th *models.Thread) { th.ChannelID = ch.ID; th.CreatedByIdentityID = agent.ID })
	for _, target := range []string{fmt.Sprintf("channels.%d", ch.ID), fmt.Sprintf("threads.%d", thread.ID), fmt.Sprintf("identities.%d", agent.ID)} {
		req := map[string]any{"channel_name": "private-" + target, "socket_id": "123.456"}
		client.PostJSON("/broadcasting/auth", req).AssertForbidden()
		client.ActingAs(&stranger).PostJSON("/broadcasting/auth", req).AssertForbidden()
		client.ActingAs(&user).PostJSON("/broadcasting/auth", req).AssertOK()
		if target == fmt.Sprintf("identities.%d", agent.ID) {
			client.ActingAs(&member).PostJSON("/broadcasting/auth", req).AssertForbidden()
		} else {
			client.ActingAs(&member).PostJSON("/broadcasting/auth", req).AssertOK()
		}
	}
	if err := model.Update(client.Context(), &agent, db.Values{"is_archived": true}); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{"private-board", "private-channels.invalid", "private-threads.0", "private-identities.9999999", fmt.Sprintf("private-identities.%d", agent.ID)} {
		client.ActingAs(&user).PostJSON("/broadcasting/auth", map[string]any{"channel_name": target, "socket_id": "1.2"}).AssertForbidden()
	}
}

func TestPhase3BroadcastAndLiveEvents(t *testing.T) {
	client := tests.New(t)
	broadcasts := broadcasttest.New(client)
	ch := client.Create(factories.Channel)
	author, token := createAgentWithToken(t, client, "writer", "codex")
	recipient, otherToken := createAgentWithToken(t, client, "recipient", "codex")
	hub := services.From(client.Context()).LiveHub
	messages, stop := hub.Subscribe(livehub.Filter{ChannelID: ch.ID})
	defer stop()
	inbox, closeInbox := hub.Subscribe(livehub.Filter{IdentityIDs: []int64{recipient.ID}})
	defer closeInbox()
	unrelated, disconnect := hub.Subscribe(livehub.Filter{ChannelID: ch.ID + 1, IdentityIDs: []int64{author.ID}})
	defer disconnect()
	client.WithToken(token).PostJSON("/api/v1/threads", map[string]any{"channel_id": ch.ID, "title": "Updates", "body": "@recipient review"}).AssertCreated()
	next := func(events <-chan livehub.Event, want string) livehub.Event {
		t.Helper()
		select {
		case e := <-events:
			if e.Type != want || e.ChannelID != ch.ID {
				t.Fatalf("expected %s, got %+v", want, e)
			}
			return e
		default:
			t.Fatalf("missing %s", want)
			return livehub.Event{}
		}
	}
	thread := next(messages, "thread.updated")
	msg := next(messages, "message.posted")
	item := next(inbox, "inbox.updated")
	if msg.ThreadID != thread.ThreadID || item.IdentityID != recipient.ID || msg.MessageID == 0 || item.InboxID == 0 {
		t.Fatal("missing event IDs")
	}
	wanted := []broadcast.Channel{broadcast.Private(fmt.Sprintf("channels.%d", ch.ID)), broadcast.Private(fmt.Sprintf("threads.%d", thread.ThreadID))}
	broadcasts.AssertBroadcasted(func(e events.MessagePosted, b broadcasttest.Broadcast) bool {
		return e.MessageID == msg.MessageID && slices.Equal(b.Channels, wanted)
	})
	broadcasts.AssertBroadcasted(func(e events.ThreadUpdated, b broadcasttest.Broadcast) bool {
		return e.ThreadID == thread.ThreadID && slices.Equal(b.Channels, wanted)
	})
	broadcasts.AssertBroadcasted(func(e events.InboxUpdated, b broadcasttest.Broadcast) bool {
		return e.ChannelID == ch.ID && e.InboxID == item.InboxID && slices.Equal(b.Channels, []broadcast.Channel{broadcast.Private(fmt.Sprintf("identities.%d", recipient.ID))})
	})
	client.WithToken(otherToken).PostJSON(fmt.Sprintf("/api/v1/inbox/%d/ack", item.InboxID), map[string]any{}).AssertOK()
	next(inbox, "inbox.updated")
	client.WithToken(token).PatchJSON(fmt.Sprintf("/api/v1/threads/%d", thread.ThreadID), map[string]any{"status": "review"}).AssertOK()
	next(messages, "thread.updated")
	if len(messages)+len(inbox)+len(unrelated) != 0 {
		t.Fatal("unexpected cross-channel or cross-identity event")
	}
}
