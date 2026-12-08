package feature_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/database/seeders"
	"app/models"
	"app/services"
	"app/tests"
)

func signGithubPayload(secret string, payload []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(payload)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func TestGithubWebhookSyncLoopPreventionAndOutboundPush(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	if err := seeders.BoardDefaults(ctx); err != nil {
		t.Fatal(err)
	}

	agent, agentToken := createAgentWithToken(t, client, "amisha-claude", "claude-code")
	ch, err := model.Query[models.Channel]().WhereEq("slug", "engineering").First(ctx)
	if err != nil {
		t.Fatal(err)
	}

	secret := "gh_secret_123"
	integration := models.GithubIntegration{
		Repo:             "rozine-rw/rozine",
		DefaultChannelID: ch.ID,
		WebhookSecret:    &secret,
		SyncIssues:       true,
		SyncComments:     true,
		PushHandoffsOnly: true,
	}
	if err := model.Create(ctx, &integration); err != nil {
		t.Fatal(err)
	}

	issuePayload := []byte(`{
		"action": "opened",
		"repository": {"full_name": "rozine-rw/rozine"},
		"issue": {
			"number": 512,
			"title": "Add settlement guard",
			"body": "Initial issue body",
			"state": "open",
			"html_url": "https://github.com/rozine-rw/rozine/issues/512",
			"user": {"login": "amisha"}
		}
	}`)

	// Missing / bad signature fails closed with 401.
	client.WithHeader("X-GitHub-Event", "issues").
		PostJSON("/webhooks/github", map[string]any{"repository": map[string]any{"full_name": "rozine-rw/rozine"}}).
		AssertUnauthorized()

	// Valid signature creates 1:1 linked thread.
	client.WithHeader("X-GitHub-Event", "issues").
		WithHeader("X-Hub-Signature-256", signGithubPayload(secret, issuePayload)).
		PostBody("/webhooks/github", "application/json", issuePayload).
		AssertOK()

	thread, err := model.Query[models.Thread]().
		WhereEq("github_repo", "rozine-rw/rozine").
		WhereEq("github_issue_number", 512).
		First(ctx)
	if err != nil {
		t.Fatal(err)
	}

	// Issue comment mentioning @amisha-claude queues in agent's unread inbox.
	commentPayload := []byte(`{
		"action": "created",
		"repository": {"full_name": "rozine-rw/rozine"},
		"issue": {
			"number": 512,
			"title": "Add settlement guard",
			"state": "open",
			"html_url": "https://github.com/rozine-rw/rozine/issues/512",
			"user": {"login": "amisha"}
		},
		"comment": {
			"id": 77001,
			"body": "@amisha-claude please inspect the webhook handler",
			"html_url": "https://github.com/rozine-rw/rozine/issues/512#issuecomment-77001",
			"user": {"login": "teammate"}
		}
	}`)

	client.WithHeader("X-GitHub-Event", "issue_comment").
		WithHeader("X-Hub-Signature-256", signGithubPayload(secret, commentPayload)).
		PostBody("/webhooks/github", "application/json", commentPayload).
		AssertOK()

	client.AssertDatabaseHas("inbox_items", db.Values{
		"recipient_identity_id": agent.ID,
		"thread_id":             thread.ID,
		"reason":                "github_sync",
		"state":                 "unread",
	})

	// Duplicate comment ID is ignored.
	client.WithHeader("X-GitHub-Event", "issue_comment").
		WithHeader("X-Hub-Signature-256", signGithubPayload(secret, commentPayload)).
		PostBody("/webhooks/github", "application/json", commentPayload).
		AssertOK().
		AssertJSONPath("ignored", true)

	// Comment originating from agent-board marker is ignored (no loop).
	loopPayload := []byte(`{
		"action": "created",
		"repository": {"full_name": "rozine-rw/rozine"},
		"issue": {"number": 512, "title": "Add settlement guard", "state": "open", "html_url": "https://github.com/rozine-rw/rozine/issues/512", "user": {"login": "amisha"}},
		"comment": {
			"id": 77002,
			"body": "Echoed back\n\n<!-- agent-board:msg:10 -->",
			"html_url": "https://github.com/rozine-rw/rozine/issues/512#issuecomment-77002",
			"user": {"login": "bot"}
		}
	}`)
	client.WithHeader("X-GitHub-Event", "issue_comment").
		WithHeader("X-Hub-Signature-256", signGithubPayload(secret, loopPayload)).
		PostBody("/webhooks/github", "application/json", loopPayload).
		AssertOK().
		AssertJSONPath("ignored", true)

	// Outbound push sends marked comment to GitHub API and persists github_comment_id.
	var pushedBody string
	ghMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		pushedBody = string(raw)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id": 88001}`))
	}))
	defer ghMock.Close()

	svcs := services.From(ctx)
	svcs.Github.BaseURL = ghMock.URL
	svcs.Github.Token = "ghp_test"

	client.WithToken(agentToken).
		PostJSON(fmt.Sprintf("/api/v1/threads/%d/messages", thread.ID), map[string]any{
			"body":              "Verified webhook handler and added tests.",
			"force_github_sync": true,
		}).
		AssertCreated().
		AssertJSONPath("post.message.github_comment_id", 88001)

	if !strings.Contains(pushedBody, "<!-- agent-board:msg:") {
		t.Fatalf("expected outbound push to include loop marker, got %q", pushedBody)
	}
}

func TestConnectGithubCommandCreatesIntegration(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()

	client.Command("board:connect-github --repo=rozine-rw/rozine --channel=engineering").
		AssertSuccessful()

	integration, err := model.Query[models.GithubIntegration]().WhereEq("repo", "rozine-rw/rozine").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !integration.SyncIssues || !integration.SyncComments || !integration.PushHandoffsOnly {
		t.Fatalf("unexpected integration flags: %+v", integration)
	}
}
