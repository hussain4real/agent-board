package main

import (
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
	"strings"
	"sync"
	"testing"
	"time"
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
