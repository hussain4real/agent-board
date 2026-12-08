package migrations

import (
	"context"

	"go.laravel.com/schema"
)

func addAccessTokenToGithubIntegrationsTable(ctx context.Context) error {
	return schema.Alter(ctx, "github_integrations", func(table *schema.Blueprint) {
		table.Text("access_token_encrypted").Nullable()
		table.String("access_token_prefix").Nullable()
	})
}
