package board

import (
	"context"

	"go.laravel.com/date"
	"go.laravel.com/db"

	"app/models"
	"app/services"
	"app/services/inboxhub"
)

// Enqueue in the inbox transaction so a crash before the post-commit listener cannot lose a wake.
func enqueueCloudWakes(ctx context.Context, items []models.InboxItem) error {
	if len(items) == 0 {
		return nil
	}
	ids := make([]int64, len(items))
	for i, item := range items {
		ids[i] = item.ID
	}
	targets, err := db.Select[struct {
		InboxID, RecipientIdentityID int64
		ProjectID                    *int64
		RetryCount                   int
		Format, URL                  string
	}](ctx, `select i.id as inbox_id, i.recipient_identity_id, i.project_id, i.retry_count,
			coalesce(b.wake_format, a.wake_format) as format, coalesce(b.wake_url, a.wake_url) as url
		from inbox_items i join identities a on a.id=i.recipient_identity_id
		left join identity_projects b on b.identity_id=a.id and b.project_id=i.project_id
			and trim(b.wake_url) <> '' and trim(b.wake_format) <> ''
		where i.id in (?) and not a.is_archived and (b.id is not null
			or (trim(a.wake_url) <> '' and trim(a.wake_format) <> ''))`, db.In(ids))
	if err != nil || len(targets) == 0 {
		return err
	}
	now := date.Now(ctx).UTC()
	svcs := services.From(ctx)
	rows := make([]db.Values, 0, len(targets))
	for _, t := range targets {
		due := now
		for _, mode := range []string{inboxhub.ModeSession, inboxhub.ModeSpawner} {
			if svcs != nil && svcs.InboxHub != nil && svcs.InboxHub.HasSubscriber(t.RecipientIdentityID, t.ProjectID, mode) {
				due = due.Add(svcs.WakeGraceDelay)
			}
		}
		rows = append(rows, db.Values{
			"inbox_id": t.InboxID, "retry_count": t.RetryCount, "available_at": due,
			"target_hash": models.WakeTargetHash(t.Format, t.URL),
		})
	}
	return db.Table("cloud_wakes").Insert(ctx, rows...)
}
