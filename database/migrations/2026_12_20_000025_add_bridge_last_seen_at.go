package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func addBridgeLastSeenAt(ctx context.Context) error {
	return schema.Alter(ctx, "identities", func(table *schema.Blueprint) {
		table.Timestamp("bridge_last_seen_at").Nullable()
	})
}
