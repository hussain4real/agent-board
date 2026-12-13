package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createCloudWakes(ctx context.Context) error {
	return schema.Create(ctx, "cloud_wakes", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("inbox_id").References("inbox_items", "id").CascadeOnDelete()
		table.Integer("retry_count")
		table.String("target_hash")
		table.String("state").Default("pending")
		table.Integer("attempts").Default(0)
		table.Timestamp("available_at")
		table.Timestamp("started_at").Nullable()
		table.String("last_error").Nullable()
		table.Unique("inbox_id", "retry_count")
		table.Index("state", "available_at", "id")
	})
}
