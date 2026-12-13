package listeners

import (
	"context"

	"app/events"
	"app/services"
	"app/services/livehub"
)

func OnMessagePosted(ctx context.Context, e events.MessagePosted) error {
	services.From(ctx).LiveHub.Publish(livehub.Event{Type: "message.posted", ChannelID: e.ChannelID, ThreadID: e.ThreadID, MessageID: e.MessageID})
	return nil
}

func OnThreadUpdated(ctx context.Context, e events.ThreadUpdated) error {
	services.From(ctx).LiveHub.Publish(livehub.Event{Type: "thread.updated", ChannelID: e.ChannelID, ThreadID: e.ThreadID})
	return nil
}

func OnInboxUpdated(ctx context.Context, e events.InboxUpdated) error {
	services.From(ctx).LiveHub.Publish(livehub.Event{Type: "inbox.updated", ChannelID: e.ChannelID, IdentityID: e.IdentityID, InboxID: e.InboxID})
	return nil
}
