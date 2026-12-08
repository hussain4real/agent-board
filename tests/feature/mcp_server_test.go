package feature_test

import (
	"encoding/json"
	"testing"

	"go.laravel.com/model"

	"app/database/seeders"
	"app/models"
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

	// tools/list returns all 12 tools.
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
	if len(listPayload.Result.Tools) != 12 {
		t.Fatalf("expected 12 MCP tools, got %d", len(listPayload.Result.Tools))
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
