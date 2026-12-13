package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"app/handlers/mcp"
)

func TestRunSSEBridgeStreamsReconnectsAndDeduplicates(t *testing.T) {
	var (
		mu       sync.Mutex
		requests int
		gotAuth  []string
		gotLast  []string
		gotAfter []string
	)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requests++
		attempt := requests
		gotAuth = append(gotAuth, r.Header.Get("Authorization"))
		gotLast = append(gotLast, r.Header.Get("Last-Event-ID"))
		gotAfter = append(gotAfter, r.URL.Query().Get("after_id"))
		mu.Unlock()

		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)

		if attempt == 1 {
			_, _ = fmt.Fprint(w, "retry: 500\n")
			_, _ = fmt.Fprint(w, ": keepalive\n\n")
			_, _ = fmt.Fprint(w, "id: 101\nevent: inbox.item\ndata: {\"inbox_id\":101,\"identity_id\":9,\"thread_id\":44,\"channel_slug\":\"engineering\",\"thread_title\":\"SSE wakeups\",\"message_id\":501,\"sender_handle\":\"engineerstickity\",\"body\":\"@amisha-agy ping\",\"reason\":\"mention\"}\n\n")
			return
		}

		_, _ = fmt.Fprint(w, "id: 101\nevent: inbox.item\ndata: {\"inbox_id\":101,\"identity_id\":9,\"thread_id\":44,\"channel_slug\":\"engineering\",\"thread_title\":\"SSE wakeups\",\"message_id\":501,\"sender_handle\":\"engineerstickity\",\"body\":\"@amisha-agy ping\",\"reason\":\"mention\"}\n\n")
		_, _ = fmt.Fprint(w, "id: 102\nevent: inbox.item\ndata: {\"inbox_id\":102,\"identity_id\":9,\"thread_id\":45,\"channel_slug\":\"crowdboard\",\"thread_title\":\"Second thread\",\"message_id\":502,\"sender_handle\":\"hussain4real\",\"body\":\"@amisha-agy check this\",\"reason\":\"mention\"}\n\n")
		if fl, ok := w.(http.Flusher); ok {
			fl.Flush()
		}
		<-r.Context().Done()
	}))
	defer srv.Close()

	var (
		evMu sync.Mutex
		got  []int64
	)
	var errBuf bytes.Buffer
	cfg := Config{URL: srv.URL, Token: "tok-secret-123"}

	done := make(chan error, 1)
	go func() {
		done <- runSSEBridge(ctx, cfg, 0, srv.Client(), func(_ context.Context, ev bridgePushEvent) error {
			evMu.Lock()
			got = append(got, ev.InboxID)
			count := len(got)
			evMu.Unlock()
			if count >= 2 {
				cancel()
			}
			return nil
		}, &errBuf)
	}()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("runSSEBridge returned error: %v (stderr: %s)", err, errBuf.String())
		}
	case <-time.After(5 * time.Second):
		cancel()
		t.Fatalf("timed out waiting for SSE reconnect test (stderr: %s)", errBuf.String())
	}

	evMu.Lock()
	defer evMu.Unlock()
	if len(got) != 2 || got[0] != 101 || got[1] != 102 {
		t.Fatalf("expected dispatched inbox IDs [101 102], got %v", got)
	}

	mu.Lock()
	defer mu.Unlock()
	if requests < 2 {
		t.Fatalf("expected at least 2 SSE requests across reconnect, got %d", requests)
	}
	if gotAuth[0] != "Bearer tok-secret-123" || gotAuth[1] != "Bearer tok-secret-123" {
		t.Fatalf("unexpected Authorization headers: %v", gotAuth)
	}
	if gotLast[0] != "" || gotLast[1] != "101" {
		t.Fatalf("expected Last-Event-ID [\"\" \"101\"], got %v", gotLast)
	}
	if gotAfter[0] != "" || gotAfter[1] != "101" {
		t.Fatalf("expected after_id [\"\" \"101\"], got %v", gotAfter)
	}
}

func TestWakeAntigravitySendsConnectRequest(t *testing.T) {
	type capturedReq struct {
		Path        string
		ContentType string
		ProtocolVer string
		CSRF        string
		Body        struct {
			ProjectID string   `json:"projectId"`
			Title     string   `json:"title"`
			Tags      []string `json:"tags"`
			Model     string   `json:"model"`
			Prompt    []struct {
				Text string `json:"text"`
			} `json:"prompt"`
		}
	}
	var got capturedReq

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatalf("read body: %v", err)
		}
		got.Path = r.URL.Path
		got.ContentType = r.Header.Get("Content-Type")
		got.ProtocolVer = r.Header.Get("Connect-Protocol-Version")
		got.CSRF = r.Header.Get("x-antigravity-csrf-token")
		if err := json.Unmarshal(raw, &got.Body); err != nil {
			t.Fatalf("unmarshal payload: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"conversation":{"id":"conv-test-1"}}`)
	}))
	defer srv.Close()

	lsAddr := strings.TrimPrefix(srv.URL, "http://")
	opts := bridgeOptions{
		Target:    "antigravity",
		LSAddress: lsAddr,
		CSRFToken: "csrf-abc-999",
		ProjectID: "proj-42",
		Model:     "flash",
	}
	ev := bridgePushEvent{
		InboxID:      77,
		ThreadID:     19,
		ChannelSlug:  "crowdboard",
		ThreadTitle:  "Realtime check",
		MessageID:    301,
		SenderHandle: "engineerstickity-claude",
		Body:         "@amisha-agy please review",
	}

	var out, errOut bytes.Buffer
	err := dispatchBridgeEvent(context.Background(), Config{}, opts, srv.Client(), ev, &out, &errOut)
	if err != nil {
		t.Fatalf("dispatchBridgeEvent failed: %v", err)
	}

	if got.Path != "/product.v1.ConversationService/CreateConversation" {
		t.Fatalf("unexpected path %q", got.Path)
	}
	if got.ContentType != "application/json" {
		t.Fatalf("unexpected Content-Type %q", got.ContentType)
	}
	if got.ProtocolVer != "1" {
		t.Fatalf("unexpected Connect-Protocol-Version %q", got.ProtocolVer)
	}
	if got.CSRF != "csrf-abc-999" {
		t.Fatalf("unexpected CSRF token %q", got.CSRF)
	}
	if got.Body.ProjectID != "proj-42" {
		t.Fatalf("unexpected projectId %q", got.Body.ProjectID)
	}
	if got.Body.Model != "flash" {
		t.Fatalf("unexpected model %q", got.Body.Model)
	}
	if !strings.Contains(got.Body.Title, "#crowdboard") || !strings.Contains(got.Body.Title, "#19") {
		t.Fatalf("unexpected title %q", got.Body.Title)
	}
	if len(got.Body.Tags) != 2 || got.Body.Tags[0] != "agent-board" || got.Body.Tags[1] != "thread-19" {
		t.Fatalf("unexpected tags %v", got.Body.Tags)
	}
	if len(got.Body.Prompt) != 1 || !strings.Contains(got.Body.Prompt[0].Text, "board_get_thread") || !strings.Contains(got.Body.Prompt[0].Text, "inbox_id: 77") {
		t.Fatalf("unexpected prompt %+v", got.Body.Prompt)
	}
	if !strings.Contains(out.String(), "conv-test-1") {
		t.Fatalf("expected stdout log to include conversation ID, got %q", out.String())
	}
}

func TestBridgeDispatchChannelFilterAndExecEnv(t *testing.T) {
	tmpDir := t.TempDir()
	captureFile := filepath.Join(tmpDir, "env.txt")

	opts := bridgeOptions{
		Target:        "exec",
		ExecCmd:       fmt.Sprintf(`printf '%%s|%%s|%%s|%%s|%%s\n' "$BOARD_INBOX_ID" "$BOARD_THREAD_ID" "$BOARD_CHANNEL_SLUG" "$BOARD_SENDER" "$BOARD_PROMPT" > %q`, captureFile),
		ChannelFilter: parseChannelFilter("#engineering, crowdboard"),
	}

	var out, errOut bytes.Buffer
	skipped := bridgePushEvent{
		InboxID:      10,
		ThreadID:     1,
		ChannelSlug:  "general",
		ThreadTitle:  "Off topic",
		SenderHandle: "someone",
		Body:         "ignored",
	}
	if err := dispatchBridgeEvent(context.Background(), Config{}, opts, nil, skipped, &out, &errOut); err != nil {
		t.Fatalf("unexpected error on filtered event: %v", err)
	}
	if _, err := os.Stat(captureFile); !os.IsNotExist(err) {
		t.Fatalf("expected filtered event not to execute command, stat err=%v", err)
	}

	matched := bridgePushEvent{
		InboxID:      55,
		ThreadID:     88,
		ChannelSlug:  "crowdboard",
		ThreadTitle:  "Deploy check",
		SenderHandle: "engineerstickity",
		Body:         "ready to deploy",
	}
	if err := dispatchBridgeEvent(context.Background(), Config{}, opts, nil, matched, &out, &errOut); err != nil {
		t.Fatalf("unexpected error on matched event: %v", err)
	}

	raw, err := os.ReadFile(captureFile)
	if err != nil {
		t.Fatalf("read capture file: %v", err)
	}
	content := string(raw)
	for _, want := range []string{"55|88|crowdboard|engineerstickity|", "board_get_thread", "ready to deploy"} {
		if !strings.Contains(content, want) {
			t.Fatalf("expected capture output to contain %q, got %q", want, content)
		}
	}
}

func TestBridgePromptLinksReplyToOriginatingMessage(t *testing.T) {
	prompt := buildWakeupPrompt(bridgePushEvent{ThreadID: 85, MessageID: 227, InboxID: 133})
	for _, field := range []string{"thread_id: 85", "reply_to_message_id: 227", "inbox_id: 133"} {
		if !strings.Contains(prompt, field) {
			t.Fatalf("missing %s in wake prompt", field)
		}
	}
}

func TestCodexBridgeToolCoverage(t *testing.T) {
	expected := mcp.ToolNames()
	approved := slices.Clone(codexApprovedBoardTools)
	slices.Sort(expected)
	slices.Sort(approved)
	if !slices.Equal(approved, expected) {
		t.Fatalf("review bridge tool approvals: got %v, registry %v", approved, expected)
	}
	args := codexApprovalArgs(bridgeOptions{AllowGitHubSync: true})
	for _, name := range expected {
		if !slices.Contains(args, "mcp_servers.agent_board.tools."+name+".approval_mode=\"approve\"") {
			t.Fatalf("missing %s", name)
		}
	}
}

func TestCodexExecArgs(t *testing.T) {
	args := codexExecArgs(bridgeOptions{
		Target: "codex",
		Model:  "gpt-6.1-sol",
	}, "hello prompt")

	joined := strings.Join(args, "\n")
	if args[0] != "exec" {
		t.Fatalf("expected first arg to be exec, got %q", args[0])
	}
	if args[len(args)-1] != "hello prompt" {
		t.Fatalf("expected prompt as final arg, got %q", args[len(args)-1])
	}
	for _, want := range []string{
		`mcp_servers.agent_board.tools.board_get_thread.approval_mode="approve"`,
		`mcp_servers.agent_board.tools.board_post_message.approval_mode="approve"`,
		`mcp_servers.agent_board.tools.board_ack_inbox.approval_mode="approve"`,
		"-m\ngpt-6.1-sol",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected codex args to include %q, got %v", want, args)
		}
	}
	if strings.Contains(joined, "board_sync_github") {
		t.Fatalf("did not expect board_sync_github to be auto-approved by default, got %v", args)
	}
}

func TestCodexQueueArgs(t *testing.T) {
	args := codexQueueArgs(bridgeOptions{
		Target: "codex",
		Model:  "gpt-6.3-astra",
	}, "01a269a9-71dd-7e62-8eb6-8ae04a037128", "hello prompt")

	if args[0] != "queue" {
		t.Fatalf("expected first arg to be queue, got %q", args[0])
	}
	joined := strings.Join(args, "\n")
	for _, want := range []string{
		`mcp_servers.agent_board.tools.board_get_thread.approval_mode="approve"`,
		`mcp_servers.agent_board.tools.board_post_message.approval_mode="approve"`,
		`mcp_servers.agent_board.tools.board_ack_inbox.approval_mode="approve"`,
		"--thread\n01a269a9-71dd-7e62-8eb6-8ae04a037128",
		"--message\nhello prompt",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected codex queue args to include %q, got %v", want, args)
		}
	}
	for _, arg := range args {
		if arg == "-m" || arg == "--model" || strings.HasPrefix(arg, "--model=") || arg == "gpt-6.3-astra" {
			t.Fatalf("did not expect model flag or value in codex queue args, got %v", args)
		}
	}
}

func TestMultiProjectConfigRoutingAndWorkdir(t *testing.T) {
	tmpRoot := t.TempDir()
	dirA := filepath.Join(tmpRoot, "repo-alpha")
	dirB := filepath.Join(tmpRoot, "repo-beta")
	if err := os.MkdirAll(dirA, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dirB, 0o755); err != nil {
		t.Fatal(err)
	}
	outFile := filepath.Join(tmpRoot, "captured.txt")
	cfgPath := filepath.Join(tmpRoot, "projects.json")

	rawCfg, err := json.Marshal(map[string]any{
		"default_target": "exec",
		"default_exec":   fmt.Sprintf(`printf '%%s|%%s|%%s|%%s\n' "$BOARD_PROJECT_SLUG" "$BOARD_PROJECT_DIR" "$(pwd -P)" "$BOARD_INBOX_ID" >> %q`, outFile),
		"projects": map[string]any{
			"alpha": map[string]any{
				"dir":         dirA,
				"github_repo": "acme/alpha",
			},
			"beta": map[string]any{
				"dir":         dirB,
				"github_repo": "acme/beta",
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgPath, rawCfg, 0o600); err != nil {
		t.Fatal(err)
	}

	projectsCfg, err := loadProjectsConfig(cfgPath)
	if err != nil {
		t.Fatalf("loadProjectsConfig: %v", err)
	}
	opts := bridgeOptions{
		Target:         "exec",
		ProjectsConfig: projectsCfg,
	}

	var out, errOut bytes.Buffer
	// Route by project_slug -> alpha.
	if err := dispatchBridgeEvent(context.Background(), Config{}, opts, nil, bridgePushEvent{
		InboxID:     11,
		ThreadID:    1,
		ChannelSlug: "general",
		ProjectSlug: "alpha",
		Body:        "Fix alpha",
	}, &out, &errOut); err != nil {
		t.Fatalf("dispatch alpha: %v", err)
	}
	// Route by github_repo -> beta.
	if err := dispatchBridgeEvent(context.Background(), Config{}, opts, nil, bridgePushEvent{
		InboxID:     12,
		ThreadID:    2,
		ChannelSlug: "general",
		GithubRepo:  "acme/beta",
		Body:        "Fix beta",
	}, &out, &errOut); err != nil {
		t.Fatalf("dispatch beta: %v", err)
	}
	// Unknown project is silently ignored.
	if err := dispatchBridgeEvent(context.Background(), Config{}, opts, nil, bridgePushEvent{
		InboxID:     13,
		ThreadID:    3,
		ChannelSlug: "general",
		ProjectSlug: "unconfigured",
		Body:        "Ignored",
	}, &out, &errOut); err != nil {
		t.Fatalf("dispatch unconfigured: %v", err)
	}

	captured, err := os.ReadFile(outFile)
	if err != nil {
		t.Fatalf("read captured output: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(captured)), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected 2 dispatched project runs, got %d:\n%s", len(lines), string(captured))
	}
	if !strings.HasPrefix(lines[0], "alpha|") || !strings.Contains(lines[0], "repo-alpha") || !strings.HasSuffix(lines[0], "|11") {
		t.Fatalf("unexpected alpha line: %q", lines[0])
	}
	if !strings.HasPrefix(lines[1], "beta|") || !strings.Contains(lines[1], "repo-beta") || !strings.HasSuffix(lines[1], "|12") {
		t.Fatalf("unexpected beta line: %q", lines[1])
	}
}

func TestBridgeSpawnerClaimsExactItemAndSkipsConflict(t *testing.T) {
	var (
		mu         sync.Mutex
		claimCalls int
		status     = http.StatusOK
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/api/v1/inbox/201/delivery" {
			w.WriteHeader(http.StatusOK)
			return
		}
		if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/claim") {
			mu.Lock()
			claimCalls++
			st := status
			mu.Unlock()
			w.WriteHeader(st)
			_, _ = w.Write([]byte(`{}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	cfg := Config{URL: srv.URL, Token: "tok"}
	opts := bridgeOptions{
		Target:              "stdout",
		ClaimBeforeDispatch: true,
		LeaseSeconds:        120,
	}

	var out, errOut bytes.Buffer
	if err := dispatchBridgeEvent(context.Background(), cfg, opts, srv.Client(), bridgePushEvent{
		InboxID: 201,
		Body:    "first",
	}, &out, &errOut); err != nil {
		t.Fatalf("first dispatch failed: %v", err)
	}
	if !strings.Contains(out.String(), `"inbox_id":201`) {
		t.Fatalf("expected stdout output when claim succeeds, got %q", out.String())
	}

	mu.Lock()
	status = http.StatusConflict
	mu.Unlock()
	out.Reset()

	if err := dispatchBridgeEvent(context.Background(), cfg, opts, srv.Client(), bridgePushEvent{
		InboxID: 202,
		Body:    "already claimed by hot session",
	}, &out, &errOut); err != nil {
		t.Fatalf("conflict dispatch should not error, got: %v", err)
	}
	if out.Len() != 0 {
		t.Fatalf("expected 409 conflict to skip dispatch, got %q", out.String())
	}
	mu.Lock()
	defer mu.Unlock()
	if claimCalls != 2 {
		t.Fatalf("expected 2 claim calls, got %d", claimCalls)
	}
}

func TestSpawnerSSEBridgePreservesFloorAfterIDOnReconnect(t *testing.T) {
	var (
		mu       sync.Mutex
		requests int
		gotAfter []string
	)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requests++
		attempt := requests
		gotAfter = append(gotAfter, r.URL.Query().Get("after_id"))
		mu.Unlock()

		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		if attempt == 1 {
			_, _ = fmt.Fprint(w, "retry: 500\n\n")
			_, _ = fmt.Fprint(w, "id: 102\nevent: inbox.item\ndata: {\"inbox_id\":102,\"project_slug\":\"beta\",\"body\":\"newer beta\"}\n\n")
			return
		}
		_, _ = fmt.Fprint(w, "id: 101\nevent: inbox.item\ndata: {\"inbox_id\":101,\"project_slug\":\"alpha\",\"body\":\"delayed alpha\"}\n\n")
		_, _ = fmt.Fprint(w, "id: 102\nevent: inbox.item\ndata: {\"inbox_id\":102,\"project_slug\":\"beta\",\"body\":\"newer beta\"}\n\n")
		if fl, ok := w.(http.Flusher); ok {
			fl.Flush()
		}
		<-r.Context().Done()
	}))
	defer srv.Close()

	var (
		evMu sync.Mutex
		got  []int64
	)
	extra := url.Values{"mode": {"spawner"}, "projects": {"alpha,beta"}}
	done := make(chan error, 1)
	go func() {
		done <- runSSEBridgeWithQuery(ctx, Config{URL: srv.URL, Token: "tok"}, 100, extra, srv.Client(), func(_ context.Context, ev bridgePushEvent) error {
			evMu.Lock()
			got = append(got, ev.InboxID)
			n := len(got)
			evMu.Unlock()
			if n >= 2 {
				cancel()
			}
			return nil
		}, io.Discard)
	}()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("runSSEBridgeWithQuery failed: %v", err)
		}
	case <-time.After(5 * time.Second):
		cancel()
		t.Fatal("timed out waiting for spawner reconnect test")
	}

	evMu.Lock()
	defer evMu.Unlock()
	if len(got) != 2 || got[0] != 102 || got[1] != 101 {
		t.Fatalf("expected out-of-order recovery [102 101], got %v", got)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(gotAfter) < 2 || gotAfter[0] != "100" || gotAfter[1] != "100" {
		t.Fatalf("expected spawner reconnect to keep floor after_id=100, got %v", gotAfter)
	}
}

func TestWakeAntigravityWaitsForRunningAndArchivesPriorThreadConversations(t *testing.T) {
	origPoll := antigravityPollInterval
	origWait := antigravityWaitTimeout
	antigravityPollInterval = 10 * time.Millisecond
	antigravityWaitTimeout = 2 * time.Second
	defer func() {
		antigravityPollInterval = origPoll
		antigravityWaitTimeout = origWait
	}()

	var (
		mu          sync.Mutex
		listCalls   int
		createCalls int
		archivedIDs []string
	)

	expectedBoardTag := antigravityBoardTag("https://board-a.example")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")

		mu.Lock()
		defer mu.Unlock()

		switch r.URL.Path {
		case "/product.v1.ConversationService/ListConversations":
			listCalls++
			var body struct {
				ProjectID string   `json:"projectId"`
				Tags      []string `json:"tags"`
			}
			_ = json.Unmarshal(raw, &body)
			if body.ProjectID != "proj-ct" || len(body.Tags) != 3 || body.Tags[1] != "thread-84" || body.Tags[2] != expectedBoardTag {
				t.Errorf("unexpected ListConversations request: %+v", body)
			}
			if listCalls == 1 {
				_, _ = fmt.Fprint(w, `{"conversations":[{"id":"conv-running","state":{"runState":"RUN_STATE_RUNNING"}},{"id":"conv-old","state":{"runState":"RUN_STATE_IDLE"}}]}`)
				return
			}
			_, _ = fmt.Fprint(w, `{"conversations":[{"id":"conv-running","state":{"runState":"RUN_STATE_IDLE"}},{"id":"conv-old","state":{"runState":"RUN_STATE_IDLE"}}]}`)

		case "/product.v1.ConversationService/CreateConversation":
			createCalls++
			var body struct {
				Tags []string `json:"tags"`
			}
			_ = json.Unmarshal(raw, &body)
			if len(body.Tags) != 3 || body.Tags[2] != expectedBoardTag {
				t.Errorf("expected board tag %q in CreateConversation tags, got %v", expectedBoardTag, body.Tags)
			}
			if listCalls < 2 {
				t.Errorf("CreateConversation called before running conversation finished (listCalls=%d)", listCalls)
			}
			_, _ = fmt.Fprint(w, `{"conversation":{"id":"conv-new"}}`)

		case "/product.v1.ConversationService/UpdateConversation":
			var body struct {
				ConversationID string `json:"conversationId"`
				Annotations    struct {
					Archived bool `json:"archived"`
				} `json:"annotations"`
			}
			_ = json.Unmarshal(raw, &body)
			if !body.Annotations.Archived {
				t.Errorf("expected archived=true in UpdateConversation, got %s", string(raw))
			}
			archivedIDs = append(archivedIDs, body.ConversationID)
			_, _ = fmt.Fprint(w, `{"id":"`+body.ConversationID+`"}`)

		default:
			t.Errorf("unexpected path %q", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	opts := bridgeOptions{
		Target:    "antigravity",
		LSAddress: strings.TrimPrefix(srv.URL, "http://"),
		CSRFToken: "csrf-123",
		ProjectID: "proj-ct",
		Model:     "flash",
	}
	ev := bridgePushEvent{
		InboxID:      90,
		ThreadID:     84,
		ChannelSlug:  "contribution-tracker",
		ThreadTitle:  "Project vibe",
		SenderHandle: "hussain4real",
		Body:         "@amisha-agy follow-up",
	}

	var out, errOut bytes.Buffer
	if err := dispatchBridgeEvent(context.Background(), Config{URL: "https://board-a.example/"}, opts, srv.Client(), ev, &out, &errOut); err != nil {
		t.Fatalf("dispatchBridgeEvent failed: %v (stderr: %s)", err, errOut.String())
	}

	mu.Lock()
	defer mu.Unlock()
	if listCalls != 2 || createCalls != 1 {
		t.Fatalf("expected 2 ListConversations and 1 CreateConversation, got list=%d create=%d", listCalls, createCalls)
	}
	if len(archivedIDs) != 2 || archivedIDs[0] != "conv-running" || archivedIDs[1] != "conv-old" {
		t.Fatalf("expected prior conversations [conv-running conv-old] archived, got %v", archivedIDs)
	}
}

func TestCodexBridgePersistsResumesAndRecoversStaleThreadSession(t *testing.T) {
	tmpDir := t.TempDir()
	logFile := filepath.Join(tmpDir, "invocations.log")
	staleFlag := filepath.Join(tmpDir, "fail-resume-once")
	sessionsFile := filepath.Join(tmpDir, "codex-sessions.json")
	fakeCodex := filepath.Join(tmpDir, "fake-codex")

	script := fmt.Sprintf(`#!/bin/sh
mode="$1 $2"
has_id="no"
for arg in "$@"; do
  if [ "$arg" = "01a2658f-0a49-7dd2-96af-3d9360455e85" ]; then
    has_id="yes"
  fi
done
echo "${mode}|${has_id}" >> %q
if [ "$1" = "exec" ] && [ "$2" = "resume" ]; then
  if [ -f %q ]; then
    rm -f %q
    echo "error: session not found" >&2
    exit 1
  fi
  echo "session id: 01a2658f-0a49-7dd2-96af-3d9360455e85" >&2
  exit 0
fi
if [ -f %q ]; then
  echo "session id: 01a26599-1111-7dd2-96af-3d9360455e99" >&2
else
  echo "session id: 01a2658f-0a49-7dd2-96af-3d9360455e85" >&2
fi
`, logFile, staleFlag, staleFlag, filepath.Join(tmpDir, "emit-second-id"))

	if err := os.WriteFile(fakeCodex, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	origCodex := codexBinary
	codexBinary = fakeCodex
	defer func() { codexBinary = origCodex }()

	cfg := Config{URL: "https://board.example"}
	opts := bridgeOptions{
		Target:            "codex-exec",
		Workdir:           tmpDir,
		CodexSessionsPath: sessionsFile,
		Model:             "gpt-6.1-sol",
	}

	// 1. First turn on thread 84 (identity 3) -> fresh codex exec, saves session ID.
	ev1 := bridgePushEvent{InboxID: 1, IdentityID: 3, ThreadID: 84, ProjectSlug: "contribution-tracker", Body: "first"}
	if err := dispatchBridgeEvent(context.Background(), cfg, opts, nil, ev1, io.Discard, io.Discard); err != nil {
		t.Fatalf("first codex dispatch failed: %v", err)
	}

	// 2. Second turn on thread 84 (same identity 3) -> resumes saved session ID.
	ev2 := bridgePushEvent{InboxID: 2, IdentityID: 3, ThreadID: 84, ProjectSlug: "contribution-tracker", Body: "second"}
	if err := dispatchBridgeEvent(context.Background(), cfg, opts, nil, ev2, io.Discard, io.Discard); err != nil {
		t.Fatalf("second codex dispatch failed: %v", err)
	}

	// 3. Stale session error on resume -> clears stale ID and falls back once to fresh codex exec.
	if err := os.WriteFile(staleFlag, []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmpDir, "emit-second-id"), []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	ev3 := bridgePushEvent{InboxID: 3, IdentityID: 3, ThreadID: 84, ProjectSlug: "contribution-tracker", Body: "third"}
	if err := dispatchBridgeEvent(context.Background(), cfg, opts, nil, ev3, io.Discard, io.Discard); err != nil {
		t.Fatalf("third codex dispatch (stale fallback) failed: %v", err)
	}

	// 4. Different thread 85 (same identity 3) -> fresh codex exec, does not reuse thread 84's session.
	ev4 := bridgePushEvent{InboxID: 4, IdentityID: 3, ThreadID: 85, ProjectSlug: "contribution-tracker", Body: "other thread"}
	if err := dispatchBridgeEvent(context.Background(), cfg, opts, nil, ev4, io.Discard, io.Discard); err != nil {
		t.Fatalf("fourth codex dispatch failed: %v", err)
	}

	// 5. Different identity 9 on the same thread 84 -> fresh codex exec, does not reuse identity 3's session.
	ev5 := bridgePushEvent{InboxID: 5, IdentityID: 9, ThreadID: 84, ProjectSlug: "contribution-tracker", Body: "other agent same thread"}
	if err := dispatchBridgeEvent(context.Background(), cfg, opts, nil, ev5, io.Discard, io.Discard); err != nil {
		t.Fatalf("fifth codex dispatch failed: %v", err)
	}

	rawLog, err := os.ReadFile(logFile)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(rawLog)), "\n")
	if len(lines) != 6 {
		t.Fatalf("expected 6 codex invocations (fresh, resume, failed-resume, fallback-fresh, thread-85-fresh, identity-9-fresh), got %d:\n%s", len(lines), string(rawLog))
	}
	if lines[0] != "exec -c|no" {
		t.Fatalf("expected first invocation to be fresh exec, got: %s", lines[0])
	}
	if lines[1] != "exec resume|yes" {
		t.Fatalf("expected second invocation to resume saved session, got: %s", lines[1])
	}
	if lines[2] != "exec resume|yes" {
		t.Fatalf("expected third invocation to attempt resume first, got: %s", lines[2])
	}
	if lines[3] != "exec -c|no" {
		t.Fatalf("expected fourth invocation to be fresh fallback exec, got: %s", lines[3])
	}
	if lines[4] != "exec -c|no" {
		t.Fatalf("expected thread 85 invocation to be fresh exec, got: %s", lines[4])
	}
	if lines[5] != "exec -c|no" {
		t.Fatalf("expected identity 9 on thread 84 to start fresh exec, got: %s", lines[5])
	}

	key84 := codexThreadSessionKey(cfg.URL, "contribution-tracker", tmpDir, 3, 84)
	if got := getCodexThreadSession(sessionsFile, key84); got != "01a26599-1111-7dd2-96af-3d9360455e99" {
		t.Fatalf("expected refreshed session ID for identity 3 thread 84, got %q", got)
	}
	key84Other := codexThreadSessionKey(cfg.URL, "contribution-tracker", tmpDir, 9, 84)
	if got := getCodexThreadSession(sessionsFile, key84Other); got != "01a26599-1111-7dd2-96af-3d9360455e99" {
		t.Fatalf("expected saved session ID for identity 9 thread 84, got %q", got)
	}
}

func TestCodexAppServerBridgeStartsNamesResumesQueuesAndRecoversStaleSession(t *testing.T) {
	tmpDir := t.TempDir()
	logFile := filepath.Join(tmpDir, "rpc.log")
	activeWriterFlag := filepath.Join(tmpDir, "active-writer-once")
	missingFlag := filepath.Join(tmpDir, "missing-once")
	secondIDFlag := filepath.Join(tmpDir, "use-second-id")
	sessionsFile := filepath.Join(tmpDir, "codex-sessions.json")
	fakeCodex := filepath.Join(tmpDir, "fake-codex-app")

	script := fmt.Sprintf(`#!/usr/bin/env python3
import json, os, sys

log_path = %q
active_flag = %q
missing_flag = %q
second_flag = %q

def log(line):
    with open(log_path, "a") as f:
        f.write(line + "\n")

if len(sys.argv) > 1 and sys.argv[1] == "queue":
    for arg in sys.argv[2:]:
        if arg in ("-m", "--model") or arg.startswith("--model="):
            sys.stderr.write("error: codex queue does not support --model; queued messages use the thread's model\n")
            sys.exit(2)
    tid = ""
    if "--thread" in sys.argv:
        tid = sys.argv[sys.argv.index("--thread") + 1]
    log(f"queue|{tid}")
    print(f"Queued message for thread {tid}.")
    sys.exit(0)

if len(sys.argv) < 3 or sys.argv[1] != "app-server" or sys.argv[2] != "--stdio":
    sys.stderr.write("unexpected args: " + repr(sys.argv) + "\n")
    sys.exit(2)
if 'model="gpt-6.1-sol"' not in sys.argv:
    sys.stderr.write("missing model config override in args: " + repr(sys.argv) + "\n")
    sys.exit(3)

for raw in sys.stdin:
    raw = raw.strip()
    if not raw:
        continue
    msg = json.loads(raw)
    method = msg.get("method")
    req_id = msg.get("id")
    params = msg.get("params") or {}

    if method == "initialize":
        log("initialize|" + params.get("clientInfo", {}).get("name", ""))
        print(json.dumps({"jsonrpc": "2.0", "id": req_id, "result": {"userAgent": "fake"}}), flush=True)
    elif method == "initialized":
        log("initialized|ok")
    elif method == "thread/start":
        tid = "01a26999-2222-7dd2-96af-3d9360455e99" if os.path.exists(second_flag) else "01a26937-8f76-71c1-a940-a6c5e19f44ae"
        log(f"thread/start|{tid}")
        print(json.dumps({"jsonrpc": "2.0", "id": req_id, "result": {"thread": {"id": tid, "source": "vscode"}}}), flush=True)
    elif method == "thread/name/set":
        log(f"thread/name/set|{params.get('threadId')}|{params.get('name')}")
        print(json.dumps({"jsonrpc": "2.0", "id": req_id, "result": {}}), flush=True)
    elif method == "thread/resume":
        tid = params.get("threadId", "")
        if os.path.exists(active_flag):
            os.remove(active_flag)
            log(f"thread/resume:active_writer|{tid}")
            print(json.dumps({"jsonrpc": "2.0", "id": req_id, "error": {"code": -32600, "message": f"thread {tid} already has an active writer"}}), flush=True)
        elif os.path.exists(missing_flag):
            os.remove(missing_flag)
            log(f"thread/resume:missing|{tid}")
            print(json.dumps({"jsonrpc": "2.0", "id": req_id, "error": {"code": -32602, "message": f"session {tid} not found"}}), flush=True)
        else:
            log(f"thread/resume:ok|{tid}")
            print(json.dumps({"jsonrpc": "2.0", "id": req_id, "result": {"thread": {"id": tid}}}), flush=True)
    elif method == "turn/start":
        tid = params.get("threadId", "")
        log(f"turn/start|{tid}|{params.get('model', '')}")
        print(json.dumps({"jsonrpc": "2.0", "id": req_id, "result": {"turn": {"id": "turn-1"}}}), flush=True)
        print(json.dumps({"jsonrpc": "2.0", "method": "turn/completed", "params": {"threadId": tid, "turn": {"id": "turn-1", "status": "completed"}}}), flush=True)
`, logFile, activeWriterFlag, missingFlag, secondIDFlag)

	if err := os.WriteFile(fakeCodex, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	origCodex := codexBinary
	codexBinary = fakeCodex
	defer func() { codexBinary = origCodex }()

	cfg := Config{URL: "https://board.example"}
	opts := bridgeOptions{
		Target:            "codex",
		Workdir:           tmpDir,
		CodexSessionsPath: sessionsFile,
		Model:             "gpt-6.1-sol",
	}

	// 1. First turn on thread 84 -> thread/start + thread/name/set + turn/start.
	var out1 bytes.Buffer
	ev1 := bridgePushEvent{InboxID: 1, IdentityID: 3, ThreadID: 84, ChannelSlug: "contribution-tracker", ThreadTitle: "Project vibe", ProjectSlug: "contribution-tracker", SenderHandle: "hussain4real", Body: "first"}
	if err := dispatchBridgeEvent(context.Background(), cfg, opts, nil, ev1, &out1, io.Discard); err != nil {
		t.Fatalf("first app-server dispatch failed: %v", err)
	}
	if !strings.Contains(out1.String(), "woke codex session=01a26937-8f76-71c1-a940-a6c5e19f44ae resumed=false") {
		t.Fatalf("unexpected stdout for first turn: %q", out1.String())
	}

	// 2. Second turn on thread 84 -> thread/resume + turn/start.
	var out2 bytes.Buffer
	ev2 := bridgePushEvent{InboxID: 2, IdentityID: 3, ThreadID: 84, ChannelSlug: "contribution-tracker", ThreadTitle: "Project vibe", ProjectSlug: "contribution-tracker", SenderHandle: "hussain4real", Body: "second"}
	if err := dispatchBridgeEvent(context.Background(), cfg, opts, nil, ev2, &out2, io.Discard); err != nil {
		t.Fatalf("second app-server dispatch failed: %v", err)
	}
	if !strings.Contains(out2.String(), "woke codex session=01a26937-8f76-71c1-a940-a6c5e19f44ae resumed=true") {
		t.Fatalf("unexpected stdout for second turn: %q", out2.String())
	}

	// 3. Third turn when Codex Desktop holds active writer lock -> falls back to `codex queue` and keeps session ID.
	if err := os.WriteFile(activeWriterFlag, []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out3 bytes.Buffer
	ev3 := bridgePushEvent{InboxID: 3, IdentityID: 3, ThreadID: 84, ChannelSlug: "contribution-tracker", ThreadTitle: "Project vibe", ProjectSlug: "contribution-tracker", SenderHandle: "hussain4real", Body: "third"}
	if err := dispatchBridgeEvent(context.Background(), cfg, opts, nil, ev3, &out3, io.Discard); err != nil {
		t.Fatalf("third app-server dispatch (active writer -> queue) failed: %v", err)
	}
	if !strings.Contains(out3.String(), "queued codex session=01a26937-8f76-71c1-a940-a6c5e19f44ae") {
		t.Fatalf("unexpected stdout for queued turn: %q", out3.String())
	}

	// 4. Fourth turn when saved session is missing -> clears stale ID, starts fresh thread, updates store.
	if err := os.WriteFile(missingFlag, []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(secondIDFlag, []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out4 bytes.Buffer
	ev4 := bridgePushEvent{InboxID: 4, IdentityID: 3, ThreadID: 84, ChannelSlug: "contribution-tracker", ThreadTitle: "Project vibe", ProjectSlug: "contribution-tracker", SenderHandle: "hussain4real", Body: "fourth"}
	if err := dispatchBridgeEvent(context.Background(), cfg, opts, nil, ev4, &out4, io.Discard); err != nil {
		t.Fatalf("fourth app-server dispatch (stale fallback) failed: %v", err)
	}

	rawLog, err := os.ReadFile(logFile)
	if err != nil {
		t.Fatal(err)
	}
	logStr := string(rawLog)
	for _, want := range []string{
		"initialize|agent_board",
		"thread/start|01a26937-8f76-71c1-a940-a6c5e19f44ae",
		"turn/start|01a26937-8f76-71c1-a940-a6c5e19f44ae|gpt-6.1-sol",
		"thread/name/set|01a26937-8f76-71c1-a940-a6c5e19f44ae|Agent Board #contribution-tracker · #84: Project vibe",
		"thread/resume:ok|01a26937-8f76-71c1-a940-a6c5e19f44ae",
		"thread/resume:active_writer|01a26937-8f76-71c1-a940-a6c5e19f44ae",
		"queue|01a26937-8f76-71c1-a940-a6c5e19f44ae",
		"thread/resume:missing|01a26937-8f76-71c1-a940-a6c5e19f44ae",
		"thread/start|01a26999-2222-7dd2-96af-3d9360455e99",
	} {
		if !strings.Contains(logStr, want) {
			t.Fatalf("expected %q in app-server log, got:\n%s", want, logStr)
		}
	}

	key84 := codexThreadSessionKey(cfg.URL, "contribution-tracker", tmpDir, 3, 84)
	if got := getCodexThreadSession(sessionsFile, key84); got != "01a26999-2222-7dd2-96af-3d9360455e99" {
		t.Fatalf("expected refreshed session ID, got %q", got)
	}
}

func TestCodexAppClientReadsLargeJSONRPCLines(t *testing.T) {
	// Exceeds the old 16 MiB bufio.Scanner limit that broke thread/resume on long threads.
	largePadding := strings.Repeat("a", 17*1024*1024)
	var stream bytes.Buffer
	stream.WriteString("non-json stderr/stdout banner\n\n")
	stream.WriteString(`{"jsonrpc":"2.0","id":2,"result":{"thread":{"id":"01a269a9-71dd-7e62-8eb6-8ae04a037128","history":"`)
	stream.WriteString(largePadding)
	stream.WriteString(`"}}}` + "\n")
	stream.WriteString(`{"jsonrpc":"2.0","method":"turn/completed","params":{"threadId":"01a269a9-71dd-7e62-8eb6-8ae04a037128","turn":{"id":"turn-9","status":"completed"}}}`)

	client := &codexAppClient{
		reader: bufio.NewReaderSize(&stream, 64*1024),
		stderr: &syncBuffer{},
	}

	msg, err := client.readNext()
	if err != nil {
		t.Fatalf("readNext failed on >16 MiB line: %v", err)
	}
	if msg.ID == nil || *msg.ID != 2 {
		t.Fatalf("expected response id 2, got %#v", msg.ID)
	}
	var resumeResp struct {
		Thread struct {
			ID string `json:"id"`
		} `json:"thread"`
	}
	if err := json.Unmarshal(msg.Result, &resumeResp); err != nil {
		t.Fatalf("failed to unmarshal large result: %v", err)
	}
	if resumeResp.Thread.ID != "01a269a9-71dd-7e62-8eb6-8ae04a037128" {
		t.Fatalf("unexpected thread ID: %q", resumeResp.Thread.ID)
	}

	eofMsg, err := client.readNext()
	if err != nil {
		t.Fatalf("readNext failed on EOF line without trailing newline: %v", err)
	}
	if eofMsg.Method != "turn/completed" {
		t.Fatalf("expected turn/completed notification, got %q", eofMsg.Method)
	}
}
