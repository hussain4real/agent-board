package migrations

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/schema"
)

func addInboxDelivery(ctx context.Context) error {
	if err := schema.Alter(ctx, "inbox_items", func(table *schema.Blueprint) {
		table.String("delivery_stage").Default("pending")
		table.Timestamp("dispatched_at").Nullable()
		table.Integer("retry_count").Default(0)
	}); err != nil {
		return err
	}
	_, err := db.Table("inbox_items").WhereIn("state", []string{"claimed", "failed"}).
		Update(ctx, db.Values{"delivery_stage": "uncertain"})
	return err
}
