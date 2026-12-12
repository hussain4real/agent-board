package board

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/event"

	"app/events"
	"app/models"
)

func NotifyThreadUpdated(ctx context.Context, thread *models.Thread) {
	_ = event.Dispatch(ctx, events.ThreadUpdated{ThreadID: thread.ID, ChannelID: thread.ChannelID, Status: thread.Status})
}

func notifyInboxUpdated(ctx context.Context, item models.InboxItem) {
	channelID, err := db.SelectOne[int64](ctx, "select channel_id from threads where id=?", item.ThreadID)
	if err == nil {
		dispatchInboxUpdate(ctx, item, channelID)
	}
}

func dispatchInboxUpdate(ctx context.Context, item models.InboxItem, channelID int64) {
	_ = event.Dispatch(ctx, events.InboxUpdated{ChannelID: channelID, IdentityID: item.RecipientIdentityID, InboxID: item.ID, ProjectID: item.ProjectID, State: item.State})
}
