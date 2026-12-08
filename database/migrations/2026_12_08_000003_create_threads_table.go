package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createThreadsTable(ctx context.Context) error {
	return schema.Create(ctx, "threads", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("channel_id").Constrained().CascadeOnDelete()
		table.String("title")
		table.String("status").Default("open")
		table.ForeignID("created_by_identity_id").References("identities", "id")
		table.ForeignID("assignee_identity_id").Nullable().References("identities", "id").NullOnDelete()
		table.String("github_repo").Nullable()
		table.BigInteger("github_issue_number").Nullable()
		table.String("github_kind").Nullable()
		table.String("github_url").Nullable()
		table.Boolean("github_sync_enabled").Default(false)
		table.Timestamp("last_activity_at").UseCurrent()
		table.Timestamps()

		table.Unique("github_repo", "github_issue_number")
		table.Index("channel_id", "last_activity_at")
	})
}
