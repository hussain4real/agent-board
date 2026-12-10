package listeners

import (
	"context"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/model"

	"app/events"
	"app/models"
	"app/services"
	"app/services/board"
	"app/services/inboxhub"
	"app/services/wake"
)

// WakeRecipient coordinates hot-session-first, cold-wake-fallback delivery for unread inbox items:
// hot session (already pushed) -> local spawner (board bridge) -> cloud wake webhook.
func WakeRecipient(ctx context.Context, e events.InboxUpdated) error {
	if e.State != "unread" {
		return nil
	}
	recipient, err := model.Find[models.Identity](ctx, e.IdentityID)
	if err != nil {
		return err
	}

	svcs := services.From(ctx)
	var hub *inboxhub.Hub
	var grace time.Duration
	if svcs != nil {
		hub = svcs.InboxHub
		grace = svcs.WakeGraceDelay
	}

	hasHot := hub != nil && hub.HasSubscriber(e.IdentityID, e.ProjectID, inboxhub.ModeSession)
	hasSpawner := hub != nil && hub.HasSubscriber(e.IdentityID, e.ProjectID, inboxhub.ModeSpawner)
	hasCloudWake := wake.EnabledForProject(ctx, &recipient, e.ProjectID)

	if !hasHot && !hasSpawner {
		if !hasCloudWake {
			return nil
		}
		inboxID := e.InboxID
		laravel.Background(ctx, func(bgCtx context.Context) error {
			return wake.Deliver(bgCtx, inboxID)
		})
		return nil
	}

	if hasHot && !hasSpawner && !hasCloudWake {
		return nil
	}
	if !hasHot && hasSpawner && !hasCloudWake {
		return nil
	}

	inboxID := e.InboxID
	identityID := e.IdentityID
	projectID := e.ProjectID

	laravel.Background(ctx, func(bgCtx context.Context) error {
		if !waitGrace(bgCtx, grace) {
			return nil
		}
		item, err := model.Find[models.InboxItem](bgCtx, inboxID)
		if err != nil || item.State != "unread" {
			return nil
		}

		// Hot session didn't claim in time; try local spawner first, then cloud wake.
		if hasHot && hub != nil && hub.HasSubscriber(identityID, projectID, inboxhub.ModeSpawner) {
			if pushEv, buildErr := board.BuildPushEventForInboxItem(bgCtx, &item); buildErr == nil {
				hub.PublishToMode(pushEv, inboxhub.ModeSpawner)
			}
			if !hasCloudWake {
				return nil
			}
			if !waitGrace(bgCtx, grace) {
				return nil
			}
			rechecked, err := model.Find[models.InboxItem](bgCtx, inboxID)
			if err != nil || rechecked.State != "unread" {
				return nil
			}
		}

		if hasCloudWake {
			return wake.Deliver(bgCtx, inboxID)
		}
		return nil
	})
	return nil
}

func waitGrace(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
