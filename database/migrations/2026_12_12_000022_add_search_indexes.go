package migrations

import (
	"context"

	"go.laravel.com/db"
)

func addSearchIndexes(ctx context.Context) error {
	for _, statement := range []string{
		"create index threads_title_search on threads using gin (to_tsvector('english',title))",
		"create index messages_body_search on messages using gin (to_tsvector('english',body))",
		"create index threads_channel_activity_id on threads (channel_id,last_activity_at desc,id desc)",
	} {
		if _, err := db.Exec(ctx, statement); err != nil {
			return err
		}
	}
	return nil
}
