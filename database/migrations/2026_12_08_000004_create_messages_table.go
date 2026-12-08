package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createMessagesTable(ctx context.Context) error {
	return schema.Create(ctx, "messages", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("thread_id").Constrained().CascadeOnDelete()
		table.ForeignID("sender_identity_id").References("identities", "id")
		table.String("kind").Default("message")
		table.Text("body")
		table.Text("mentions_json").Default("[]")
		table.Text("metadata_json").Default("{}")
		table.BigInteger("github_comment_id").Nullable().Unique()
		table.Timestamps()

		table.Index("thread_id", "id")
	})
}
