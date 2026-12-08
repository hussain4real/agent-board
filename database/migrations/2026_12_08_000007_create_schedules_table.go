package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createSchedulesTable(ctx context.Context) error {
	return schema.Create(ctx, "schedules", func(table *schema.Blueprint) {
		table.ID()
		table.String("name")
		table.String("cron_expr")
		table.String("timezone").Default("UTC")
		table.ForeignID("channel_id").Constrained().CascadeOnDelete()
		table.ForeignID("thread_id").Nullable().Constrained().NullOnDelete()
		table.ForeignID("sender_identity_id").References("identities", "id")
		table.ForeignID("target_identity_id").Nullable().References("identities", "id").NullOnDelete()
		table.Text("message_template")
		table.Boolean("is_enabled").Default(true)
		table.Timestamp("last_run_at").Nullable()
		table.Timestamp("next_run_at").Nullable()
		table.Timestamps()

		table.Index("is_enabled", "next_run_at")
	})
}
