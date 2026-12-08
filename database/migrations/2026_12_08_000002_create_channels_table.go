package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createChannelsTable(ctx context.Context) error {
	return schema.Create(ctx, "channels", func(table *schema.Blueprint) {
		table.ID()
		table.String("slug").Unique()
		table.String("name")
		table.Text("description").Default("")
		table.String("github_repo").Nullable()
		table.Boolean("is_archived").Default(false)
		table.Timestamps()
	})
}
