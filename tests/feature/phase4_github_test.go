package feature_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/database/factories"
	"app/database/seeders"
	"app/models"
	"app/services"
	"app/services/githubclient"
	"app/tests"
)

func TestPhase4WorkflowDispatchSelectsProjectDefaultBranch(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	if err := seeders.BoardDefaults(ctx); err != nil {
		t.Fatal(err)
	}

	sender, senderToken := createAgentWithToken(t, client, "dispatch-lead", "human")
	ch, err := model.Query[models.Channel]().WhereEq("slug", "engineering").First(ctx)
	if err != nil {
		t.Fatal(err)
	}

	type dispatchCall struct {
		Path   string
		Ref    string
		Inputs map[string]any
	}
	var (
		mu    sync.Mutex
		calls []dispatchCall
	)
	ghMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var payload struct {
			Ref    string         `json:"ref"`
			Inputs map[string]any `json:"inputs"`
		}
		_ = json.Unmarshal(raw, &payload)
		mu.Lock()
		calls = append(calls, dispatchCall{
			Path:   r.URL.Path,
			Ref:    payload.Ref,
			Inputs: payload.Inputs,
		})
		mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	}))
	defer ghMock.Close()

	svcs := services.From(ctx)
	svcs.Github.BaseURL = ghMock.URL
	svcs.Github.Token = "ghp_dispatch_test"

	strPtr := func(s string) *string { return &s }

	projAPI := models.Project{
		Slug:          "acme-api",
		Name:          "Acme API",
		GithubRepo:    strPtr("acme/api"),
		DefaultBranch: strPtr("release"),
	}
	if err := model.Create(ctx, &projAPI); err != nil {
		t.Fatal(err)
	}
	projWeb := models.Project{
		Slug:          "acme-web",
		Name:          "Acme Web",
		GithubRepo:    strPtr("acme/web"),
		DefaultBranch: strPtr("production"),
	}
	if err := model.Create(ctx, &projWeb); err != nil {
		t.Fatal(err)
	}
	projMobile := models.Project{
		Slug:          "acme-mobile",
		Name:          "Acme Mobile",
		GithubRepo:    strPtr("acme/mobile"),
		DefaultBranch: strPtr("staging"),
	}
	if err := model.Create(ctx, &projMobile); err != nil {
		t.Fatal(err)
	}
	projBlank := models.Project{
		Slug:          "acme-blank",
		Name:          "Acme Blank",
		GithubRepo:    strPtr("acme/blank"),
		DefaultBranch: strPtr("   "),
	}
	if err := model.Create(ctx, &projBlank); err != nil {
		t.Fatal(err)
	}

	mobileChannel := models.Channel{
		Slug:             "mobile-ops",
		Name:             "Mobile Ops",
		DefaultProjectID: &projMobile.ID,
	}
	if err := model.Create(ctx, &mobileChannel); err != nil {
		t.Fatal(err)
	}

	deployCmd := models.Command{
		Name:           "deploy",
		Description:    "Dispatch deploy workflow",
		HandlerType:    "github_dispatch",
		GithubWorkflow: strPtr("deploy.yml"),
		IsEnabled:      true,
	}
	if err := model.Create(ctx, &deployCmd); err != nil {
		t.Fatal(err)
	}
	overrideWebCmd := models.Command{
		Name:           "deploy-web",
		Description:    "Dispatch deploy workflow for acme/web",
		HandlerType:    "github_dispatch",
		GithubRepo:     strPtr("acme/web"),
		GithubWorkflow: strPtr("web.yml"),
		IsEnabled:      true,
	}
	if err := model.Create(ctx, &overrideWebCmd); err != nil {
		t.Fatal(err)
	}
	overrideUnregisteredCmd := models.Command{
		Name:           "deploy-other",
		Description:    "Dispatch deploy workflow for unregistered repo",
		HandlerType:    "github_dispatch",
		GithubRepo:     strPtr("acme/unregistered"),
		GithubWorkflow: strPtr("other.yml"),
		IsEnabled:      true,
	}
	if err := model.Create(ctx, &overrideUnregisteredCmd); err != nil {
		t.Fatal(err)
	}

	// 1. Thread attached directly to projAPI uses projAPI's default_branch ("release") and repo.
	threadAPI := client.Create(factories.Thread, func(th *models.Thread) {
		th.ChannelID = ch.ID
		th.ProjectID = &projAPI.ID
		th.Title = "Release API"
		th.CreatedByIdentityID = sender.ID
	})
	client.WithToken(senderToken).
		PostJSON("/api/v1/commands/deploy/run", map[string]any{
			"thread_id": threadAPI.ID,
			"args":      "v1.4.0",
		}).
		AssertCreated().
		AssertJSONPath("command_run.status", "succeeded")

	// 2. Thread with github_repo only (no project_id) resolves projWeb's default_branch ("production").
	threadWeb := client.Create(factories.Thread, func(th *models.Thread) {
		th.ChannelID = ch.ID
		th.Title = "Release Web"
		th.CreatedByIdentityID = sender.ID
		th.GithubRepo = strPtr("acme/web")
	})
	client.WithToken(senderToken).
		PostJSON("/api/v1/commands/deploy/run", map[string]any{
			"thread_id": threadWeb.ID,
		}).
		AssertCreated().
		AssertJSONPath("command_run.status", "succeeded")

	// 3. Thread inheriting channel default_project_id resolves projMobile's default_branch ("staging").
	threadMobile := client.Create(factories.Thread, func(th *models.Thread) {
		th.ChannelID = mobileChannel.ID
		th.Title = "Release Mobile"
		th.CreatedByIdentityID = sender.ID
	})
	client.WithToken(senderToken).
		PostJSON("/api/v1/commands/deploy/run", map[string]any{
			"thread_id": threadMobile.ID,
		}).
		AssertCreated().
		AssertJSONPath("command_run.status", "succeeded")

	// 4. Command-level github_repo override selects the overridden repo's project branch ("production"), not threadAPI's ("release").
	client.WithToken(senderToken).
		PostJSON("/api/v1/commands/deploy-web/run", map[string]any{
			"thread_id": threadAPI.ID,
		}).
		AssertCreated().
		AssertJSONPath("command_run.status", "succeeded")

	// 5. Command-level override to an unregistered repo does not leak threadAPI's branch; falls back to "main".
	client.WithToken(senderToken).
		PostJSON("/api/v1/commands/deploy-other/run", map[string]any{
			"thread_id": threadAPI.ID,
		}).
		AssertCreated().
		AssertJSONPath("command_run.status", "succeeded")

	// 6. Project with blank default_branch falls back to "main" (never hardcoded "dev").
	threadBlank := client.Create(factories.Thread, func(th *models.Thread) {
		th.ChannelID = ch.ID
		th.ProjectID = &projBlank.ID
		th.Title = "Blank branch project"
		th.CreatedByIdentityID = sender.ID
	})
	client.WithToken(senderToken).
		PostJSON("/api/v1/commands/deploy/run", map[string]any{
			"thread_id": threadBlank.ID,
		}).
		AssertCreated().
		AssertJSONPath("command_run.status", "succeeded")

	// 7. Direct githubclient.DispatchWorkflow with empty ref defaults to "main" (not "dev").
	directClient := &githubclient.Client{BaseURL: ghMock.URL, Token: "ghp_dispatch_test"}
	if err := directClient.DispatchWorkflow(ctx, "acme/direct", "ci.yml", "", nil); err != nil {
		t.Fatal(err)
	}

	// A project without a repo can supply a branch for its thread, but not for a different command target.
	localProject := models.Project{Slug: "local-ops", Name: "Local Ops", DefaultBranch: strPtr("hotfix")}
	if err := model.Create(ctx, &localProject); err != nil {
		t.Fatal(err)
	}
	localThread := client.Create(factories.Thread, func(th *models.Thread) {
		th.ChannelID = ch.ID
		th.ProjectID = &localProject.ID
		th.GithubRepo = strPtr("acme/local")
		th.CreatedByIdentityID = sender.ID
	})
	for _, command := range []string{"deploy", "deploy-other"} {
		client.WithToken(senderToken).
			PostJSON("/api/v1/commands/"+command+"/run", map[string]any{"thread_id": localThread.ID}).
			AssertCreated().
			AssertJSONPath("command_run.status", "succeeded")
	}

	expected := []struct {
		path string
		ref  string
	}{
		{"/repos/acme/api/actions/workflows/deploy.yml/dispatches", "release"},
		{"/repos/acme/web/actions/workflows/deploy.yml/dispatches", "production"},
		{"/repos/acme/mobile/actions/workflows/deploy.yml/dispatches", "staging"},
		{"/repos/acme/web/actions/workflows/web.yml/dispatches", "production"},
		{"/repos/acme/unregistered/actions/workflows/other.yml/dispatches", "main"},
		{"/repos/acme/blank/actions/workflows/deploy.yml/dispatches", "main"},
		{"/repos/acme/direct/actions/workflows/ci.yml/dispatches", "main"},
		{"/repos/acme/local/actions/workflows/deploy.yml/dispatches", "hotfix"},
		{"/repos/acme/unregistered/actions/workflows/other.yml/dispatches", "main"},
	}

	mu.Lock()
	defer mu.Unlock()
	if len(calls) != len(expected) {
		t.Fatalf("expected %d workflow dispatches, got %d: %+v", len(expected), len(calls), calls)
	}
	for i, exp := range expected {
		if calls[i].Path != exp.path || calls[i].Ref != exp.ref {
			t.Errorf("dispatch[%d]: expected path=%q ref=%q, got path=%q ref=%q", i, exp.path, exp.ref, calls[i].Path, calls[i].Ref)
		}
	}

	// Verify command result message in threadAPI mentions the selected branch.
	client.AssertDatabaseMissing("inbox_items", db.Values{"recipient_identity_id": sender.ID, "reason": "command"})
	msgs, err := model.Query[models.Message]().
		WhereEq("thread_id", threadAPI.ID).
		WhereEq("kind", "command_result").
		OrderBy("id").
		Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) == 0 || !strings.Contains(msgs[0].Body, "branch `release`") {
		t.Fatalf("expected command result message to include selected branch `release`, got %+v", msgs)
	}
}

func TestPhase4GithubPullRequestReviewAndCommentSyncWithReplayProtection(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	if err := seeders.BoardDefaults(ctx); err != nil {
		t.Fatal(err)
	}

	codexAgent, _ := createAgentWithToken(t, client, "amisha-codex", "codex")
	reviewerLocal, _ := createAgentWithToken(t, client, "reviewer-alice", "human")
	ch, err := model.Query[models.Channel]().WhereEq("slug", "reviews").First(ctx)
	if err != nil {
		t.Fatal(err)
	}

	const secret = "gh_phase4_review_secret"
	repo := "acme/api"
	prNumber := int64(42)
	integration := models.GithubIntegration{
		Repo:             repo,
		DefaultChannelID: ch.ID,
		WebhookSecret:    &[]string{secret}[0],
		SyncIssues:       true,
		SyncComments:     true,
		PushHandoffsOnly: true,
	}
	if err := model.Create(ctx, &integration); err != nil {
		t.Fatal(err)
	}

	thread := client.Create(factories.Thread, func(th *models.Thread) {
		th.ChannelID = ch.ID
		th.Title = "[acme/api#42] Add Phase 4 GitHub sync"
		th.CreatedByIdentityID = reviewerLocal.ID
		th.GithubRepo = &repo
		th.GithubIssueNumber = &prNumber
		th.GithubSyncEnabled = true
	})

	postWebhook := func(event, deliveryID string, payload []byte) {
		req := client.WithHeader("X-GitHub-Event", event).
			WithHeader("X-Hub-Signature-256", signGithubPayload(secret, payload))
		if deliveryID != "" {
			req = req.WithHeader("X-GitHub-Delivery", deliveryID)
		}
		req.PostBody("/webhooks/github", "application/json", payload).AssertOK()
	}

	// 1. Submitted changes_requested review mentioning @amisha-codex syncs into the linked PR thread.
	reviewPayload := []byte(`{
		"action": "submitted",
		"repository": {"full_name": "acme/api"},
		"pull_request": {
			"number": 42,
			"title": "Add Phase 4 GitHub sync",
			"state": "open",
			"html_url": "https://github.com/acme/api/pull/42",
			"user": {"login": "hussain4real"}
		},
		"review": {
			"id": 50001,
			"state": "changes_requested",
			"body": "@amisha-codex please add replay tests for duplicate events.",
			"html_url": "https://github.com/acme/api/pull/42#pullrequestreview-50001",
			"commit_id": "abc1234567890",
			"user": {"login": "reviewer-alice"}
		}
	}`)
	postWebhook("pull_request_review", "rev-deliv-1", reviewPayload)

	msgs, err := model.Query[models.Message]().
		WhereEq("thread_id", thread.ID).
		WhereEq("kind", "github_sync").
		OrderBy("id").
		Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 1 {
		t.Fatalf("expected 1 synced review message, got %d", len(msgs))
	}
	if !strings.Contains(msgs[0].Body, "Changes requested") || !strings.Contains(msgs[0].Body, "@amisha-codex") || !strings.Contains(msgs[0].Body, "abc1234") {
		t.Fatalf("unexpected review message body: %q", msgs[0].Body)
	}

	// Mentioned agent gets an inbox item; local user sharing reviewer's GitHub login is NOT spuriously mentioned.
	client.AssertDatabaseHas("inbox_items", db.Values{
		"recipient_identity_id": codexAgent.ID,
		"thread_id":             thread.ID,
		"message_id":            msgs[0].ID,
		"reason":                "github_sync",
	})
	client.AssertDatabaseMissing("inbox_items", db.Values{
		"recipient_identity_id": reviewerLocal.ID,
		"message_id":            msgs[0].ID,
	})

	// 2. Replays: same delivery ID, different delivery ID, and missing delivery ID all ignore without duplicating.
	for _, deliv := range []string{"rev-deliv-1", "rev-deliv-2", ""} {
		req := client.WithHeader("X-GitHub-Event", "pull_request_review").
			WithHeader("X-Hub-Signature-256", signGithubPayload(secret, reviewPayload))
		if deliv != "" {
			req = req.WithHeader("X-GitHub-Delivery", deliv)
		}
		req.PostBody("/webhooks/github", "application/json", reviewPayload).
			AssertOK().
			AssertJSONPath("ignored", true)
	}

	countAfterReplays, err := model.Query[models.Message]().WhereEq("thread_id", thread.ID).Count(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if countAfterReplays != 1 {
		t.Fatalf("expected 1 message after review replays, got %d", countAfterReplays)
	}
	inboxCount, err := model.Query[models.InboxItem]().
		WhereEq("recipient_identity_id", codexAgent.ID).
		WhereEq("thread_id", thread.ID).
		Count(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if inboxCount != 1 {
		t.Fatalf("expected 1 inbox item after review replays, got %d", inboxCount)
	}

	// 3. Approved review with empty body still syncs.
	approvedPayload := []byte(`{
		"action": "submitted",
		"repository": {"full_name": "acme/api"},
		"pull_request": {"number": 42, "title": "Add Phase 4 GitHub sync", "state": "open", "html_url": "https://github.com/acme/api/pull/42", "user": {"login": "hussain4real"}},
		"review": {"id": 50002, "state": "approved", "body": "", "html_url": "https://github.com/acme/api/pull/42#pullrequestreview-50002", "commit_id": "def9876543", "user": {"login": "chatgpt-codex-connector"}}
	}`)
	client.WithHeader("X-GitHub-Event", "pull_request_review").
		WithHeader("X-GitHub-Delivery", "rev-deliv-approved").
		WithHeader("X-Hub-Signature-256", signGithubPayload(secret, approvedPayload)).
		PostBody("/webhooks/github", "application/json", approvedPayload).
		AssertOK().
		AssertJSONPath("ignored", false)

	// 4. Empty "commented" wrapper review, non-submitted action, board marker, and unlinked PR are ignored.
	emptyCommentedReview := []byte(`{
		"action": "submitted",
		"repository": {"full_name": "acme/api"},
		"pull_request": {"number": 42, "title": "Add Phase 4 GitHub sync", "state": "open"},
		"review": {"id": 50003, "state": "commented", "body": "   ", "user": {"login": "reviewer-alice"}}
	}`)
	client.WithHeader("X-GitHub-Event", "pull_request_review").
		WithHeader("X-GitHub-Delivery", "rev-deliv-empty-commented").
		WithHeader("X-Hub-Signature-256", signGithubPayload(secret, emptyCommentedReview)).
		PostBody("/webhooks/github", "application/json", emptyCommentedReview).
		AssertOK().
		AssertJSONPath("ignored", true)

	editedReview := []byte(`{
		"action": "edited",
		"repository": {"full_name": "acme/api"},
		"pull_request": {"number": 42, "title": "Add Phase 4 GitHub sync", "state": "open"},
		"review": {"id": 50006, "state": "commented", "body": "Edited body", "user": {"login": "reviewer-alice"}}
	}`)
	client.WithHeader("X-GitHub-Event", "pull_request_review").
		WithHeader("X-GitHub-Delivery", "rev-deliv-edited").
		WithHeader("X-Hub-Signature-256", signGithubPayload(secret, editedReview)).
		PostBody("/webhooks/github", "application/json", editedReview).
		AssertOK().
		AssertJSONPath("ignored", true)

	markerReview := []byte(`{
		"action": "submitted",
		"repository": {"full_name": "acme/api"},
		"pull_request": {"number": 42, "title": "Add Phase 4 GitHub sync", "state": "open"},
		"review": {"id": 50007, "state": "commented", "body": "Echo\n\n<!-- agent-board:msg:99 -->", "user": {"login": "reviewer-alice"}}
	}`)
	client.WithHeader("X-GitHub-Event", "pull_request_review").
		WithHeader("X-GitHub-Delivery", "rev-deliv-marker").
		WithHeader("X-Hub-Signature-256", signGithubPayload(secret, markerReview)).
		PostBody("/webhooks/github", "application/json", markerReview).
		AssertOK().
		AssertJSONPath("ignored", true).
		AssertJSONPath("reason", "originated from agent-board")

	unlinkedReview := []byte(`{
		"action": "submitted",
		"repository": {"full_name": "acme/api"},
		"pull_request": {"number": 999, "title": "Unlinked PR", "state": "open"},
		"review": {"id": 50004, "state": "approved", "body": "LGTM", "user": {"login": "reviewer-alice"}}
	}`)
	client.WithHeader("X-GitHub-Event", "pull_request_review").
		WithHeader("X-GitHub-Delivery", "rev-deliv-unlinked").
		WithHeader("X-Hub-Signature-256", signGithubPayload(secret, unlinkedReview)).
		PostBody("/webhooks/github", "application/json", unlinkedReview).
		AssertOK().
		AssertJSONPath("ignored", true).
		AssertJSONPath("reason", "no linked thread")

	client.AssertDatabaseMissing("threads", db.Values{
		"github_repo":         repo,
		"github_issue_number": 999,
	})

	// 5. Inline pull_request_review_comment syncs file/line and blocks duplicate replays.
	inlineCommentPayload := []byte(`{
		"action": "created",
		"repository": {"full_name": "acme/api"},
		"pull_request": {"number": 42, "title": "Add Phase 4 GitHub sync", "state": "open", "html_url": "https://github.com/acme/api/pull/42"},
		"comment": {
			"id": 60001,
			"pull_request_review_id": 50003,
			"path": "services/commands/commands.go",
			"line": 518,
			"commit_id": "abc1234567890",
			"body": "Avoid hardcoding dev here; use project default branch.",
			"html_url": "https://github.com/acme/api/pull/42#discussion_r60001",
			"user": {"login": "chatgpt-codex-connector"}
		}
	}`)
	client.WithHeader("X-GitHub-Event", "pull_request_review_comment").
		WithHeader("X-GitHub-Delivery", "rc-deliv-1").
		WithHeader("X-Hub-Signature-256", signGithubPayload(secret, inlineCommentPayload)).
		PostBody("/webhooks/github", "application/json", inlineCommentPayload).
		AssertOK().
		AssertJSONPath("ignored", false)

	for _, deliv := range []string{"rc-deliv-1", "rc-deliv-2"} {
		client.WithHeader("X-GitHub-Event", "pull_request_review_comment").
			WithHeader("X-GitHub-Delivery", deliv).
			WithHeader("X-Hub-Signature-256", signGithubPayload(secret, inlineCommentPayload)).
			PostBody("/webhooks/github", "application/json", inlineCommentPayload).
			AssertOK().
			AssertJSONPath("ignored", true)
	}

	allMsgs, err := model.Query[models.Message]().
		WhereEq("thread_id", thread.ID).
		OrderBy("id").
		Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(allMsgs) != 3 {
		t.Fatalf("expected 3 messages (changes_requested, approved, inline comment), got %d", len(allMsgs))
	}
	if !strings.Contains(allMsgs[1].Body, "Approved") {
		t.Fatalf("expected second message to be approval, got %q", allMsgs[1].Body)
	}
	if !strings.Contains(allMsgs[2].Body, "services/commands/commands.go:518") || !strings.Contains(allMsgs[2].Body, "Avoid hardcoding dev") {
		t.Fatalf("expected third message to include file:line and body, got %q", allMsgs[2].Body)
	}

	// 6. Disabling sync_comments stops inbound review syncing.
	if err := model.Update(ctx, &integration, db.Values{"sync_comments": false}); err != nil {
		t.Fatal(err)
	}
	disabledReview := []byte(`{
		"action": "submitted",
		"repository": {"full_name": "acme/api"},
		"pull_request": {"number": 42, "title": "Add Phase 4 GitHub sync", "state": "open"},
		"review": {"id": 50005, "state": "approved", "body": "Should be ignored", "user": {"login": "reviewer-alice"}}
	}`)
	client.WithHeader("X-GitHub-Event", "pull_request_review").
		WithHeader("X-GitHub-Delivery", "rev-deliv-disabled").
		WithHeader("X-Hub-Signature-256", signGithubPayload(secret, disabledReview)).
		PostBody("/webhooks/github", "application/json", disabledReview).
		AssertOK().
		AssertJSONPath("ignored", true).
		AssertJSONPath("reason", "comment sync disabled")
}

func TestPhase4GithubCIFailuresSyncAndReplayProtection(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	if err := seeders.BoardDefaults(ctx); err != nil {
		t.Fatal(err)
	}

	creator, _ := createAgentWithToken(t, client, "ci-lead", "human")
	ch, err := model.Query[models.Channel]().WhereEq("slug", "engineering").First(ctx)
	if err != nil {
		t.Fatal(err)
	}

	const secret = "gh_phase4_ci_secret"
	repo := "acme/api"
	pr77 := int64(77)
	pr78 := int64(78)
	integration := models.GithubIntegration{
		Repo:             repo,
		DefaultChannelID: ch.ID,
		WebhookSecret:    &[]string{secret}[0],
		SyncIssues:       true,
		SyncComments:     true,
		PushHandoffsOnly: true,
	}
	if err := model.Create(ctx, &integration); err != nil {
		t.Fatal(err)
	}

	thread77 := client.Create(factories.Thread, func(th *models.Thread) {
		th.ChannelID = ch.ID
		th.Title = "[acme/api#77] CI target PR"
		th.CreatedByIdentityID = creator.ID
		th.GithubRepo = &repo
		th.GithubIssueNumber = &pr77
	})
	thread78 := client.Create(factories.Thread, func(th *models.Thread) {
		th.ChannelID = ch.ID
		th.Title = "[acme/api#78] Second CI target PR"
		th.CreatedByIdentityID = creator.ID
		th.GithubRepo = &repo
		th.GithubIssueNumber = &pr78
	})

	// 1. Passing, in-progress, non-PR, and unlinked-PR workflow_run events are ignored.
	ignoredWorkflowPayloads := [][]byte{
		[]byte(`{"action":"in_progress","repository":{"full_name":"acme/api"},"workflow_run":{"id":9001,"name":"Delivery checks","conclusion":"","pull_requests":[{"number":77}]}}`),
		[]byte(`{"action":"completed","repository":{"full_name":"acme/api"},"workflow_run":{"id":9002,"name":"Delivery checks","conclusion":"success","pull_requests":[{"number":77}]}}`),
		[]byte(`{"action":"completed","repository":{"full_name":"acme/api"},"workflow_run":{"id":9003,"name":"Delivery checks","conclusion":"failure","pull_requests":[]}}`),
		[]byte(`{"action":"completed","repository":{"full_name":"acme/api"},"workflow_run":{"id":9004,"name":"Delivery checks","conclusion":"failure","pull_requests":[{"number":999}]}}`),
	}
	for i, payload := range ignoredWorkflowPayloads {
		client.WithHeader("X-GitHub-Event", "workflow_run").
			WithHeader("X-GitHub-Delivery", fmt.Sprintf("wf-ignored-%d", i)).
			WithHeader("X-Hub-Signature-256", signGithubPayload(secret, payload)).
			PostBody("/webhooks/github", "application/json", payload).
			AssertOK().
			AssertJSONPath("ignored", true)
	}

	// 2. Failed workflow_run syncs to linked thread #77 and blocks duplicates across same/new/missing delivery IDs.
	wfFailAttempt1 := []byte(`{
		"action": "completed",
		"repository": {"full_name": "acme/api"},
		"workflow_run": {
			"id": 9100,
			"name": "Delivery checks",
			"run_number": 55,
			"run_attempt": 1,
			"status": "completed",
			"conclusion": "failure",
			"head_branch": "feat/phase4-github",
			"head_sha": "1234567890abcdef",
			"html_url": "https://github.com/acme/api/actions/runs/9100",
			"actor": {"login": "hussain4real"},
			"pull_requests": [{"number": 77}]
		}
	}`)
	client.WithHeader("X-GitHub-Event", "workflow_run").
		WithHeader("X-GitHub-Delivery", "wf-deliv-1").
		WithHeader("X-Hub-Signature-256", signGithubPayload(secret, wfFailAttempt1)).
		PostBody("/webhooks/github", "application/json", wfFailAttempt1).
		AssertOK().
		AssertJSONPath("ignored", false).
		AssertJSONPath("thread_id", float64(thread77.ID))

	for _, deliv := range []string{"wf-deliv-1", "wf-deliv-2", ""} {
		req := client.WithHeader("X-GitHub-Event", "workflow_run").
			WithHeader("X-Hub-Signature-256", signGithubPayload(secret, wfFailAttempt1))
		if deliv != "" {
			req = req.WithHeader("X-GitHub-Delivery", deliv)
		}
		req.PostBody("/webhooks/github", "application/json", wfFailAttempt1).
			AssertOK().
			AssertJSONPath("ignored", true)
	}

	// 3. Re-run of same workflow_run ID with incremented run_attempt=2 (timed_out) DOES sync.
	wfFailAttempt2 := []byte(`{
		"action": "completed",
		"repository": {"full_name": "acme/api"},
		"workflow_run": {
			"id": 9100,
			"name": "Delivery checks",
			"run_number": 55,
			"run_attempt": 2,
			"status": "completed",
			"conclusion": "timed_out",
			"head_branch": "feat/phase4-github",
			"head_sha": "1234567890abcdef",
			"html_url": "https://github.com/acme/api/actions/runs/9100",
			"actor": {"login": "hussain4real"},
			"pull_requests": [{"number": 77}]
		}
	}`)
	client.WithHeader("X-GitHub-Event", "workflow_run").
		WithHeader("X-GitHub-Delivery", "wf-deliv-attempt2").
		WithHeader("X-Hub-Signature-256", signGithubPayload(secret, wfFailAttempt2)).
		PostBody("/webhooks/github", "application/json", wfFailAttempt2).
		AssertOK().
		AssertJSONPath("ignored", false)

	// 4. Multi-PR workflow_run failure posts to both linked threads and replays cleanly without duplicating either.
	wfMultiPR := []byte(`{
		"action": "completed",
		"repository": {"full_name": "acme/api"},
		"workflow_run": {
			"id": 9200,
			"name": "Shared CI",
			"run_number": 56,
			"run_attempt": 1,
			"status": "completed",
			"conclusion": "failure",
			"head_branch": "feat/shared",
			"head_sha": "fedcba0987654321",
			"html_url": "https://github.com/acme/api/actions/runs/9200",
			"pull_requests": [{"number": 77}, {"number": 78}]
		}
	}`)
	client.WithHeader("X-GitHub-Event", "workflow_run").
		WithHeader("X-GitHub-Delivery", "wf-multi-1").
		WithHeader("X-Hub-Signature-256", signGithubPayload(secret, wfMultiPR)).
		PostBody("/webhooks/github", "application/json", wfMultiPR).
		AssertOK().
		AssertJSONPath("ignored", false)

	for _, deliv := range []string{"wf-multi-1", "wf-multi-2"} {
		client.WithHeader("X-GitHub-Event", "workflow_run").
			WithHeader("X-GitHub-Delivery", deliv).
			WithHeader("X-Hub-Signature-256", signGithubPayload(secret, wfMultiPR)).
			PostBody("/webhooks/github", "application/json", wfMultiPR).
			AssertOK().
			AssertJSONPath("ignored", true)
	}

	// 5. Failed check_suite syncs and blocks replays; passing check_suite is ignored.
	csPass := []byte(`{"action":"completed","repository":{"full_name":"acme/api"},"check_suite":{"id":8100,"conclusion":"success","head_sha":"aaaa1111","pull_requests":[{"number":77}]}}`)
	client.WithHeader("X-GitHub-Event", "check_suite").
		WithHeader("X-GitHub-Delivery", "cs-pass-1").
		WithHeader("X-Hub-Signature-256", signGithubPayload(secret, csPass)).
		PostBody("/webhooks/github", "application/json", csPass).
		AssertOK().
		AssertJSONPath("ignored", true)

	csFail := []byte(`{
		"action": "completed",
		"repository": {"full_name": "acme/api"},
		"check_suite": {
			"id": 8101,
			"status": "completed",
			"conclusion": "failure",
			"head_branch": "feat/phase4-github",
			"head_sha": "aaaa111122223333",
			"app": {"name": "GitHub Actions", "slug": "github-actions"},
			"pull_requests": [{"number": 77}]
		}
	}`)
	client.WithHeader("X-GitHub-Event", "check_suite").
		WithHeader("X-GitHub-Delivery", "cs-fail-1").
		WithHeader("X-Hub-Signature-256", signGithubPayload(secret, csFail)).
		PostBody("/webhooks/github", "application/json", csFail).
		AssertOK().
		AssertJSONPath("ignored", false)

	for _, deliv := range []string{"cs-fail-1", "cs-fail-2"} {
		client.WithHeader("X-GitHub-Event", "check_suite").
			WithHeader("X-GitHub-Delivery", deliv).
			WithHeader("X-Hub-Signature-256", signGithubPayload(secret, csFail)).
			PostBody("/webhooks/github", "application/json", csFail).
			AssertOK().
			AssertJSONPath("ignored", true)
	}

	// 6. Failed check_run syncs title/summary and blocks replays; passing check_run is ignored.
	crPass := []byte(`{"action":"completed","repository":{"full_name":"acme/api"},"check_run":{"id":7100,"name":"unit-tests","conclusion":"success","pull_requests":[{"number":77}]}}`)
	client.WithHeader("X-GitHub-Event", "check_run").
		WithHeader("X-GitHub-Delivery", "cr-pass-1").
		WithHeader("X-Hub-Signature-256", signGithubPayload(secret, crPass)).
		PostBody("/webhooks/github", "application/json", crPass).
		AssertOK().
		AssertJSONPath("ignored", true)

	crFail := []byte(`{
		"action": "completed",
		"repository": {"full_name": "acme/api"},
		"check_run": {
			"id": 7101,
			"name": "go-test",
			"status": "completed",
			"conclusion": "failure",
			"head_sha": "bbbb222233334444",
			"html_url": "https://github.com/acme/api/runs/7101",
			"app": {"name": "GitHub Actions", "slug": "github-actions"},
			"output": {
				"title": "1 test failed",
				"summary": "FAIL TestPhase4WorkflowDispatchSelectsProjectDefaultBranch"
			},
			"check_suite": {"id": 8101, "head_branch": "feat/phase4-github", "head_sha": "bbbb222233334444"},
			"pull_requests": [{"number": 77}]
		}
	}`)
	client.WithHeader("X-GitHub-Event", "check_run").
		WithHeader("X-GitHub-Delivery", "cr-fail-1").
		WithHeader("X-Hub-Signature-256", signGithubPayload(secret, crFail)).
		PostBody("/webhooks/github", "application/json", crFail).
		AssertOK().
		AssertJSONPath("ignored", false)

	for _, deliv := range []string{"cr-fail-1", "cr-fail-2"} {
		client.WithHeader("X-GitHub-Event", "check_run").
			WithHeader("X-GitHub-Delivery", deliv).
			WithHeader("X-Hub-Signature-256", signGithubPayload(secret, crFail)).
			PostBody("/webhooks/github", "application/json", crFail).
			AssertOK().
			AssertJSONPath("ignored", true)
	}

	msgs77, err := model.Query[models.Message]().WhereEq("thread_id", thread77.ID).OrderBy("id").Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// Expected on thread77: wfFailAttempt1, wfFailAttempt2, wfMultiPR, csFail, crFail = 5 messages.
	if len(msgs77) != 5 {
		t.Fatalf("expected 5 CI failure messages on thread77, got %d", len(msgs77))
	}
	if !strings.Contains(msgs77[0].Body, "Delivery checks") || !strings.Contains(msgs77[0].Body, "attempt 1") || !strings.Contains(msgs77[0].Body, "1234567") {
		t.Fatalf("unexpected workflow_run attempt 1 body: %q", msgs77[0].Body)
	}
	if !strings.Contains(msgs77[1].Body, "attempt 2") || !strings.Contains(msgs77[1].Body, "timed_out") {
		t.Fatalf("unexpected workflow_run attempt 2 body: %q", msgs77[1].Body)
	}
	if !strings.Contains(msgs77[3].Body, "check suite") || !strings.Contains(msgs77[3].Body, "https://github.com/acme/api/commit/aaaa111122223333/checks") {
		t.Fatalf("unexpected check_suite body: %q", msgs77[3].Body)
	}
	if !strings.Contains(msgs77[4].Body, "go-test") || !strings.Contains(msgs77[4].Body, "1 test failed") {
		t.Fatalf("unexpected check_run body: %q", msgs77[4].Body)
	}

	msgs78, err := model.Query[models.Message]().WhereEq("thread_id", thread78.ID).OrderBy("id").Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs78) != 1 || !strings.Contains(msgs78[0].Body, "Shared CI") {
		t.Fatalf("expected 1 Shared CI failure message on thread78, got %+v", msgs78)
	}
}

func TestPhase4GithubDeliveryReplayProtectsPRLifecycleAndComments(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	if err := seeders.BoardDefaults(ctx); err != nil {
		t.Fatal(err)
	}

	const secret = "gh_phase4_delivery_secret"
	services.From(ctx).Github.WebhookSecret = secret

	openPR := []byte(`{
		"action": "opened",
		"repository": {"full_name": "acme/api"},
		"pull_request": {
			"number": 88,
			"title": "Lifecycle replay guard",
			"body": "Initial PR body",
			"state": "open",
			"draft": false,
			"html_url": "https://github.com/acme/api/pull/88",
			"user": {"login": "hussain4real"}
		}
	}`)
	client.WithHeader("X-GitHub-Event", "pull_request").
		WithHeader("X-GitHub-Delivery", "pr-open-1").
		WithHeader("X-Hub-Signature-256", signGithubPayload(secret, openPR)).
		PostBody("/webhooks/github", "application/json", openPR).
		AssertOK().
		AssertJSONPath("ignored", false)

	// Replaying opened with same or new delivery ID is ignored and does not duplicate the opening message.
	for _, deliv := range []string{"pr-open-1", "pr-open-2"} {
		client.WithHeader("X-GitHub-Event", "pull_request").
			WithHeader("X-GitHub-Delivery", deliv).
			WithHeader("X-Hub-Signature-256", signGithubPayload(secret, openPR)).
			PostBody("/webhooks/github", "application/json", openPR).
			AssertOK().
			AssertJSONPath("ignored", true)
	}

	thread, err := model.Query[models.Thread]().
		WhereEq("github_repo", "acme/api").
		WhereEq("github_issue_number", 88).
		First(ctx)
	if err != nil {
		t.Fatal(err)
	}

	// Close then reopen the PR.
	closePR := []byte(`{
		"action": "closed",
		"repository": {"full_name": "acme/api"},
		"pull_request": {"number": 88, "title": "Lifecycle replay guard", "state": "closed", "html_url": "https://github.com/acme/api/pull/88", "user": {"login": "hussain4real"}}
	}`)
	client.WithHeader("X-GitHub-Event", "pull_request").
		WithHeader("X-GitHub-Delivery", "pr-close-1").
		WithHeader("X-Hub-Signature-256", signGithubPayload(secret, closePR)).
		PostBody("/webhooks/github", "application/json", closePR).
		AssertOK()

	reopenPR := []byte(`{
		"action": "reopened",
		"repository": {"full_name": "acme/api"},
		"pull_request": {"number": 88, "title": "Lifecycle replay guard", "state": "open", "html_url": "https://github.com/acme/api/pull/88", "user": {"login": "hussain4real"}}
	}`)
	client.WithHeader("X-GitHub-Event", "pull_request").
		WithHeader("X-GitHub-Delivery", "pr-reopen-1").
		WithHeader("X-Hub-Signature-256", signGithubPayload(secret, reopenPR)).
		PostBody("/webhooks/github", "application/json", reopenPR).
		AssertOK()

	// Stale replay of the closed delivery must NOT regress the reopened thread back to "done".
	client.WithHeader("X-GitHub-Event", "pull_request").
		WithHeader("X-GitHub-Delivery", "pr-close-1").
		WithHeader("X-Hub-Signature-256", signGithubPayload(secret, closePR)).
		PostBody("/webhooks/github", "application/json", closePR).
		AssertOK().
		AssertJSONPath("ignored", true).
		AssertJSONPath("reason", "duplicate github delivery")

	reloaded, err := model.Find[models.Thread](ctx, thread.ID)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Status != "open" {
		t.Fatalf("expected thread status to stay open after stale closed replay, got %q", reloaded.Status)
	}

	// Issue comment replay with same or different delivery ID does not duplicate messages.
	commentPayload := []byte(`{
		"action": "created",
		"repository": {"full_name": "acme/api"},
		"issue": {"number": 88, "title": "Lifecycle replay guard", "state": "open", "html_url": "https://github.com/acme/api/pull/88", "user": {"login": "hussain4real"}, "pull_request": {}},
		"comment": {"id": 88010, "body": "Checking replay protection", "html_url": "https://github.com/acme/api/pull/88#issuecomment-88010", "user": {"login": "teammate"}}
	}`)
	client.WithHeader("X-GitHub-Event", "issue_comment").
		WithHeader("X-GitHub-Delivery", "ic-deliv-1").
		WithHeader("X-Hub-Signature-256", signGithubPayload(secret, commentPayload)).
		PostBody("/webhooks/github", "application/json", commentPayload).
		AssertOK().
		AssertJSONPath("ignored", false)

	for _, deliv := range []string{"ic-deliv-1", "ic-deliv-2"} {
		client.WithHeader("X-GitHub-Event", "issue_comment").
			WithHeader("X-GitHub-Delivery", deliv).
			WithHeader("X-Hub-Signature-256", signGithubPayload(secret, commentPayload)).
			PostBody("/webhooks/github", "application/json", commentPayload).
			AssertOK().
			AssertJSONPath("ignored", true)
	}

	msgCount, err := model.Query[models.Message]().WhereEq("thread_id", thread.ID).Count(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if msgCount != 2 {
		t.Fatalf("expected exactly 2 messages (opening + 1 comment), got %d", msgCount)
	}
}
