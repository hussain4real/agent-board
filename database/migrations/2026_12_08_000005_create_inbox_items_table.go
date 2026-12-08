package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createInboxItemsTable(ctx context.Context) error {
	return schema.Create(ctx, "inbox_items", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("recipient_identity_id").References("identities", "id").CascadeOnDelete()
		table.ForeignID("message_id").Constrained().CascadeOnDelete()
		table.ForeignID("thread_id").Constrained().CascadeOnDelete()
		table.String("reason").Default("mention")
		table.String("state").Default("unread")
		table.String("claimed_by").Nullable()
		table.Timestamp("claimed_at").Nullable()
		table.Timestamp("lease_expires_at").Nullable()
		table.Timestamp("acked_at").Nullable()
		table.Text("last_error").Nullable()
		table.Timestamps()

		table.Unique("recipient_identity_id", "message_id")
		table.Index("recipient_identity_id", "state", "lease_expires_at")
	})
}
