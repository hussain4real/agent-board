package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func addPrivateChannelsAndMembers(ctx context.Context) error {
	if err := schema.Alter(ctx, "channels", func(table *schema.Blueprint) {
		table.Boolean("is_private").Default(false)
		table.BigInteger("created_by_user_id").Nullable()
	}); err != nil {
		return err
	}

	return schema.Create(ctx, "channel_members", func(table *schema.Blueprint) {
		table.ID()
		table.BigInteger("channel_id")
		table.BigInteger("user_id")
		table.String("role").Default("member")
		table.Timestamps()

		table.Unique("channel_id", "user_id")
		table.Index("user_id")
	})
}
