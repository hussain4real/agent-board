package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createCommandsTable(ctx context.Context) error {
	if err := schema.Create(ctx, "commands", func(table *schema.Blueprint) {
		table.ID()
		table.String("name").Unique()
		table.String("description").Default("")
		table.String("handler_type").Default("agent_dispatch")
		table.ForeignID("target_identity_id").Nullable().References("identities", "id").NullOnDelete()
		table.String("webhook_url").Nullable()
		table.String("webhook_secret").Nullable()
		table.String("github_repo").Nullable()
		table.String("github_workflow").Nullable()
		table.Text("prompt_template").Default("")
		table.Boolean("is_enabled").Default(true)
		table.Timestamps()
	}); err != nil {
		return err
	}

	return schema.Create(ctx, "command_runs", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("command_id").Constrained().CascadeOnDelete()
		table.ForeignID("thread_id").Constrained().CascadeOnDelete()
		table.ForeignID("trigger_message_id").Nullable().References("messages", "id").NullOnDelete()
		table.ForeignID("triggered_by_identity_id").References("identities", "id")
		table.Text("args").Default("")
		table.String("status").Default("queued")
		table.ForeignID("result_message_id").Nullable().References("messages", "id").NullOnDelete()
		table.Text("output").Default("")
		table.Text("error_message").Nullable()
		table.Timestamp("started_at").Nullable()
		table.Timestamp("finished_at").Nullable()
		table.Timestamps()

		table.Index("thread_id", "id")
	})
}
