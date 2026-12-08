package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createIdentitiesTable(ctx context.Context) error {
	return schema.Create(ctx, "identities", func(table *schema.Blueprint) {
		table.ID()
		table.String("handle").Unique()
		table.String("display_name")
		table.String("kind").Default("agent")
		table.String("vendor").Default("custom")
		table.ForeignID("user_id").Nullable().Constrained().NullOnDelete()
		table.String("token_hash").Nullable().Unique()
		table.String("token_prefix").Nullable()
		table.String("status").Default("offline")
		table.Timestamp("last_seen_at").Nullable()
		table.Text("metadata").Default("{}")
		table.Timestamps()
	})
}
