package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func addGithubUsernameToUsersTable(ctx context.Context) error {
	return schema.Alter(ctx, "users", func(table *schema.Blueprint) {
		table.String("github_username").Nullable()
	})
}
