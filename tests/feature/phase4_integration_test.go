package feature_test

import (
	"fmt"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/database/seeders"
	"app/models"
	"app/services/githubsync"
	"app/tests"
)

func TestPhase4GitHubMultiThreadFailureAndReplay(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	if err := seeders.BoardDefaults(ctx); err != nil {
		t.Fatal(err)
	}
	actor, _ := createAgentWithToken(t, client, "build-runner", "codex")
	var ids []int64
	for _, number := range []int64{61, 62} {
		th := engineeringThread(t, client, actor.ID)
		repo := "acme/board"
		if number == 62 {
			repo = "Acme/Board"
		}
		if err := model.Update(ctx, &th, db.Values{"github_repo": repo, "github_kind": "pr", "github_issue_number": number, "github_sync_enabled": true}); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, th.ID)
	}
	raw := []byte(`{"action":"completed","repository":{"full_name":"acme/board"},"check_run":{"id":901,"conclusion":"failure","name":"build","output":{"summary":"Failed step @build-runner check"},"pull_requests":[{"number":61},{"number":62}]}}`)
	// Force a write failure on the second PR after the first has been processed.
	if _, err := db.Exec(ctx, fmt.Sprintf("alter table messages add constraint test_ci_failure check (thread_id <> %d)", ids[1])); err != nil {
		t.Fatal(err)
	}
	if _, err := githubsync.HandleWebhookDelivery(ctx, "check_run", "ci-901", raw); err == nil {
		t.Fatal("expected second post to fail")
	}
	client.AssertDatabaseMissing("github_webhook_events", db.Values{"delivery_id": "ci-901"})
	client.AssertDatabaseMissing("messages", db.Values{"thread_id": ids[0]})
	if _, err := db.Exec(ctx, "alter table messages drop constraint test_ci_failure"); err != nil {
		t.Fatal(err)
	}
	for i, delivery := range []string{"ci-901", "ci-901", "ci-901-redelivered"} {
		result, err := githubsync.HandleWebhookDelivery(ctx, "check_run", delivery, raw)
		if err != nil {
			t.Fatal(err)
		}
		if result.Ignored != (i > 0) {
			t.Fatalf("unexpected replay outcome %d: %+v", i, result)
		}
	}
	for _, id := range ids {
		n, err := model.Query[models.Message]().WhereEq("thread_id", id).Count(ctx)
		if err != nil || n != 1 {
			t.Fatalf("thread %d got %d messages after retry, want 1 (err %v)", id, n, err)
		}
	}
	client.AssertDatabaseMissing("inbox_items", db.Values{"recipient_identity_id": actor.ID})
}
