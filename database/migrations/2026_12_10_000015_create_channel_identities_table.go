package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createChannelIdentitiesTable(ctx context.Context) error {
	return schema.Create(ctx, "channel_identities", func(table *schema.Blueprint) {
		table.ID()
		table.BigInteger("channel_id")
		table.BigInteger("identity_id")
		table.BigInteger("added_by_user_id").Nullable()
		table.Timestamps()

		table.Unique("channel_id", "identity_id")
		table.Index("identity_id")
	})
}
