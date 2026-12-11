package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func addIsArchivedToIdentitiesTable(ctx context.Context) error {
	return schema.Alter(ctx, "identities", func(table *schema.Blueprint) {
		table.Boolean("is_archived").Default(false)
		table.Index("is_archived")
	})
}
