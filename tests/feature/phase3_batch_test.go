package feature_test

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/bootstrap"
	"app/database/factories"
	"app/models"
	"app/services"
	"app/services/board"
	"app/services/inboxhub"
	"app/tests"
)

func TestPhase3BindingDeliveryRequiresIdentityAndBinding(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	agent, _ := createAgentWithToken(t, client, "delivery-check", "codex")
	project := client.Create(factories.Project)
	binding := models.IdentityProject{IdentityID: agent.ID, ProjectID: project.ID}
	_, stop := services.From(ctx).InboxHub.Subscribe(agent.ID)
	defer stop()
	if got := board.BindingDeliveryStatus(ctx, &agent, nil); got != board.DeliveryQueuedNoRunner {
		t.Fatalf("missing binding reported %q", got)
	}
	for _, identity := range []*models.Identity{nil, {}} {
		if got := board.BindingDeliveryStatus(ctx, identity, &binding); got != board.DeliveryQueuedNoRunner {
			t.Fatalf("invalid identity reported %q", got)
		}
	}
}

func TestPhase3InboxBatchQueryCounts(t *testing.T) {
	opts := bootstrap.Options()
	var queries atomic.Int64
	opts.QueryListener = func(_ context.Context, q db.ExecutedQuery) { queries.Add(1) }
	client := laraveltest.New(t, opts, laraveltest.RefreshDatabase)
	ctx := client.Context()
	ch := client.Create(factories.Channel)
	project := client.Create(factories.Project)
	author, _ := createAgentWithToken(t, client, "batch-author", "codex")
	recipient, _ := createAgentWithToken(t, client, "batch-recipient", "codex")
	thread := client.Create(factories.Thread, func(th *models.Thread) {
		th.ChannelID = ch.ID
		th.CreatedByIdentityID = author.ID
		th.ProjectID = &project.ID
	})
	var items []models.InboxItem
	for i := range 30 {
		msg := models.Message{ThreadID: thread.ID, SenderIdentityID: author.ID, Body: fmt.Sprint(i), Kind: "message", MentionsJSON: "[]", MetadataJSON: "{}"}
		if err := model.Create(ctx, &msg); err != nil {
			t.Fatal(err)
		}
		items = append(items, models.InboxItem{ThreadID: thread.ID, MessageID: msg.ID, ProjectID: &project.ID, RecipientIdentityID: recipient.ID})
	}
	for _, n := range []int{1, 30} {
		queries.Store(0)
		entries, err := board.HydrateInboxEntries(ctx, items[:n])
		if err != nil {
			t.Fatal(err)
		}
		count := queries.Load()
		t.Logf("%d inbox entries, %d queries", n, count)
		if count < 1 || count > 5 || len(entries) != n {
			t.Fatal("expected at most five queries")
		}
		for i, entry := range entries {
			recent := entry.RecentMessages
			if entry.Message.ID != items[i].MessageID || entry.Sender.ID != author.ID || entry.Project == nil || entry.Project.ID != project.ID || len(recent) != min(i+1, 5) {
				t.Fatalf("incomplete entry %d", i)
			}
			for j, msg := range recent {
				if msg.Sender == nil || msg.Sender.ID != author.ID || msg.Body != fmt.Sprint(i-len(recent)+j+1) {
					t.Fatalf("wrong context for item %d", i)
				}
			}
		}
	}
	queries.Store(0)
	missing := models.InboxItem{ThreadID: thread.ID, MessageID: items[len(items)-1].MessageID + 1}
	_, err := board.HydrateInboxEntries(ctx, []models.InboxItem{missing})
	if !db.IsNotFound(err) || queries.Load() != 1 {
		t.Fatalf("expected missing message after one query, got %v after %d queries", err, queries.Load())
	}

	binding, err := models.UpsertIdentityProjectBinding(ctx, recipient.ID, project.ID, "offline", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := model.Update(ctx, &binding, db.Values{"wake_url": "https://example.test/wake", "wake_format": "custom"}); err != nil {
		t.Fatal(err)
	}
	_, stop := services.From(ctx).InboxHub.SubscribeWithFilter(author.ID, inboxhub.SubscriptionFilter{Mode: inboxhub.ModeSession, ProjectIDs: map[int64]struct{}{project.ID: {}}})
	defer stop()
	identities := []models.Identity{author, recipient}
	queries.Store(0)
	statuses, err := board.ResolveDeliveryStatuses(ctx, identities, []int64{project.ID, project.ID + 1})
	if err != nil {
		t.Fatal(err)
	}
	if n := queries.Load(); n != 1 {
		t.Fatalf("got %d binding queries", n)
	}
	for _, identity := range identities {
		for _, pid := range []int64{0, project.ID, project.ID + 1} {
			var p *int64
			if pid != 0 {
				p = &pid
			}
			key := fmt.Sprintf("%d:%d", identity.ID, pid)
			if got, want := statuses[key], board.ResolveDeliveryStatus(ctx, &identity, p); got != want {
				t.Fatalf("%s got %s want %s", key, got, want)
			}
		}
	}
	if statuses[fmt.Sprintf("%d:%d", recipient.ID, project.ID)] != board.DeliveryCloudWake {
		t.Fatal("missing binding wake")
	}
}
