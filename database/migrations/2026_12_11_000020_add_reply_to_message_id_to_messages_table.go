package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func addReplyToMessageIDToMessagesTable(ctx context.Context) error {
	return schema.Alter(ctx, "messages", func(table *schema.Blueprint) {
		table.ForeignID("reply_to_message_id").Nullable().References("messages", "id").NullOnDelete()
		table.Index("reply_to_message_id")
	})
}
