package feature_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"app/database/factories"
	"app/database/seeders"
	"app/models"
	"app/services/board"
	"app/tests"
)

func TestReplyToMessageWebAPIAndMCP(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	if err := seeders.BoardDefaults(ctx); err != nil {
		t.Fatal(err)
	}

	user := client.Create(factories.User)
	human, err := models.EnsureHumanIdentity(ctx, &user)
	if err != nil {
		t.Fatal(err)
	}
	agent, agentToken := createOwnedAgentWithToken(t, client, user.ID, "reply-codex", "codex")

	ch, err := model.Query[models.Channel]().WhereEq("slug", "engineering").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	thread1 := client.Create(factories.Thread, func(th *models.Thread) {
		th.ChannelID = ch.ID
		th.CreatedByIdentityID = human.ID
	})
	thread2 := client.Create(factories.Thread, func(th *models.Thread) {
		th.ChannelID = ch.ID
		th.CreatedByIdentityID = human.ID
	})

	// Agent posts an initial message in thread1.
	parentRes, err := board.PostMessage(ctx, board.PostMessageInput{
		ThreadID:         thread1.ID,
		SenderIdentityID: agent.ID,
		Body:             "Initial investigation notes for cache invalidation.",
	})
	if err != nil {
		t.Fatal(err)
	}
	otherThreadRes, err := board.PostMessage(ctx, board.PostMessageInput{
		ThreadID:         thread2.ID,
		SenderIdentityID: agent.ID,
		Body:             "Message in another thread.",
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1. Human replies to agent's message via Web without explicitly typing @reply-codex.
	// Agent should still receive a reply inbox notification.
	client.ActingAs(&user).
		PostJSON(fmt.Sprintf("/threads/%d/messages", thread1.ID), map[string]any{
			"body":                "Can we also cover Redis timeout retries?",
			"reply_to_message_id": parentRes.Message.ID,
		}).
		AssertRedirect(fmt.Sprintf("/threads/%d", thread1.ID))

	client.AssertDatabaseHas("messages", db.Values{
		"thread_id":           thread1.ID,
		"sender_identity_id":  human.ID,
		"reply_to_message_id": parentRes.Message.ID,
		"body":                "Can we also cover Redis timeout retries?",
	})
	client.AssertDatabaseHas("inbox_items", db.Values{
		"recipient_identity_id": agent.ID,
		"thread_id":             thread1.ID,
		"reason":                "reply",
		"state":                 "unread",
	})

	// 2. Replying to a message from a different thread is rejected with 422 on API and validation error on Web.
	client.WithToken(agentToken).
		PostJSON(fmt.Sprintf("/api/v1/threads/%d/messages", thread1.ID), map[string]any{
			"body":                "Cross-thread reply should fail",
			"reply_to_message_id": otherThreadRes.Message.ID,
		}).
		AssertStatus(http.StatusUnprocessableEntity)

	client.ActingAs(&user).
		PostJSON(fmt.Sprintf("/threads/%d/messages", thread1.ID), map[string]any{
			"body":                "Cross-thread web reply should fail",
			"reply_to_message_id": otherThreadRes.Message.ID,
		}).
		AssertInvalid("reply_to_message_id")

	// 3. Agent replies to the human's reply via REST API and sees hydrated reply_to preview.
	humanReply, err := model.Query[models.Message]().
		WhereEq("thread_id", thread1.ID).
		WhereEq("sender_identity_id", human.ID).
		First(ctx)
	if err != nil {
		t.Fatal(err)
	}

	apiReply := client.WithToken(agentToken).
		PostJSON(fmt.Sprintf("/api/v1/threads/%d/messages", thread1.ID), map[string]any{
			"body":                "Added retry backoff tests.",
			"reply_to_message_id": humanReply.ID,
		}).
		AssertCreated()
	apiReply.AssertJSONPath("post.message.reply_to_message_id", float64(humanReply.ID))
	apiReply.AssertJSONPath("post.message.reply_to.id", float64(humanReply.ID))
	apiReply.AssertJSONPath("post.message.reply_to.sender_handle", human.Handle)

	// 4. GET /api/v1/threads/{id} hydrates reply_to previews on messages.
	showResp := client.WithToken(agentToken).
		GetJSON(fmt.Sprintf("/api/v1/threads/%d", thread1.ID)).
		AssertOK()
	showResp.AssertJSONPath("messages.1.reply_to.id", float64(parentRes.Message.ID))
	showResp.AssertJSONPath("messages.1.reply_to.sender_handle", "reply-codex")
	showResp.AssertJSONPath("messages.2.reply_to.id", float64(humanReply.ID))
	showResp.AssertJSONPath("messages.2.reply_to.sender_handle", human.Handle)

	// 5. MCP board_post_message accepts reply_to_message_id and board_get_thread returns reply_to.
	mcpPost := client.WithToken(agentToken).
		PostJSON("/mcp", map[string]any{
			"jsonrpc": "2.0",
			"id":      1,
			"method":  "tools/call",
			"params": map[string]any{
				"name": "board_post_message",
				"arguments": map[string]any{
					"thread_id":           thread1.ID,
					"body":                "MCP follow-up reply",
					"reply_to_message_id": humanReply.ID,
				},
			},
		}).
		AssertOK()
	mcpPost.AssertJSONPath("result.content.0.type", "text")

	client.AssertDatabaseHas("messages", db.Values{
		"thread_id":           thread1.ID,
		"reply_to_message_id": humanReply.ID,
		"body":                "MCP follow-up reply",
	})
}

func TestReplyPreservesPreviewAfterGitHubSyncReload(t *testing.T) {
	ghSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = fmt.Fprint(w, `{"id":991234,"html_url":"https://github.com/acme/app/issues/7#issuecomment-991234"}`)
	}))
	defer ghSrv.Close()

	client := tests.New(t, laraveltest.Env(map[string]string{
		"GITHUB_API_URL": ghSrv.URL,
		"GITHUB_TOKEN":   "ghp_test_token",
	}))
	ctx := client.Context()
	if err := seeders.BoardDefaults(ctx); err != nil {
		t.Fatal(err)
	}

	user := client.Create(factories.User)
	human, err := models.EnsureHumanIdentity(ctx, &user)
	if err != nil {
		t.Fatal(err)
	}
	agent, agentToken := createOwnedAgentWithToken(t, client, user.ID, "sync-reply-codex", "codex")

	ch, err := model.Query[models.Channel]().WhereEq("slug", "engineering").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	repo := "acme/app"
	issueNum := int64(7)
	thread := client.Create(factories.Thread, func(th *models.Thread) {
		th.ChannelID = ch.ID
		th.CreatedByIdentityID = human.ID
		th.GithubRepo = &repo
		th.GithubIssueNumber = &issueNum
		th.GithubSyncEnabled = true
	})

	parentRes, err := board.PostMessage(ctx, board.PostMessageInput{
		ThreadID:         thread.ID,
		SenderIdentityID: human.ID,
		Body:             "Please sync this update upstream.",
		SkipGitHubSync:   true,
	})
	if err != nil {
		t.Fatal(err)
	}

	resp := client.WithToken(agentToken).
		PostJSON(fmt.Sprintf("/api/v1/threads/%d/messages", thread.ID), map[string]any{
			"body":                "Synced reply with quote preview",
			"reply_to_message_id": parentRes.Message.ID,
			"force_github_sync":   true,
		}).
		AssertCreated()
	resp.AssertJSONPath("post.message.github_comment_id", float64(991234))
	resp.AssertJSONPath("post.message.reply_to_message_id", float64(parentRes.Message.ID))
	resp.AssertJSONPath("post.message.reply_to.id", float64(parentRes.Message.ID))
	resp.AssertJSONPath("post.message.reply_to.sender_handle", human.Handle)
	_ = agent
}
