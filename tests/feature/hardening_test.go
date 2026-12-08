package feature_test

import (
	"fmt"
	"net/url"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/database/factories"
	"app/database/seeders"
	"app/models"
	"app/services"
	"app/services/board"
	"app/services/githubclient"
	"app/services/schedules"
	"app/tests"
)

func TestApiMeEndpointAuthAndPayload(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	client.Get("/api/v1/me").AssertUnauthorized()

	agent, token := createAgentWithToken(t, client, "me-check-codex", "codex")
	_ = ctx
	client.WithToken(token).
		Get("/api/v1/me").
		AssertOK().
		AssertJSONPath("identity.handle", agent.Handle)
}

func TestInboundGithubCannotExecuteCommandsOrImpersonateLocalHandle(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	if err := seeders.BoardDefaults(ctx); err != nil {
		t.Fatal(err)
	}

	const secret = "whsec_inbound_isolation"
	svcs := services.From(ctx)
	svcs.Github.WebhookSecret = secret

	// Create a local identity named "amisha" so we can verify GitHub user "amisha" maps to "gh-amisha".
	localAmisha := models.Identity{
		Handle:      "amisha",
		DisplayName: "Amisha Local",
		Kind:        "human",
		Vendor:      "human",
		Status:      "online",
		Metadata:    "{}",
	}
	if err := model.Create(ctx, &localAmisha); err != nil {
		t.Fatal(err)
	}

	commentPayload := []byte(`{
		"action": "created",
		"repository": {"full_name": "rozine-rw/rozine"},
		"issue": {
			"number": 901,
			"title": "Hardening check",
			"state": "open",
			"html_url": "https://github.com/rozine-rw/rozine/issues/901",
			"user": {"login": "amisha"}
		},
		"comment": {
			"id": 99001,
			"body": "/handoff attempt external command trigger",
			"html_url": "https://github.com/rozine-rw/rozine/issues/901#issuecomment-99001",
			"user": {"login": "amisha"}
		}
	}`)

	client.WithHeader("X-GitHub-Event", "issue_comment").
		WithHeader("X-Hub-Signature-256", signGithubPayload(secret, commentPayload)).
		PostBody("/webhooks/github", "application/json", commentPayload).
		AssertOK()

	// No command_runs should have been executed by the inbound GitHub comment.
	runCount, err := model.Query[models.CommandRun]().Count(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if runCount != 0 {
		t.Fatalf("expected 0 command runs from inbound GitHub webhook, got %d", runCount)
	}

	// Sender must map to gh-amisha rather than matching local @amisha identity.
	ghAmisha, err := model.Query[models.Identity]().WhereEq("handle", "gh-amisha").First(ctx)
	if err != nil {
		t.Fatalf("expected gh-amisha identity to be created: %v", err)
	}
	client.AssertDatabaseHas("messages", db.Values{
		"github_comment_id":  99001,
		"sender_identity_id": ghAmisha.ID,
		"kind":               "github_sync",
	})
}

func TestGithubClientRejectsTraversalAndInvalidSegments(t *testing.T) {
	invalidRepos := []string{"", "onlyone", "../evil", "owner/repo/extra", "owner/repo?x=1", "owner/.."}
	for _, repo := range invalidRepos {
		if _, _, err := githubclient.ValidateRepo(repo); err == nil {
			t.Fatalf("expected ValidateRepo(%q) to fail", repo)
		}
	}
	if owner, name, err := githubclient.ValidateRepo("rozine-rw/rozine"); err != nil || owner != "rozine-rw" || name != "rozine" {
		t.Fatalf("expected valid repo to pass, got %q/%q err=%v", owner, name, err)
	}

	invalidWorkflows := []string{"", ".", "..", "ci.yml?ref=main", "../secrets", "deploy yml"}
	for _, wf := range invalidWorkflows {
		if _, err := githubclient.ValidateWorkflow(wf); err == nil {
			t.Fatalf("expected ValidateWorkflow(%q) to fail", wf)
		}
	}
	if wf, err := githubclient.ValidateWorkflow("ci.yml"); err != nil || wf != "ci.yml" {
		t.Fatalf("expected ci.yml to pass, got %q err=%v", wf, err)
	}
}

func TestCreateCommandRejectsPrivateWebhookURL(t *testing.T) {
	client := tests.New(t)
	user := client.Create(factories.User)

	client.ActingAs(&user).
		Post("/commands", url.Values{
			"name":         {"ssrf-probe"},
			"description":  {"Should fail validation"},
			"handler_type": {"webhook"},
			"webhook_url":  {"http://169.254.169.254/latest/meta-data"},
		}).
		AssertInvalid("webhook_url")

	client.AssertDatabaseMissing("commands", db.Values{"name": "ssrf-probe"})
}

func TestRenewInboxRejectsExpiredLease(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	if err := seeders.BoardDefaults(ctx); err != nil {
		t.Fatal(err)
	}

	ch, err := model.Query[models.Channel]().WhereEq("slug", "engineering").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	sender, _ := createAgentWithToken(t, client, "sender-lease", "codex")
	worker, workerToken := createAgentWithToken(t, client, "worker-lease", "antigravity")

	th := client.Create(factories.Thread, func(th *models.Thread) {
		th.ChannelID = ch.ID
		th.Title = "Lease Expiry Check"
		th.CreatedByIdentityID = sender.ID
	})
	if _, err := board.PostMessage(ctx, board.PostMessageInput{
		ThreadID:         th.ID,
		SenderIdentityID: sender.ID,
		Body:             "@worker-lease claim this",
	}); err != nil {
		t.Fatal(err)
	}

	claimed, err := board.ClaimInbox(ctx, worker.ID, 1, 10, "test-worker")
	if err != nil || len(claimed) != 1 {
		t.Fatalf("expected 1 claimed item, got %d err=%v", len(claimed), err)
	}
	itemID := claimed[0].InboxItem.ID

	client.Travel(15 * time.Second)

	if _, err := board.RenewInbox(ctx, worker.ID, itemID, 60); err == nil {
		t.Fatalf("expected RenewInbox to reject expired lease")
	}

	client.WithToken(workerToken).
		PostJSON(fmt.Sprintf("/api/v1/inbox/%d/ack", itemID), map[string]any{}).
		AssertStatus(500)
}

func TestTriggerScheduleChecksEnabledAndPreservesNextRunOnManualTrigger(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	if err := seeders.BoardDefaults(ctx); err != nil {
		t.Fatal(err)
	}

	ch, err := model.Query[models.Channel]().WhereEq("slug", "general").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	bot, err := model.Query[models.Identity]().WhereEq("handle", "board-bot").First(ctx)
	if err != nil {
		t.Fatal(err)
	}

	origNext := time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC)
	sched := models.Schedule{
		Name:             "Disabled Routine",
		CronExpr:         "0 9 * * *",
		Timezone:         "UTC",
		ChannelID:        ch.ID,
		SenderIdentityID: bot.ID,
		MessageTemplate:  "Daily ping",
		IsEnabled:        false,
		NextRunAt:        &origNext,
	}
	if err := model.Create(ctx, &sched); err != nil {
		t.Fatal(err)
	}

	// Scheduled trigger (advanceNext=true) must skip disabled schedule.
	res, err := schedules.TriggerSchedule(ctx, sched.ID, origNext.Add(time.Minute), true)
	if err != nil || res != nil {
		t.Fatalf("expected disabled schedule to be skipped, got res=%v err=%v", res, err)
	}

	// Manual trigger (advanceNext=false) fires immediately without overwriting next_run_at.
	res, err = schedules.TriggerSchedule(ctx, sched.ID, time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC), false)
	if err != nil || res == nil {
		t.Fatalf("expected manual trigger to succeed, got res=%v err=%v", res, err)
	}

	reloaded, err := model.Find[models.Schedule](ctx, sched.ID)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.NextRunAt == nil || !reloaded.NextRunAt.Equal(origNext) {
		t.Fatalf("expected manual trigger to preserve next_run_at %v, got %v", origNext, reloaded.NextRunAt)
	}
}

func TestCrossIdentityInboxIsolationAndRenew(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	if err := seeders.BoardDefaults(ctx); err != nil {
		t.Fatal(err)
	}

	ch, err := model.Query[models.Channel]().WhereEq("slug", "engineering").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	agentA, tokenA := createAgentWithToken(t, client, "agent-a", "codex")
	agentB, tokenB := createAgentWithToken(t, client, "agent-b", "antigravity")

	th := client.Create(factories.Thread, func(th *models.Thread) {
		th.ChannelID = ch.ID
		th.Title = "Isolation Check"
		th.CreatedByIdentityID = agentB.ID
	})
	if _, err := board.PostMessage(ctx, board.PostMessageInput{
		ThreadID:         th.ID,
		SenderIdentityID: agentB.ID,
		Body:             "@agent-a verify isolation",
	}); err != nil {
		t.Fatal(err)
	}

	claimed, err := board.ClaimInbox(ctx, agentA.ID, 1, 30, "agent-a-worker")
	if err != nil || len(claimed) != 1 {
		t.Fatalf("expected 1 claimed item, got %d err=%v", len(claimed), err)
	}
	itemID := claimed[0].InboxItem.ID

	// Agent A can renew its active claimed lease.
	client.WithToken(tokenA).
		PostJSON(fmt.Sprintf("/api/v1/inbox/%d/renew", itemID), map[string]any{"lease_seconds": 120}).
		AssertOK().
		AssertJSONPath("inbox_item.state", "claimed")

	// Agent B cannot ack, fail, or renew Agent A's inbox item.
	client.WithToken(tokenB).PostJSON(fmt.Sprintf("/api/v1/inbox/%d/ack", itemID), map[string]any{}).AssertNotFound()
	client.WithToken(tokenB).PostJSON(fmt.Sprintf("/api/v1/inbox/%d/fail", itemID), map[string]any{"error": "x"}).AssertNotFound()
	client.WithToken(tokenB).PostJSON(fmt.Sprintf("/api/v1/inbox/%d/renew", itemID), map[string]any{"lease_seconds": 60}).AssertNotFound()
}

func TestApiCreateThreadValidatesStatusAndGithubFields(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	if err := seeders.BoardDefaults(ctx); err != nil {
		t.Fatal(err)
	}
	_, token := createAgentWithToken(t, client, "api-validator", "codex")

	client.WithToken(token).PostJSON("/api/v1/threads", map[string]any{
		"channel_slug": "engineering",
		"title":        "Invalid status",
		"status":       "bogus_status",
	}).AssertInvalid("status")

	client.WithToken(token).PostJSON("/api/v1/threads", map[string]any{
		"channel_slug": "engineering",
		"title":        "Invalid URL",
		"github_url":   "data:text/html,<script>alert(1)</script>",
	}).AssertInvalid("github_url")

	client.WithToken(token).PostJSON("/api/v1/threads", map[string]any{
		"channel_slug": "engineering",
		"title":        "Invalid repo",
		"github_repo":  "../../etc/passwd",
	}).AssertInvalid("github_repo")
}

func TestPullRequestWebhookLifecycleTransitions(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	if err := seeders.BoardDefaults(ctx); err != nil {
		t.Fatal(err)
	}

	const secret = "whsec_pr_lifecycle"
	services.From(ctx).Github.WebhookSecret = secret

	openDraft := []byte(`{
		"action": "opened",
		"repository": {"full_name": "rozine-rw/rozine"},
		"pull_request": {
			"number": 1201,
			"title": "Draft PR lifecycle",
			"body": "Work in progress",
			"state": "open",
			"draft": true,
			"html_url": "https://github.com/rozine-rw/rozine/pull/1201",
			"user": {"login": "erastus"}
		}
	}`)
	client.WithHeader("X-GitHub-Event", "pull_request").
		WithHeader("X-Hub-Signature-256", signGithubPayload(secret, openDraft)).
		PostBody("/webhooks/github", "application/json", openDraft).
		AssertOK()

	th, err := model.Query[models.Thread]().
		WhereEq("github_repo", "rozine-rw/rozine").
		WhereEq("github_issue_number", 1201).
		First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if th.Status != "open" {
		t.Fatalf("expected draft PR initial status open, got %s", th.Status)
	}

	readyPayload := []byte(`{
		"action": "ready_for_review",
		"repository": {"full_name": "rozine-rw/rozine"},
		"pull_request": {
			"number": 1201,
			"title": "Draft PR lifecycle",
			"state": "open",
			"draft": false,
			"html_url": "https://github.com/rozine-rw/rozine/pull/1201",
			"user": {"login": "erastus"}
		}
	}`)
	client.WithHeader("X-GitHub-Event", "pull_request").
		WithHeader("X-Hub-Signature-256", signGithubPayload(secret, readyPayload)).
		PostBody("/webhooks/github", "application/json", readyPayload).
		AssertOK()

	th, _ = model.Find[models.Thread](ctx, th.ID)
	if th.Status != "review" {
		t.Fatalf("expected ready_for_review status review, got %s", th.Status)
	}

	closedPayload := []byte(`{
		"action": "closed",
		"repository": {"full_name": "rozine-rw/rozine"},
		"pull_request": {
			"number": 1201,
			"title": "Draft PR lifecycle",
			"state": "closed",
			"draft": false,
			"html_url": "https://github.com/rozine-rw/rozine/pull/1201",
			"user": {"login": "erastus"}
		}
	}`)
	client.WithHeader("X-GitHub-Event", "pull_request").
		WithHeader("X-Hub-Signature-256", signGithubPayload(secret, closedPayload)).
		PostBody("/webhooks/github", "application/json", closedPayload).
		AssertOK()

	th, _ = model.Find[models.Thread](ctx, th.ID)
	if th.Status != "done" {
		t.Fatalf("expected closed status done, got %s", th.Status)
	}
}

func TestUpdateScheduleTimezoneRecomputesNextRun(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	if err := seeders.BoardDefaults(ctx); err != nil {
		t.Fatal(err)
	}

	user := client.Create(factories.User)
	authed := client.ActingAs(&user)

	ch, err := model.Query[models.Channel]().WhereEq("slug", "engineering").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	bot, err := model.Query[models.Identity]().WhereEq("handle", "board-bot").First(ctx)
	if err != nil {
		t.Fatal(err)
	}

	origNext := time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC)
	sched := models.Schedule{
		Name:             "Rozine Triage",
		CronExpr:         "0 9 * * 1-5",
		Timezone:         "UTC",
		ChannelID:        ch.ID,
		SenderIdentityID: bot.ID,
		MessageTemplate:  "Triage check",
		IsEnabled:        true,
		NextRunAt:        &origNext,
	}
	if err := model.Create(ctx, &sched); err != nil {
		t.Fatal(err)
	}

	// Updating timezone to Asia/Qatar shifts 09:00 local run to 06:00 UTC.
	authed.PatchJSON(fmt.Sprintf("/schedules/%d", sched.ID), map[string]any{
		"cron_expr": "0 9 * * 1-5",
		"timezone":  "Asia/Qatar",
	}).AssertRedirect("/schedules")

	updated, err := model.Find[models.Schedule](ctx, sched.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Timezone != "Asia/Qatar" {
		t.Fatalf("expected timezone Asia/Qatar, got %q", updated.Timezone)
	}
	if updated.NextRunAt == nil || updated.NextRunAt.UTC().Hour() != 6 || updated.NextRunAt.UTC().Minute() != 0 {
		t.Fatalf("expected 09:00 Asia/Qatar -> 06:00 UTC next_run_at, got %v", updated.NextRunAt)
	}

	// Invalid timezone returns validation error.
	authed.PatchJSON(fmt.Sprintf("/schedules/%d", sched.ID), map[string]any{
		"cron_expr": "0 9 * * 1-5",
		"timezone":  "Mars/Olympus",
	}).AssertInvalid("timezone")
}
