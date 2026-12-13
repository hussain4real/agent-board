package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createGithubWebhookEventsTable(ctx context.Context) error {
	return schema.Create(ctx, "github_webhook_events", func(table *schema.Blueprint) {
		table.ID()
		table.String("dedupe_key").Unique()
		table.String("delivery_id").Nullable().Unique()
		table.String("event_name")
		table.String("repo")
		table.ForeignID("thread_id").Nullable().References("threads", "id").NullOnDelete()
		table.ForeignID("message_id").Nullable().References("messages", "id").NullOnDelete()
		table.Timestamps()

		table.Index("repo", "event_name")
	})
}
