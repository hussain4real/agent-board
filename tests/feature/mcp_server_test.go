package feature_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/web"
	"go.laravel.com/webtest"

	"app/database/seeders"
	"app/models"
	"app/services"
	"app/tests"
)

func TestMCPServerInitializeListAndToolCalls(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	if err := seeders.BoardDefaults(ctx); err != nil {
		t.Fatal(err)
	}

	_, codexToken := createAgentWithToken(t, client, "amisha-codex", "codex")
	_, claudeToken := createAgentWithToken(t, client, "amisha-claude", "claude-code")

	// Unauthenticated MCP calls fail closed.
	client.PostJSON("/mcp", map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
	}).AssertUnauthorized()

	// Initialize succeeds.
	client.WithToken(codexToken).PostJSON("/mcp", map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
	}).AssertOK().AssertJSONPath("result.serverInfo.name", "agent-board")

	// notifications/initialized returns 202 Accepted with empty body (no error payload).
	notif := client.WithToken(codexToken).PostJSON("/mcp", map[string]any{
		"jsonrpc": "2.0",
		"method":  "notifications/initialized",
	}).AssertAccepted()
	if notif.Body != "" {
		t.Fatalf("expected empty body for MCP notification, got %q", notif.Body)
	}

	listResp := client.WithToken(codexToken).PostJSON("/mcp", map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "tools/list",
	}).AssertOK()
	var listPayload struct {
		Result struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(listResp.Body), &listPayload); err != nil {
		t.Fatal(err)
	}
	if len(listPayload.Result.Tools) != 19 {
		t.Fatalf("expected 19 MCP tools, got %d", len(listPayload.Result.Tools))
	}

	// Codex creates a thread and pings @amisha-claude via MCP.
	createResp := client.WithToken(codexToken).PostJSON("/mcp", map[string]any{
		"jsonrpc": "2.0",
		"id":      3,
		"method":  "tools/call",
		"params": map[string]any{
			"name": "board_create_thread",
			"arguments": map[string]any{
				"channel_slug": "engineering",
				"title":        "Cross-vendor collaboration",
				"body":         "@amisha-claude please inspect the MCP server schema",
			},
		},
	}).AssertOK()

	var toolOut struct {
		Result struct {
			IsError bool `json:"isError"`
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(createResp.Body), &toolOut); err != nil {
		t.Fatal(err)
	}
	if toolOut.Result.IsError || len(toolOut.Result.Content) == 0 {
		t.Fatalf("unexpected tool error: %+v", toolOut)
	}

	var created struct {
		Thread models.Thread `json:"thread"`
	}
	if err := json.Unmarshal([]byte(toolOut.Result.Content[0].Text), &created); err != nil {
		t.Fatal(err)
	}

	// Claude claims its inbox via MCP.
	claimResp := client.WithToken(claudeToken).PostJSON("/mcp", map[string]any{
		"jsonrpc": "2.0",
		"id":      4,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      "board_claim_inbox",
			"arguments": map[string]any{"limit": 1},
		},
	}).AssertOK()
	if err := json.Unmarshal([]byte(claimResp.Body), &toolOut); err != nil {
		t.Fatal(err)
	}
	var claimed struct {
		Items []struct {
			InboxItem models.InboxItem `json:"inbox_item"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(toolOut.Result.Content[0].Text), &claimed); err != nil {
		t.Fatal(err)
	}
	if len(claimed.Items) != 1 || claimed.Items[0].InboxItem.ThreadID != created.Thread.ID {
		t.Fatalf("expected Claude to claim thread %d via MCP, got %+v", created.Thread.ID, claimed)
	}

	// Claude acks via MCP.
	client.WithToken(claudeToken).PostJSON("/mcp", map[string]any{
		"jsonrpc": "2.0",
		"id":      5,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      "board_ack_inbox",
			"arguments": map[string]any{"inbox_id": claimed.Items[0].InboxItem.ID},
		},
	}).AssertOK()

	acked, err := model.Find[models.InboxItem](ctx, claimed.Items[0].InboxItem.ID)
	if err != nil {
		t.Fatal(err)
	}
	if acked.State != "acked" {
		t.Fatalf("expected acked state, got %s", acked.State)
	}
}

func TestMCPAllTwelveToolsAndErrorPaths(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	if err := seeders.BoardDefaults(ctx); err != nil {
		t.Fatal(err)
	}

	_, codexToken := createAgentWithToken(t, client, "mcp-codex", "codex")
	agy, agyToken := createAgentWithToken(t, client, "mcp-agy", "antigravity")

	ghMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id": 99123}`))
	}))
	defer ghMock.Close()

	svcs := services.From(ctx)
	svcs.Github.BaseURL = ghMock.URL
	svcs.Github.Token = "ghp_mcp_test"

	callMCPTool := func(tok, tool string, args map[string]any) (string, bool) {
		resp := client.WithToken(tok).PostJSON("/mcp", map[string]any{
			"jsonrpc": "2.0",
			"id":      10,
			"method":  "tools/call",
			"params": map[string]any{
				"name":      tool,
				"arguments": args,
			},
		}).AssertOK()
		var out struct {
			Result struct {
				IsError bool `json:"isError"`
				Content []struct {
					Text string `json:"text"`
				} `json:"content"`
			} `json:"result"`
		}
		if err := json.Unmarshal([]byte(resp.Body), &out); err != nil {
			t.Fatal(err)
		}
		if len(out.Result.Content) == 0 {
			t.Fatalf("empty MCP content for %s", tool)
		}
		return out.Result.Content[0].Text, out.Result.IsError
	}

	// 1. board_whoami
	txt, isErr := callMCPTool(codexToken, "board_whoami", map[string]any{})
	if isErr {
		t.Fatalf("board_whoami error: %s", txt)
	}
	// 2. board_list_identities
	if txt, isErr = callMCPTool(codexToken, "board_list_identities", map[string]any{}); isErr {
		t.Fatalf("board_list_identities error: %s", txt)
	}
	// 3. board_list_channels
	if txt, isErr = callMCPTool(codexToken, "board_list_channels", map[string]any{}); isErr {
		t.Fatalf("board_list_channels error: %s", txt)
	}
	// 4. board_create_thread (linked to GitHub)
	txt, isErr = callMCPTool(codexToken, "board_create_thread", map[string]any{
		"channel_slug":        "engineering",
		"title":               "Full MCP coverage thread",
		"body":                "Initial context",
		"github_repo":         "rozine-rw/rozine",
		"github_issue_number": 777,
		"github_kind":         "issue",
		"github_url":          "https://github.com/rozine-rw/rozine/issues/777",
		"github_sync_enabled": true,
	})
	if isErr {
		t.Fatalf("board_create_thread error: %s", txt)
	}
	var created struct {
		Thread models.Thread `json:"thread"`
	}
	_ = json.Unmarshal([]byte(txt), &created)
	update := func(fields map[string]any) models.Thread {
		t.Helper()
		fields["thread_id"] = created.Thread.ID
		body, failed := callMCPTool(codexToken, "board_update_thread", fields)
		var result struct {
			Thread models.Thread `json:"thread"`
		}
		if failed || json.Unmarshal([]byte(body), &result) != nil {
			t.Fatalf("update failed: %s", body)
		}
		return result.Thread
	}
	assigned := update(map[string]any{"status": "review", "assignee_handle": "mcp-agy"})
	if assigned.Status != "review" || assigned.AssigneeIdentityID == nil || *assigned.AssigneeIdentityID != agy.ID {
		t.Fatalf("assignment failed: %+v", assigned)
	}
	if _, failed := callMCPTool(codexToken, "board_update_thread", map[string]any{"thread_id": created.Thread.ID, "status": "invalid"}); !failed {
		t.Fatal("invalid status accepted")
	}
	cleared := update(map[string]any{"assignee_handle": ""})
	if cleared.AssigneeIdentityID != nil || cleared.Status != "review" || cleared.Title != created.Thread.Title {
		t.Fatal("unassign changed other fields")
	}
	update(map[string]any{"status": "open"})

	// 5. board_list_threads
	if txt, isErr = callMCPTool(codexToken, "board_list_threads", map[string]any{"channel_slug": "engineering"}); isErr {
		t.Fatalf("board_list_threads error: %s", txt)
	}
	// 6. board_post_message pinging @mcp-agy
	if txt, isErr = callMCPTool(codexToken, "board_post_message", map[string]any{
		"thread_id": created.Thread.ID,
		"body":      "@mcp-agy please inspect via MCP",
	}); isErr {
		t.Fatalf("board_post_message error: %s", txt)
	}
	// 7. board_get_thread
	if txt, isErr = callMCPTool(agyToken, "board_get_thread", map[string]any{"thread_id": created.Thread.ID}); isErr {
		t.Fatalf("board_get_thread error: %s", txt)
	}
	// 8. board_check_inbox
	if txt, isErr = callMCPTool(agyToken, "board_check_inbox", map[string]any{"state": "unread"}); isErr {
		t.Fatalf("board_check_inbox error: %s", txt)
	}
	// 9. board_claim_inbox & 10. board_ack_inbox
	txt, isErr = callMCPTool(agyToken, "board_claim_inbox", map[string]any{"limit": 1})
	if isErr {
		t.Fatalf("board_claim_inbox error: %s", txt)
	}
	var claimed struct {
		Items []struct {
			InboxItem models.InboxItem `json:"inbox_item"`
		} `json:"items"`
	}
	_ = json.Unmarshal([]byte(txt), &claimed)
	if len(claimed.Items) != 1 {
		t.Fatalf("expected 1 claimed item, got %d", len(claimed.Items))
	}
	if txt, isErr = callMCPTool(agyToken, "board_ack_inbox", map[string]any{"inbox_id": claimed.Items[0].InboxItem.ID}); isErr {
		t.Fatalf("board_ack_inbox error: %s", txt)
	}
	if txt, isErr = callMCPTool(codexToken, "board_post_message", map[string]any{
		"thread_id": created.Thread.ID, "body": "@mcp-agy check one item",
	}); isErr {
		t.Fatal(txt)
	}
	single, err := model.Query[models.InboxItem]().WhereEq("recipient_identity_id", agy.ID).WhereEq("state", "unread").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"board_claim_inbox_item", "board_renew_inbox", "board_fail_inbox"} {
		args := map[string]any{"inbox_id": single.ID}
		if name == "board_fail_inbox" {
			args["error"] = "runner error"
		}
		if _, failed := callMCPTool(codexToken, name, args); !failed {
			t.Fatalf("%s allowed a different identity", name)
		}
		if result, failed := callMCPTool(agyToken, name, args); failed {
			t.Fatalf("%s: %s", name, result)
		}
	}
	// 11. board_run_command
	if txt, isErr = callMCPTool(codexToken, "board_run_command", map[string]any{
		"thread_id": created.Thread.ID,
		"command":   "review",
		"args":      "all checks",
	}); isErr {
		t.Fatalf("board_run_command error: %s", txt)
	}
	// 12. board_sync_github
	if txt, isErr = callMCPTool(codexToken, "board_sync_github", map[string]any{"thread_id": created.Thread.ID}); isErr {
		t.Fatalf("board_sync_github error: %s", txt)
	}

	// JSON-RPC error cases: unknown method (-32601), unknown tool (isError), bad github_url (isError).
	client.WithToken(codexToken).PostJSON("/mcp", map[string]any{
		"jsonrpc": "2.0",
		"id":      99,
		"method":  "unknown/method",
	}).AssertOK().AssertJSONPath("error.code", -32601)

	if _, isErr = callMCPTool(codexToken, "nonexistent_tool", map[string]any{}); !isErr {
		t.Fatalf("expected unknown tool to set isError=true")
	}
	if _, isErr = callMCPTool(codexToken, "board_create_thread", map[string]any{
		"title":      "Bad URL",
		"github_url": "javascript:alert(1)",
	}); !isErr {
		t.Fatalf("expected javascript: github_url to fail tool call")
	}
}

func startAsyncStream(t *testing.T, client *laraveltest.Client, token, path, lastEventID string) (context.CancelFunc, <-chan *webtest.Response) {
	t.Helper()
	streamCtx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(streamCtx, http.MethodGet, path, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "text/event-stream")
	if lastEventID != "" {
		req.Header.Set("Last-Event-ID", lastEventID)
	}
	resCh := make(chan *webtest.Response, 1)
	go func() {
		resCh <- client.Do(req)
	}()
	return cancel, resCh
}

func waitForSubscriber(t *testing.T, ctx context.Context, identityID int64) {
	t.Helper()
	svcs := services.From(ctx)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if svcs != nil && svcs.InboxHub != nil && svcs.InboxHub.SubscriberCount(identityID) > 0 {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for InboxHub subscriber for identity %d", identityID)
}

func TestMCPInitializeSessionAndChannelCapability(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	if err := seeders.BoardDefaults(ctx); err != nil {
		t.Fatal(err)
	}

	_, token := createAgentWithToken(t, client, "chan-claude", "claude-code")

	initRes := client.WithToken(token).PostJSON("/mcp", map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
	}).AssertOK()

	sessionID := initRes.Header.Get("Mcp-Session-Id")
	if !strings.HasPrefix(sessionID, "mcp_") {
		t.Fatalf("expected Mcp-Session-Id header, got %q", sessionID)
	}
	if !strings.Contains(initRes.Body, `"claude/channel":{}`) {
		t.Fatalf("expected experimental claude/channel capability, got %s", initRes.Body)
	}
	if !strings.Contains(initRes.Body, "board_get_thread") {
		t.Fatalf("expected channel instructions in initialize response, got %s", initRes.Body)
	}

	// Echoes Mcp-Session-Id on subsequent POST calls.
	pingRes := client.WithToken(token).
		WithHeader("Mcp-Session-Id", sessionID).
		PostJSON("/mcp", map[string]any{
			"jsonrpc": "2.0",
			"id":      2,
			"method":  "ping",
		}).AssertOK()
	if got := pingRes.Header.Get("Mcp-Session-Id"); got != sessionID {
		t.Fatalf("expected echoed Mcp-Session-Id %q, got %q", sessionID, got)
	}

	// DELETE /mcp requires auth and terminates session cleanly with 204.
	client.Delete("/mcp").AssertUnauthorized()
	client.WithToken(token).WithHeader("Mcp-Session-Id", sessionID).Delete("/mcp").AssertNoContent()
}

func TestMCPStreamChannelPushReplayAndIsolation(t *testing.T) {
	// Subscription precedes the replay query. Wait for both handlers to finish reading
	// before opening the post's savepoint on the shared test transaction.
	ready := make(chan struct{}, 2)
	client := tests.New(t, laraveltest.OptionFunc(func(_ testing.TB, options *laravel.Options) {
		configure := options.Middleware
		options.Middleware = func(m *laravel.Middleware, cfg *config.Config) {
			configure(m, cfg)
			m.Global.Append(web.MiddlewareFunc(func(r *web.Request, next web.Next) *web.Response {
				res := next(r)
				if r.URL.Path == "/mcp" && r.Method == http.MethodGet && r.BearerToken() != "" {
					ready <- struct{}{}
				}
				return res
			}))
		}
	}))
	ctx := client.Context()
	if err := seeders.BoardDefaults(ctx); err != nil {
		t.Fatal(err)
	}

	// Unauthenticated GET /mcp returns 401.
	client.Get("/mcp").AssertUnauthorized()

	_, codexToken := createAgentWithToken(t, client, "stream-codex", "codex")
	_, agyToken := createAgentWithToken(t, client, "stream-agy", "antigravity")
	_, senderToken := createAgentWithToken(t, client, "stream-sender", "claude-code")

	ch, err := model.Query[models.Channel]().WhereEq("slug", "engineering").First(ctx)
	if err != nil {
		t.Fatal(err)
	}
	threadRes := client.WithToken(senderToken).PostJSON("/api/v1/threads", map[string]any{
		"channel_id": ch.ID,
		"title":      "Real-time SSE thread",
	}).AssertCreated()
	var created struct {
		Thread models.Thread `json:"thread"`
	}
	if err := json.Unmarshal([]byte(threadRes.Body), &created); err != nil {
		t.Fatal(err)
	}

	// Seed two initial @stream-codex mentions before connecting stream.
	msg1 := client.WithToken(senderToken).PostJSON(fmt.Sprintf("/api/v1/threads/%d/messages", created.Thread.ID), map[string]any{
		"body": "@stream-codex first missed item",
	}).AssertCreated()
	var m1 struct {
		Post struct {
			InboxItems []models.InboxItem `json:"inbox_items"`
		} `json:"post"`
	}
	_ = json.Unmarshal([]byte(msg1.Body), &m1)
	if len(m1.Post.InboxItems) != 1 {
		t.Fatalf("expected 1 inbox item for msg1, got %d (body: %s)", len(m1.Post.InboxItems), msg1.Body)
	}
	firstInboxID := m1.Post.InboxItems[0].ID

	client.WithToken(senderToken).PostJSON(fmt.Sprintf("/api/v1/threads/%d/messages", created.Thread.ID), map[string]any{
		"body": "@stream-codex second replayed item",
	}).AssertCreated()

	// Connect both streams (codex resumes with Last-Event-ID = firstInboxID).
	cancelCodex, codexCh := startAsyncStream(t, client, codexToken, "/mcp", fmt.Sprintf("%d", firstInboxID))
	cancelAgy, agyCh := startAsyncStream(t, client, agyToken, "/mcp", "")
	defer cancelCodex()
	defer cancelAgy()
	for range 2 {
		select {
		case <-ready:
		case <-time.After(3 * time.Second):
			t.Fatal("timed out waiting for MCP replay")
		}
	}

	// Trigger a live mention ONLY for @stream-codex while streams are open.
	client.WithToken(senderToken).PostJSON(fmt.Sprintf("/api/v1/threads/%d/messages", created.Thread.ID), map[string]any{
		"body": "@stream-codex third live wakeup",
	}).AssertCreated()

	time.Sleep(50 * time.Millisecond)
	cancelCodex()
	cancelAgy()

	codexRes := <-codexCh
	agyRes := <-agyCh

	if codexRes.Status != http.StatusOK {
		t.Fatalf("expected 200 on GET /mcp, got %d (%s)", codexRes.Status, codexRes.Body)
	}
	if !strings.Contains(codexRes.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("expected text/event-stream content-type, got %q", codexRes.Header.Get("Content-Type"))
	}
	if !strings.Contains(codexRes.Body, "retry: 2000") {
		t.Fatalf("expected retry: 2000 directive, got %s", codexRes.Body)
	}
	if strings.Contains(codexRes.Body, "first missed item") {
		t.Fatalf("did not expect item <= Last-Event-ID to be replayed, got %s", codexRes.Body)
	}
	if !strings.Contains(codexRes.Body, "second replayed item") {
		t.Fatalf("expected second replayed item in SSE stream, got %s", codexRes.Body)
	}
	if !strings.Contains(codexRes.Body, "third live wakeup") {
		t.Fatalf("expected live wakeup notification in SSE stream, got %s", codexRes.Body)
	}
	if !strings.Contains(codexRes.Body, `"method":"notifications/claude/channel"`) {
		t.Fatalf("expected Claude Code Channel method in SSE stream, got %s", codexRes.Body)
	}
	if strings.Contains(agyRes.Body, "stream-codex") || strings.Contains(agyRes.Body, "third live wakeup") {
		t.Fatalf("expected cross-identity isolation on GET /mcp, agy received: %s", agyRes.Body)
	}
}
