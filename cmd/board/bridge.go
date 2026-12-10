package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type bridgePushEvent struct {
	InboxID      int64     `json:"inbox_id"`
	IdentityID   int64     `json:"identity_id"`
	ThreadID     int64     `json:"thread_id"`
	ChannelSlug  string    `json:"channel_slug"`
	ThreadTitle  string    `json:"thread_title"`
	MessageID    int64     `json:"message_id"`
	SenderHandle string    `json:"sender_handle"`
	Body         string    `json:"body"`
	Reason       string    `json:"reason"`
	CreatedAt    time.Time `json:"created_at"`
}

type bridgeOptions struct {
	Target         string
	LSAddress      string
	CSRFToken      string
	ProjectID      string
	EnvironmentID  string
	Model          string
	CodexMCPServer string
	ExecCmd        string
	Workdir        string
	ChannelFilter  map[string]struct{}
	ReplayUnread   bool
	AfterID        int64
	AutoAck        bool
}

func defaultBridgeTarget() string {
	if strings.TrimSpace(os.Getenv("ANTIGRAVITY_LS_ADDRESS")) != "" {
		return "antigravity"
	}
	return "stdout"
}

func parseChannelFilter(raw string) map[string]struct{} {
	out := make(map[string]struct{})
	for _, part := range strings.Split(raw, ",") {
		slug := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(part)), "#")
		if slug != "" {
			out[slug] = struct{}{}
		}
	}
	return out
}

func validateBridgeOptions(opts bridgeOptions) error {
	switch opts.Target {
	case "antigravity":
		if strings.TrimSpace(opts.LSAddress) == "" || strings.TrimSpace(opts.CSRFToken) == "" {
			return errors.New("antigravity target requires ANTIGRAVITY_LS_ADDRESS and ANTIGRAVITY_CSRF_TOKEN (run inside an Antigravity terminal or pass --ls-address and --csrf-token)")
		}
	case "codex", "stdout":
	case "exec":
		if strings.TrimSpace(opts.ExecCmd) == "" {
			return errors.New("--exec is required when --target is exec")
		}
	default:
		return fmt.Errorf("unsupported --target %q (expected antigravity, codex, exec, or stdout)", opts.Target)
	}
	return nil
}

func cmdBridge(args []string) error {
	fs := flag.NewFlagSet("bridge", flag.ExitOnError)
	target := fs.String("target", "", "Wakeup target: antigravity, codex, exec, or stdout (defaults to antigravity when ANTIGRAVITY_LS_ADDRESS is set, else stdout)")
	lsAddress := fs.String("ls-address", "", "Antigravity Language Server host:port (defaults to $ANTIGRAVITY_LS_ADDRESS)")
	csrfToken := fs.String("csrf-token", "", "Antigravity CSRF token (defaults to $ANTIGRAVITY_CSRF_TOKEN)")
	projectID := fs.String("project-id", "", "Optional Antigravity projectId (defaults to $ANTIGRAVITY_PROJECT_ID)")
	environmentID := fs.String("environment-id", "", "Optional Antigravity environmentId")
	model := fs.String("model", "", "Model override (defaults to \"flash\" for antigravity; optional -m override for codex)")
	codexMCPServer := fs.String("codex-mcp-server", "agent_board", "Codex MCP server key in config.toml for headless tool approvals")
	execCmd := fs.String("exec", "", "Shell command invoked per event when --target=exec")
	workdir := fs.String("workdir", "", "Working directory for codex or exec commands")
	channels := fs.String("channel", "", "Optional comma-separated channel slugs to filter (e.g. engineering,general)")
	replayUnread := fs.Bool("replay-unread", false, "Replay existing unread inbox items on startup")
	afterID := fs.Int64("after-id", -1, "Start SSE stream after this inbox ID (-1 auto-detects from unread items)")
	autoAck := fs.Bool("auto-ack", false, "Automatically ack inbox items after dispatch succeeds")
	_ = fs.Parse(args)

	resolvedTarget := strings.ToLower(strings.TrimSpace(*target))
	if resolvedTarget == "" {
		resolvedTarget = defaultBridgeTarget()
	}
	resolvedLSAddress := strings.TrimSpace(*lsAddress)
	if resolvedLSAddress == "" {
		resolvedLSAddress = strings.TrimSpace(os.Getenv("ANTIGRAVITY_LS_ADDRESS"))
	}
	resolvedCSRFToken := strings.TrimSpace(*csrfToken)
	if resolvedCSRFToken == "" {
		resolvedCSRFToken = strings.TrimSpace(os.Getenv("ANTIGRAVITY_CSRF_TOKEN"))
	}
	resolvedProjectID := strings.TrimSpace(*projectID)
	if resolvedProjectID == "" {
		resolvedProjectID = strings.TrimSpace(os.Getenv("ANTIGRAVITY_PROJECT_ID"))
	}

	opts := bridgeOptions{
		Target:        resolvedTarget,
		LSAddress:     resolvedLSAddress,
		CSRFToken:     resolvedCSRFToken,
		ProjectID:     resolvedProjectID,
		EnvironmentID: strings.TrimSpace(*environmentID),
		Model:          strings.TrimSpace(*model),
		CodexMCPServer: strings.TrimSpace(*codexMCPServer),
		ExecCmd:        strings.TrimSpace(*execCmd),
		Workdir:       strings.TrimSpace(*workdir),
		ChannelFilter: parseChannelFilter(*channels),
		ReplayUnread:  *replayUnread,
		AfterID:       *afterID,
		AutoAck:       *autoAck,
	}
	if opts.Target == "antigravity" && opts.Model == "" {
		opts.Model = "flash"
	}
	if err := validateBridgeOptions(opts); err != nil {
		return err
	}

	cfg, err := loadConfig()
	if err != nil {
		return err
	}

	startAfterID := opts.AfterID
	if startAfterID < 0 {
		if opts.ReplayUnread {
			startAfterID = 0
		} else {
			maxID, err := fetchMaxUnreadInboxID(cfg)
			if err != nil {
				fmt.Fprintf(os.Stderr, "warning: could not inspect current unread inbox (%v); starting from after_id=0\n", err)
				startAfterID = 0
			} else {
				startAfterID = maxID
			}
		}
	}

	streamClient := newSSEStreamClient()
	apiClient := &http.Client{Timeout: 30 * time.Second}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	fmt.Fprintf(os.Stderr, "Agent Board bridge listening on %s/api/v1/inbox/stream (target=%s, after_id=%d)\n", cfg.URL, opts.Target, startAfterID)

	return runSSEBridge(ctx, cfg, startAfterID, streamClient, func(callCtx context.Context, ev bridgePushEvent) error {
		return dispatchBridgeEvent(callCtx, cfg, opts, apiClient, ev, os.Stdout, os.Stderr)
	}, os.Stderr)
}

func fetchMaxUnreadInboxID(cfg Config) (int64, error) {
	raw, _, err := doAPI(cfg, http.MethodGet, "/api/v1/inbox?state=unread", nil)
	if err != nil {
		return 0, err
	}
	var env claimEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return 0, err
	}
	var maxID int64
	for _, item := range env.Items {
		if item.InboxItem.ID > maxID {
			maxID = item.InboxItem.ID
		}
	}
	return maxID, nil
}

func newSSEStreamClient() *http.Client {
	dialer := &net.Dialer{
		Timeout:   10 * time.Second,
		KeepAlive: 30 * time.Second,
	}
	return &http.Client{
		Timeout: 0,
		Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			DialContext:           dialer.DialContext,
			ResponseHeaderTimeout: 15 * time.Second,
			IdleConnTimeout:       90 * time.Second,
		},
	}
}

func runSSEBridge(
	ctx context.Context,
	cfg Config,
	startAfterID int64,
	streamClient *http.Client,
	onEvent func(context.Context, bridgePushEvent) error,
	errOut io.Writer,
) error {
	if streamClient == nil {
		streamClient = newSSEStreamClient()
	}
	if errOut == nil {
		errOut = io.Discard
	}

	lastID := startAfterID
	processed := make(map[int64]struct{})
	baseRetry := 2 * time.Second
	consecutiveFailures := 0

	for {
		if ctx.Err() != nil {
			return nil
		}

		streamURL := cfg.URL + "/api/v1/inbox/stream"
		if lastID > 0 {
			streamURL += "?after_id=" + strconv.FormatInt(lastID, 10)
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, streamURL, nil)
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+cfg.Token)
		req.Header.Set("Accept", "text/event-stream")
		req.Header.Set("Cache-Control", "no-cache")
		if lastID > 0 {
			req.Header.Set("Last-Event-ID", strconv.FormatInt(lastID, 10))
		}

		resp, err := streamClient.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			consecutiveFailures++
			wait := sseReconnectDelay(baseRetry, consecutiveFailures)
			fmt.Fprintf(errOut, "stream connect error: %v (reconnecting in %s)\n", err, wait)
			if !sleepWithContext(ctx, wait) {
				return nil
			}
			continue
		}

		if resp.StatusCode != http.StatusOK {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
			_ = resp.Body.Close()
			if ctx.Err() != nil {
				return nil
			}
			consecutiveFailures++
			wait := sseReconnectDelay(baseRetry, consecutiveFailures)
			fmt.Fprintf(errOut, "stream HTTP %d: %s (reconnecting in %s)\n", resp.StatusCode, strings.TrimSpace(string(body)), wait)
			if !sleepWithContext(ctx, wait) {
				return nil
			}
			continue
		}

		consecutiveFailures = 0
		nextID, nextRetry, streamErr := consumeSSEStream(ctx, resp.Body, lastID, baseRetry, func(ev bridgePushEvent) {
			if ev.InboxID > 0 {
				if _, seen := processed[ev.InboxID]; seen {
					return
				}
				processed[ev.InboxID] = struct{}{}
				if ev.InboxID > lastID {
					lastID = ev.InboxID
				}
			}
			if onEvent != nil {
				if err := onEvent(ctx, ev); err != nil {
					fmt.Fprintf(errOut, "bridge dispatch error (inbox=%d): %v\n", ev.InboxID, err)
				}
			}
		}, errOut)
		_ = resp.Body.Close()

		if nextID > lastID {
			lastID = nextID
		}
		baseRetry = nextRetry

		if ctx.Err() != nil {
			return nil
		}
		if streamErr != nil && !errors.Is(streamErr, io.EOF) {
			fmt.Fprintf(errOut, "stream closed: %v (reconnecting in %s)\n", streamErr, baseRetry)
		}
		if !sleepWithContext(ctx, baseRetry) {
			return nil
		}
	}
}

func sseReconnectDelay(base time.Duration, failures int) time.Duration {
	if base < 500*time.Millisecond {
		base = 500 * time.Millisecond
	}
	if failures <= 1 {
		return base
	}
	delay := base
	for i := 1; i < failures && delay < 10*time.Second; i++ {
		delay *= 2
	}
	if delay > 10*time.Second {
		return 10 * time.Second
	}
	return delay
}

func sleepWithContext(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func consumeSSEStream(
	ctx context.Context,
	body io.Reader,
	lastID int64,
	retryDelay time.Duration,
	onEvent func(bridgePushEvent),
	errOut io.Writer,
) (int64, time.Duration, error) {
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 0, 64*1024), 2*1024*1024)

	var eventID string
	var eventName string
	var dataLines []string

	flush := func() {
		if len(dataLines) == 0 {
			eventID = ""
			eventName = ""
			return
		}
		if parsedID, err := strconv.ParseInt(strings.TrimSpace(eventID), 10, 64); err == nil && parsedID > lastID {
			lastID = parsedID
		}
		payload := strings.Join(dataLines, "\n")
		name := strings.TrimSpace(eventName)
		eventID = ""
		eventName = ""
		dataLines = dataLines[:0]

		if name != "" && name != "inbox.item" {
			return
		}
		var ev bridgePushEvent
		if err := json.Unmarshal([]byte(payload), &ev); err != nil {
			fmt.Fprintf(errOut, "sse payload decode error: %v\n", err)
			return
		}
		if ev.InboxID > lastID {
			lastID = ev.InboxID
		}
		onEvent(ev)
	}

	for scanner.Scan() {
		if ctx.Err() != nil {
			return lastID, retryDelay, ctx.Err()
		}
		line := strings.TrimSuffix(scanner.Text(), "\r")
		if line == "" {
			flush()
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		field, value, hasColon := strings.Cut(line, ":")
		if hasColon && strings.HasPrefix(value, " ") {
			value = value[1:]
		}
		switch field {
		case "id":
			eventID = value
		case "event":
			eventName = value
		case "data":
			dataLines = append(dataLines, value)
		case "retry":
			if ms, err := strconv.Atoi(strings.TrimSpace(value)); err == nil {
				d := time.Duration(ms) * time.Millisecond
				if d < 500*time.Millisecond {
					d = 500 * time.Millisecond
				}
				if d > 30*time.Second {
					d = 30 * time.Second
				}
				retryDelay = d
			}
		}
	}
	if len(dataLines) > 0 && ctx.Err() == nil {
		flush()
	}
	return lastID, retryDelay, scanner.Err()
}

func buildWakeupPrompt(ev bridgePushEvent) string {
	channel := strings.TrimSpace(ev.ChannelSlug)
	if channel == "" {
		channel = "board"
	}
	sender := strings.TrimPrefix(strings.TrimSpace(ev.SenderHandle), "@")
	if sender == "" {
		sender = "teammate"
	}
	title := strings.TrimSpace(ev.ThreadTitle)
	if title == "" {
		title = fmt.Sprintf("Thread #%d", ev.ThreadID)
	}
	return fmt.Sprintf(
		"You received a real-time Agent Board notification from @%s in #%s (thread #%d: %s, inbox #%d):\n\n%s\n\nInstructions:\n1. Call `board_get_thread` with `thread_id: %d` to inspect the full thread context.\n2. Handle the request and reply with `board_post_message`.\n3. Call `board_ack_inbox` with `inbox_id: %d` once done.",
		sender,
		channel,
		ev.ThreadID,
		title,
		ev.InboxID,
		strings.TrimSpace(ev.Body),
		ev.ThreadID,
		ev.InboxID,
	)
}

func dispatchBridgeEvent(
	ctx context.Context,
	cfg Config,
	opts bridgeOptions,
	apiClient *http.Client,
	ev bridgePushEvent,
	out io.Writer,
	errOut io.Writer,
) error {
	if len(opts.ChannelFilter) > 0 {
		slug := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(ev.ChannelSlug)), "#")
		if _, ok := opts.ChannelFilter[slug]; !ok {
			return nil
		}
	}
	if apiClient == nil {
		apiClient = &http.Client{Timeout: 30 * time.Second}
	}

	prompt := buildWakeupPrompt(ev)
	var dispatchErr error
	switch opts.Target {
	case "antigravity":
		var convID string
		convID, dispatchErr = wakeAntigravity(ctx, apiClient, opts, ev, prompt)
		if dispatchErr == nil {
			fmt.Fprintf(out, "woke antigravity conversation=%s inbox=%d thread=%d channel=#%s sender=@%s\n",
				convID, ev.InboxID, ev.ThreadID, ev.ChannelSlug, strings.TrimPrefix(ev.SenderHandle, "@"))
		}
	case "codex":
		cmd := exec.CommandContext(ctx, "codex", codexExecArgs(opts, prompt)...)
		if opts.Workdir != "" {
			cmd.Dir = opts.Workdir
		}
		cmd.Stdout = out
		cmd.Stderr = errOut
		dispatchErr = cmd.Run()
	case "exec":
		cmd := exec.CommandContext(ctx, "sh", "-c", opts.ExecCmd)
		if opts.Workdir != "" {
			cmd.Dir = opts.Workdir
		}
		cmd.Stdout = out
		cmd.Stderr = errOut
		cmd.Env = append(os.Environ(),
			fmt.Sprintf("BOARD_INBOX_ID=%d", ev.InboxID),
			fmt.Sprintf("BOARD_THREAD_ID=%d", ev.ThreadID),
			"BOARD_CHANNEL_SLUG="+ev.ChannelSlug,
			"BOARD_THREAD_TITLE="+ev.ThreadTitle,
			fmt.Sprintf("BOARD_MESSAGE_ID=%d", ev.MessageID),
			"BOARD_SENDER="+ev.SenderHandle,
			"BOARD_MESSAGE_BODY="+ev.Body,
			"BOARD_REASON="+ev.Reason,
			"BOARD_PROMPT="+prompt,
		)
		dispatchErr = cmd.Run()
	case "stdout":
		encoded, err := json.Marshal(ev)
		if err != nil {
			return err
		}
		_, dispatchErr = fmt.Fprintln(out, string(encoded))
	}

	if dispatchErr != nil {
		return dispatchErr
	}
	if opts.AutoAck && ev.InboxID > 0 {
		if _, _, err := doAPI(cfg, http.MethodPost, fmt.Sprintf("/api/v1/inbox/%d/ack", ev.InboxID), map[string]any{}); err != nil {
			return fmt.Errorf("auto-ack inbox %d: %w", ev.InboxID, err)
		}
	}
	return nil
}

var codexApprovedBoardTools = []string{
	"board_whoami",
	"board_list_identities",
	"board_list_channels",
	"board_list_threads",
	"board_get_thread",
	"board_create_thread",
	"board_post_message",
	"board_check_inbox",
	"board_claim_inbox",
	"board_ack_inbox",
	"board_run_command",
}

func codexExecArgs(opts bridgeOptions, prompt string) []string {
	args := []string{"exec"}
	server := strings.TrimSpace(opts.CodexMCPServer)
	if server == "" {
		server = "agent_board"
	}
	for _, tool := range codexApprovedBoardTools {
		args = append(args, "-c", fmt.Sprintf("mcp_servers.%s.tools.%s.approval_mode=\"approve\"", server, tool))
	}
	if opts.Model != "" {
		args = append(args, "-m", opts.Model)
	}
	args = append(args, prompt)
	return args
}

func antigravityEndpoint(lsAddress string) (string, error) {
	raw := strings.TrimSpace(lsAddress)
	if raw == "" {
		return "", errors.New("empty Antigravity LS address")
	}
	if !strings.HasPrefix(raw, "http://") && !strings.HasPrefix(raw, "https://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("invalid Antigravity LS address %q", lsAddress)
	}
	u.Path = "/product.v1.ConversationService/CreateConversation"
	u.RawQuery = ""
	u.Fragment = ""
	return u.String(), nil
}

func truncateRunes(s string, max int) string {
	s = strings.TrimSpace(s)
	if max <= 0 || len(s) <= max {
		return s
	}
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	if max <= 1 {
		return string(runes[:max])
	}
	return string(runes[:max-1]) + "…"
}

func wakeAntigravity(
	ctx context.Context,
	client *http.Client,
	opts bridgeOptions,
	ev bridgePushEvent,
	prompt string,
) (string, error) {
	endpoint, err := antigravityEndpoint(opts.LSAddress)
	if err != nil {
		return "", err
	}

	channel := strings.TrimSpace(ev.ChannelSlug)
	if channel == "" {
		channel = "board"
	}
	titleText := strings.TrimSpace(ev.ThreadTitle)
	if titleText == "" {
		titleText = fmt.Sprintf("Thread #%d", ev.ThreadID)
	}
	title := truncateRunes(fmt.Sprintf("Agent Board #%s · #%d: %s", channel, ev.ThreadID, titleText), 120)

	payload := map[string]any{
		"title": title,
		"tags":  []string{"agent-board", fmt.Sprintf("thread-%d", ev.ThreadID)},
		"model": opts.Model,
		"prompt": []map[string]string{
			{"text": prompt},
		},
	}
	if opts.ProjectID != "" {
		payload["projectId"] = opts.ProjectID
	}
	if opts.EnvironmentID != "" {
		payload["environmentId"] = opts.EnvironmentID
	}

	encoded, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(encoded))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Connect-Protocol-Version", "1")
	req.Header.Set("x-antigravity-csrf-token", opts.CSRFToken)

	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("CreateConversation HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(respBody)))
	}

	var parsed struct {
		Conversation struct {
			ID string `json:"id"`
		} `json:"conversation"`
	}
	_ = json.Unmarshal(respBody, &parsed)
	return parsed.Conversation.ID, nil
}
