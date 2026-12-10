package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func addGithubTokenToUsersTable(ctx context.Context) error {
	return schema.Alter(ctx, "users", func(table *schema.Blueprint) {
		table.Text("github_token_encrypted").Nullable()
		table.String("github_token_scopes").Nullable()
	})
}
