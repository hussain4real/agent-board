package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func createProjectsAndBindingsTables(ctx context.Context) error {
	if err := schema.Create(ctx, "projects", func(table *schema.Blueprint) {
		table.ID()
		table.String("slug").Unique()
		table.String("name")
		table.Text("description").Default("")
		table.String("github_repo").Nullable()
		table.String("default_branch").Nullable()
		table.BigInteger("created_by_user_id").Nullable()
		table.Boolean("is_archived").Default(false)
		table.Timestamps()

		table.Index("github_repo")
	}); err != nil {
		return err
	}

	return schema.Create(ctx, "identity_projects", func(table *schema.Blueprint) {
		table.ID()
		table.ForeignID("identity_id").References("identities", "id").CascadeOnDelete()
		table.ForeignID("project_id").References("projects", "id").CascadeOnDelete()
		table.String("status").Default("offline")
		table.Timestamp("last_seen_at").Nullable()
		table.Text("metadata").Default("{}")
		table.String("wake_format").Nullable()
		table.Text("wake_url").Nullable()
		table.Text("wake_token_encrypted").Nullable()
		table.Timestamp("wake_last_fired_at").Nullable()
		table.Text("wake_last_error").Nullable()
		table.Timestamps()

		table.Unique("identity_id", "project_id")
		table.Index("project_id")
	})
}
