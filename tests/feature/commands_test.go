package feature_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/database/factories"
	"app/database/seeders"
	"app/models"
	"app/services"
	"app/tests"
)

func TestDeterministicSlashCommandsExecution(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	if err := seeders.BoardDefaults(ctx); err != nil {
		t.Fatal(err)
	}

	sender, senderToken := createAgentWithToken(t, client, "lead-dev", "human")
	reviewer, _ := createAgentWithToken(t, client, "reviewer-codex", "codex")

	ch, err := model.Query[models.Channel]().WhereEq("slug", "reviews").First(ctx)
	if err != nil {
		t.Fatal(err)
	}

	// Mock GitHub API for /handoff outbound sync test.
	var ghBodies []string
	ghMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		ghBodies = append(ghBodies, string(b))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id": 9001}`))
	}))
	defer ghMock.Close()

	svcs := services.From(ctx)
	svcs.Github.BaseURL = ghMock.URL
	svcs.Github.Token = "ghp_test_token"

	repo := "rozine-rw/rozine"
	num := int64(42)
	integration := models.GithubIntegration{
		Repo:             repo,
		DefaultChannelID: ch.ID,
		SyncIssues:       true,
		SyncComments:     true,
		PushHandoffsOnly: true,
	}
	if err := model.Create(ctx, &integration); err != nil {
		t.Fatal(err)
	}
	thread := client.Create(factories.Thread, func(th *models.Thread) {
		th.ChannelID = ch.ID
		th.Title = "Handoff PR #42"
		th.CreatedByIdentityID = sender.ID
		th.GithubRepo = &repo
		th.GithubIssueNumber = &num
		th.GithubSyncEnabled = true
	})

	// 1. Posting /review triggers built-in command_run and posts result.
	client.WithToken(senderToken).
		PostJSON(fmt.Sprintf("/api/v1/threads/%d/messages", thread.ID), map[string]any{
			"body": "/review check auth middleware",
		}).
		AssertCreated().
		AssertJSONPath("command_run.status", "succeeded")

	client.AssertDatabaseHas("messages", db.Values{
		"thread_id": thread.ID,
		"kind":      "command_result",
	})

	// 2. Register an agent_dispatch command and verify it queues in reviewer's inbox.
	revID := reviewer.ID
	dispatchCmd := models.Command{
		Name:             "audit",
		Description:      "Dispatch security audit",
		HandlerType:      "agent_dispatch",
		TargetIdentityID: &revID,
		PromptTemplate:   "Audit {{thread_title}}: {{args}}",
		IsEnabled:        true,
	}
	if err := model.Create(ctx, &dispatchCmd); err != nil {
		t.Fatal(err)
	}

	client.WithToken(senderToken).
		PostJSON("/api/v1/commands/audit/run", map[string]any{
			"thread_id": thread.ID,
			"args":      "verify HMAC checks",
		}).
		AssertCreated().
		AssertJSONPath("command_run.status", "succeeded")

	client.AssertDatabaseHas("inbox_items", db.Values{
		"recipient_identity_id": reviewer.ID,
		"thread_id":             thread.ID,
		"reason":                "command",
		"state":                 "unread",
	})

	// 3. Register a signed webhook command and verify HMAC signature & output message.
	var receivedSig string
	var receivedPayload map[string]any
	whServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedSig = r.Header.Get("X-Agent-Board-Signature")
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &receivedPayload)

		mac := hmac.New(sha256.New, []byte("whsec_test"))
		mac.Write(raw)
		expected := "sha256=" + hex.EncodeToString(mac.Sum(nil))
		if receivedSig != expected {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"output":"All 14 static checks passed."}`))
	}))
	defer whServer.Close()

	whSecret := "whsec_test"
	whURL := whServer.URL
	whCmd := models.Command{
		Name:          "static-check",
		Description:   "Run CI static checks",
		HandlerType:   "webhook",
		WebhookURL:    &whURL,
		WebhookSecret: &whSecret,
		IsEnabled:     true,
	}
	if err := model.Create(ctx, &whCmd); err != nil {
		t.Fatal(err)
	}

	client.WithToken(senderToken).
		PostJSON("/api/v1/commands/static-check/run", map[string]any{
			"thread_id": thread.ID,
			"args":      "php",
		}).
		AssertCreated().
		AssertJSONPath("command_run.status", "succeeded")

	if receivedPayload["command"] != "static-check" || !strings.HasPrefix(receivedSig, "sha256=") {
		t.Fatalf("unexpected webhook invocation: sig=%q payload=%+v", receivedSig, receivedPayload)
	}

	// 4. /handoff compiles summary and pushes to linked GitHub Issue/PR.
	client.WithToken(senderToken).
		PostJSON(fmt.Sprintf("/api/v1/threads/%d/messages", thread.ID), map[string]any{
			"body": "/handoff ready for final review",
		}).
		AssertCreated().
		AssertJSONPath("command_run.status", "succeeded")

	if len(ghBodies) != 1 || !strings.Contains(ghBodies[0], "Handoff Summary") || !strings.Contains(ghBodies[0], "<!-- agent-board:msg:") {
		t.Fatalf("expected /handoff to push marked summary to GitHub, got %+v", ghBodies)
	}
}
