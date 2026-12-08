package migrations

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/schema"
)

func addOwnerUserIDToIdentitiesTable(ctx context.Context) error {
	if err := schema.Alter(ctx, "identities", func(table *schema.Blueprint) {
		table.ForeignID("owner_user_id").Nullable().References("users", "id").NullOnDelete()
	}); err != nil {
		return err
	}

	if _, err := db.Exec(ctx, "UPDATE identities SET owner_user_id = user_id WHERE user_id IS NOT NULL AND owner_user_id IS NULL"); err != nil {
		return err
	}

	var users []struct {
		ID int64 `db:"id"`
	}
	if err := db.Table("users").Select("id").GetInto(ctx, &users); err != nil {
		return err
	}
	if len(users) == 1 {
		if _, err := db.Table("identities").
			WhereEq("kind", "agent").
			WhereNull("owner_user_id").
			Update(ctx, db.Values{"owner_user_id": users[0].ID}); err != nil {
			return err
		}
	}

	return nil
}
