package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createGithubIntegrationsTable(ctx context.Context) error {
	return schema.Create(ctx, "github_integrations", func(table *schema.Blueprint) {
		table.ID()
		table.String("repo").Unique()
		table.ForeignID("default_channel_id").References("channels", "id").CascadeOnDelete()
		table.String("webhook_secret").Nullable()
		table.Boolean("sync_issues").Default(true)
		table.Boolean("sync_comments").Default(true)
		table.Boolean("push_handoffs_only").Default(true)
		table.Timestamps()
	})
}
