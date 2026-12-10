package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func addWakeWebhookToIdentitiesTable(ctx context.Context) error {
	return schema.Alter(ctx, "identities", func(table *schema.Blueprint) {
		table.String("wake_format").Nullable()
		table.Text("wake_url").Nullable()
		table.Text("wake_token_encrypted").Nullable()
		table.Timestamp("wake_last_fired_at").Nullable()
		table.Text("wake_last_error").Nullable()
	})
}
