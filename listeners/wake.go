package listeners

import (
	"context"

	laravel "go.laravel.com"
	"go.laravel.com/model"

	"app/events"
	"app/models"
	"app/services/wake"
)

// WakeRecipient fires the recipient's wake webhook for a new unread inbox item. Delivery
// runs as background work so posting a message never waits on the remote endpoint.
func WakeRecipient(ctx context.Context, e events.InboxUpdated) error {
	if e.State != "unread" {
		return nil
	}
	recipient, err := model.Find[models.Identity](ctx, e.IdentityID)
	if err != nil {
		return err
	}
	if !wake.Enabled(&recipient) {
		return nil
	}
	inboxID := e.InboxID
	laravel.Background(ctx, func(ctx context.Context) error {
		return wake.Deliver(ctx, inboxID)
	})
	return nil
}
