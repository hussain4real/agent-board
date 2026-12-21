package board

import (
	"context"

	"go.laravel.com/date"
	"go.laravel.com/model"

	"app/models"
	"app/services"
	"app/services/inboxhub"
)

const inboxPageSize = 50

// SpawnerReconciler scans one page per keepalive. Keep the startup floor fixed:
// a newer live event can arrive before an older transaction commits.
func SpawnerReconciler(actor *models.Identity, floor int64, projectIDs []int64) inboxhub.Reconcile {
	var cursor int64
	return func(ctx context.Context, sent map[int64]int) ([]inboxhub.InboxPushEvent, error) {
		items, err := unreadInbox(actor.ID, projectIDs).
			WhereEq("delivery_stage", "pending").
			Where("id", ">", cursor).
			WhereGroup(func(q *model.Builder[models.InboxItem]) *model.Builder[models.InboxItem] {
				return q.Where("id", ">", floor).OrWhere("retry_count", ">", 0)
			}).Get(ctx)
		if err != nil {
			return nil, err
		}
		var next int64
		if len(items) == inboxPageSize {
			next = items[len(items)-1].ID
		}
		unseen := items[:0]
		for _, item := range items {
			if attempt, ok := sent[item.ID]; !ok || attempt < item.RetryCount {
				unseen = append(unseen, item)
			}
		}
		events, err := inboxPushEvents(ctx, actor, unseen)
		if err != nil {
			return nil, err
		}
		cursor = next
		return ReadyForSpawner(ctx, actor.ID, events), nil
	}
}

// ReadyForSpawner preserves the hot session's first chance on both catch-up paths.
func ReadyForSpawner(ctx context.Context, identityID int64, events []inboxhub.InboxPushEvent) []inboxhub.InboxPushEvent {
	svcs := services.From(ctx)
	if svcs == nil || svcs.InboxHub == nil || svcs.WakeGraceDelay <= 0 {
		return events
	}
	now := date.Now(ctx).UTC()
	ready := events[:0]
	for _, ev := range events {
		if now.Sub(ev.CreatedAt) < svcs.WakeGraceDelay && svcs.InboxHub.HasSubscriber(identityID, ev.ProjectID, inboxhub.ModeSession) {
			continue
		}
		ready = append(ready, ev)
	}
	return ready
}
