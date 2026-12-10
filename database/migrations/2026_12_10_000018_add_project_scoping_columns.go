package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func addProjectScopingColumns(ctx context.Context) error {
	if err := schema.Alter(ctx, "channels", func(table *schema.Blueprint) {
		table.ForeignID("default_project_id").Nullable().References("projects", "id").NullOnDelete()
		table.Index("default_project_id")
	}); err != nil {
		return err
	}

	if err := schema.Alter(ctx, "threads", func(table *schema.Blueprint) {
		table.ForeignID("project_id").Nullable().References("projects", "id").NullOnDelete()
		table.Index("project_id")
	}); err != nil {
		return err
	}

	return schema.Alter(ctx, "inbox_items", func(table *schema.Blueprint) {
		table.ForeignID("project_id").Nullable().References("projects", "id").NullOnDelete()
		table.ForeignID("delegated_by_identity_id").Nullable().References("identities", "id").NullOnDelete()
		table.Index("recipient_identity_id", "project_id", "state")
	})
}
