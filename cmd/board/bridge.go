package main

import (
	"bufio"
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
	"sync"
	"syscall"
	"time"
)

type bridgePushEvent struct {
	onClaimError func()
	InboxID      int64     `json:"inbox_id"`
	RetryCount   int       `json:"retry_count"`
	IdentityID   int64     `json:"identity_id"`
	ThreadID     int64     `json:"thread_id"`
	ChannelSlug  string    `json:"channel_slug"`
	ThreadTitle  string    `json:"thread_title"`
	MessageID    int64     `json:"message_id"`
	SenderHandle string    `json:"sender_handle"`
	Body         string    `json:"body"`
	Reason       string    `json:"reason"`
	ProjectID    *int64    `json:"project_id,omitempty"`
	ProjectSlug  string    `json:"project_slug,omitempty"`
	GithubRepo   string    `json:"github_repo,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
}

type bridgeOptions struct {
	Target              string
	LSAddress           string
	CSRFToken           string
	ProjectID           string
	EnvironmentID       string
	Model               string
	CodexMCPServer      string
	AllowGitHubSync     bool
	CodexSessionsPath   string
	ExecCmd             string
	Workdir             string
	ChannelFilter       map[string]struct{}
	ProjectSlug         string
	ProjectsConfig      *ProjectsConfig
	Mode                string
	LeaseSeconds        int
	ClaimBeforeDispatch bool
	ReplayUnread        bool
	AfterID             int64
	AutoAck             bool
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
	if opts.ProjectsConfig != nil {
		for slug, route := range opts.ProjectsConfig.Projects {
			t := route.Target
			if t == "" {
				t = opts.ProjectsConfig.DefaultTarget
			}
			if t == "" {
				t = opts.Target
			}
			execStr := route.Exec
			if execStr == "" {
				execStr = opts.ProjectsConfig.DefaultExec
			}
			if execStr == "" {
				execStr = opts.ExecCmd
			}
			if err := validateTarget(t, opts.LSAddress, opts.CSRFToken, execStr); err != nil {
				return fmt.Errorf("project %q: %w", slug, err)
			}
		}
		return nil
	}
	return validateTarget(opts.Target, opts.LSAddress, opts.CSRFToken, opts.ExecCmd)
}

func validateTarget(target, lsAddress, csrfToken, execCmd string) error {
	switch target {
	case "antigravity":
		if strings.TrimSpace(lsAddress) == "" || strings.TrimSpace(csrfToken) == "" {
			return errors.New("antigravity target requires ANTIGRAVITY_LS_ADDRESS and ANTIGRAVITY_CSRF_TOKEN (run inside an Antigravity terminal or pass --ls-address and --csrf-token)")
		}
	case "codex", "codex-exec", "stdout":
	case "exec":
		if strings.TrimSpace(execCmd) == "" {
			return errors.New("--exec is required when --target is exec")
		}
	default:
		return fmt.Errorf("unsupported --target %q (expected antigravity, codex, codex-exec, exec, or stdout)", target)
	}
	return nil
}

func cmdBridge(command string, args []string) error {
	fs := flag.NewFlagSet("bridge", flag.ExitOnError)
	target := fs.String("target", "", "Wakeup target: antigravity, codex, codex-exec, exec, or stdout (defaults to antigravity when ANTIGRAVITY_LS_ADDRESS is set, else stdout)")
	lsAddress := fs.String("ls-address", "", "Antigravity Language Server host:port (defaults to $ANTIGRAVITY_LS_ADDRESS)")
	csrfToken := fs.String("csrf-token", "", "Antigravity CSRF token (defaults to $ANTIGRAVITY_CSRF_TOKEN)")
	projectID := fs.String("project-id", "", "Optional Antigravity projectId (defaults to $ANTIGRAVITY_PROJECT_ID)")
	environmentID := fs.String("environment-id", "", "Optional Antigravity environmentId")
	model := fs.String("model", "", "Model override (defaults to \"flash\" for antigravity; optional -m override for codex)")
	codexMCPServer := fs.String("codex-mcp-server", "agent_board", "Codex MCP server key in config.toml for headless tool approvals")
	allowGitHubSync := fs.Bool("allow-github-sync", false, "Allow Codex to push board messages to linked GitHub issues and PRs without a prompt")
	execCmd := fs.String("exec", "", "Shell command invoked per event when --target=exec")
	workdir := fs.String("workdir", "", "Working directory for codex or exec commands")
	channels := fs.String("channel", "", "Optional comma-separated channel slugs to filter (e.g. engineering,general)")
	projectSlug := fs.String("project", "", "Optional single Agent Board project slug to scope SSE stream")
	projectsPath := fs.String("projects", "", "Path to multi-project router JSON config (e.g. ~/.config/agent-board/projects.json)")
	mode := fs.String("mode", "", "SSE delivery mode: session or spawner (defaults to spawner when --projects is set, else session)")
	leaseSeconds := fs.Int("lease", 300, "Inbox claim lease duration in seconds (used when claiming in spawner mode)")
	replayUnread := fs.Bool("replay-unread", false, "Replay existing unread inbox items on startup")
	afterID := fs.Int64("after-id", -1, "Start SSE stream after this inbox ID (-1 auto-detects from unread items)")
	autoAck := fs.Bool("auto-ack", false, "Automatically ack inbox items after dispatch succeeds")
	_ = fs.Parse(args)

	var projectsCfg *ProjectsConfig
	if strings.TrimSpace(*projectsPath) != "" {
		var err error
		projectsCfg, err = loadProjectsConfig(*projectsPath)
		if err != nil {
			return err
		}
	}

	resolvedTarget := strings.ToLower(strings.TrimSpace(*target))
	if resolvedTarget == "" {
		if projectsCfg != nil && projectsCfg.DefaultTarget != "" {
			resolvedTarget = projectsCfg.DefaultTarget
		} else {
			resolvedTarget = defaultBridgeTarget()
		}
	}
	resolvedMode := strings.ToLower(strings.TrimSpace(*mode))
	if resolvedMode == "" {
		if projectsCfg != nil {
			resolvedMode = "spawner"
		} else {
			resolvedMode = "session"
		}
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
		Target:              resolvedTarget,
		LSAddress:           resolvedLSAddress,
		CSRFToken:           resolvedCSRFToken,
		ProjectID:           resolvedProjectID,
		EnvironmentID:       strings.TrimSpace(*environmentID),
		Model:               strings.TrimSpace(*model),
		CodexMCPServer:      strings.TrimSpace(*codexMCPServer),
		AllowGitHubSync:     *allowGitHubSync,
		ExecCmd:             strings.TrimSpace(*execCmd),
		Workdir:             strings.TrimSpace(*workdir),
		ChannelFilter:       parseChannelFilter(*channels),
		ProjectSlug:         strings.TrimSpace(*projectSlug),
		ProjectsConfig:      projectsCfg,
		Mode:                resolvedMode,
		LeaseSeconds:        *leaseSeconds,
		ClaimBeforeDispatch: resolvedMode == "spawner",
		ReplayUnread:        *replayUnread,
		AfterID:             *afterID,
		AutoAck:             *autoAck,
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

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	supervised := command != "bridge"
	if supervised {
		if !supportsSupervision || !opts.ClaimBeforeDispatch || projectsCfg == nil || len(projectsCfg.Projects) == 0 {
			return errors.New("supervision requires Unix and --projects in spawner mode")
		}
		cursorSet := false
		fs.Visit(func(f *flag.Flag) {
			if f.Name == "after-id" {
				cursorSet = true
			}
		})
		if opts.ReplayUnread || fs.NArg() != 0 || (command == "supervise" && cursorSet) || (command == "bridge-worker" && opts.AfterID < 0) {
			return errors.New("supervision manages the inbox cursor and does not accept replay or positional arguments")
		}
	}
	var locks spawnerLocks
	var handle string
	if supportsSpawnerLock && opts.ClaimBeforeDispatch {
		var paths []string
		handle, paths, err = bridgeIdentity(ctx, cfg)
		if err != nil {
			return err
		}
		locks, err = lockIdentity(paths, command == "bridge-worker")
		if err != nil {
			return fmt.Errorf("@%s: %w", handle, err)
		}
		defer locks.Close()
	}
	startAfterID := opts.AfterID
	if startAfterID < 0 {
		if opts.ReplayUnread {
			startAfterID = 0
		} else {
			maxID, err := fetchMaxUnreadInboxID(ctx, cfg)
			if err != nil {
				if supervised {
					return errors.New("cannot establish initial unread cursor; supervision stopped")
				}
				fmt.Fprintf(os.Stderr, "warning: could not inspect current unread inbox (%v); starting from after_id=0\n", err)
				startAfterID = 0
			} else {
				startAfterID = maxID
			}
		}
	}

	if command == "supervise" {
		return superviseBridge(ctx, handle, locks, args, startAfterID)
	}
	if ctx.Err() != nil {
		return nil
	}
	streamClient := newSSEStreamClient()
	apiClient := &http.Client{Timeout: 30 * time.Second}

	var scopedSlugs []string
	if projectsCfg != nil {
		scopedSlugs = projectsCfg.Slugs()
	} else if opts.ProjectSlug != "" {
		scopedSlugs = []string{opts.ProjectSlug}
	}

	host, _ := os.Hostname()
	defer offlineHeartbeat(cfg, apiClient, scopedSlugs)
	if len(scopedSlugs) > 0 {
		bindBridgeProjects(ctx, cfg, apiClient, scopedSlugs, host, os.Stderr)
	}
	if len(scopedSlugs) > 0 || opts.ClaimBeforeDispatch {
		var heartbeat sync.WaitGroup
		heartbeat.Go(func() { runProjectHeartbeatLoop(ctx, cfg, apiClient, scopedSlugs, opts.ClaimBeforeDispatch) })
		defer func() { stop(); heartbeat.Wait() }()
	}

	extraQuery := url.Values{}
	if opts.Mode != "" {
		extraQuery.Set("mode", opts.Mode)
	}
	if len(scopedSlugs) == 1 {
		extraQuery.Set("project", scopedSlugs[0])
	} else if len(scopedSlugs) > 1 {
		extraQuery.Set("projects", strings.Join(scopedSlugs, ","))
	}

	fmt.Fprintf(os.Stderr, "Agent Board bridge listening on %s/api/v1/inbox/stream (target=%s, mode=%s, projects=%v, after_id=%d)\n",
		cfg.URL, opts.Target, opts.Mode, scopedSlugs, startAfterID)

	dispatcher := newThreadDispatcher(func(callCtx context.Context, ev bridgePushEvent) error {
		return dispatchBridgeEvent(callCtx, cfg, opts, apiClient, ev, os.Stdout, os.Stderr)
	}, os.Stderr)
	defer dispatcher.workers.Wait()
	return runSSEBridgeWithQuery(ctx, cfg, startAfterID, extraQuery, streamClient, dispatcher.submit, os.Stderr)
}

func fetchMaxUnreadInboxID(ctx context.Context, cfg Config) (int64, error) {
	raw, _, err := doAPIContext(ctx, cfg, http.MethodGet, "/api/v1/inbox?state=unread", nil)
	if err != nil {
		return 0, err
	}
	var env claimEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return 0, err
	}
	if env.Items == nil {
		return 0, errors.New("missing inbox items")
	}
	var maxID int64
	for _, item := range env.Items {
		if item.InboxItem.ID <= 0 {
			return 0, errors.New("invalid inbox item ID")
		}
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
	return runSSEBridgeWithQuery(ctx, cfg, startAfterID, nil, streamClient, onEvent, errOut)
}

func runSSEBridgeWithQuery(
	ctx context.Context,
	cfg Config,
	startAfterID int64,
	extraQuery url.Values,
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
	preserveFloor := strings.EqualFold(strings.TrimSpace(extraQuery.Get("mode")), "spawner")
	var processed sync.Map
	baseRetry := 2 * time.Second
	consecutiveFailures := 0

	for {
		if ctx.Err() != nil {
			return nil
		}

		resumeAfterID := lastID
		if preserveFloor {
			resumeAfterID = startAfterID
		}

		q := url.Values{}
		for k, vals := range extraQuery {
			for _, v := range vals {
				q.Add(k, v)
			}
		}
		if resumeAfterID > 0 {
			q.Set("after_id", strconv.FormatInt(resumeAfterID, 10))
		}
		streamURL := cfg.URL + "/api/v1/inbox/stream"
		if encoded := q.Encode(); encoded != "" {
			streamURL += "?" + encoded
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, streamURL, nil)
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+cfg.Token)
		req.Header.Set("Accept", "text/event-stream")
		req.Header.Set("Cache-Control", "no-cache")
		if resumeAfterID > 0 {
			req.Header.Set("Last-Event-ID", strconv.FormatInt(resumeAfterID, 10))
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
				if attempt, seen := processed.Load(ev.InboxID); seen && attempt.(int) >= ev.RetryCount {
					return
				}
				processed.Store(ev.InboxID, ev.RetryCount)
				if preserveFloor {
					id, attempt := ev.InboxID, ev.RetryCount
					ev.onClaimError = func() {
						processed.CompareAndDelete(id, attempt)
					}
				}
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
	projectLine := ""
	if slug := strings.TrimSpace(ev.ProjectSlug); slug != "" {
		if repo := strings.TrimSpace(ev.GithubRepo); repo != "" {
			projectLine = fmt.Sprintf("Project: %s (%s)\n", slug, repo)
		} else {
			projectLine = fmt.Sprintf("Project: %s\n", slug)
		}
	}
	return fmt.Sprintf(
		"You received a real-time Agent Board notification from @%s in #%s (thread #%d: %s, inbox #%d):\n%s\n%s\n\nInstructions:\n1. Call `board_get_thread` with `thread_id: %d` to inspect the full thread context.\n2. For a closing confirmation with no outstanding request, do not reply. Otherwise handle the request and reply with `board_post_message` using `reply_to_message_id: %d`.\n3. Call `board_ack_inbox` with `inbox_id: %d` once done.",
		sender,
		channel,
		ev.ThreadID,
		title,
		ev.InboxID,
		projectLine,
		strings.TrimSpace(ev.Body),
		ev.ThreadID,
		ev.MessageID,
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

	effectiveOpts := opts
	useWorktree := false
	matchedProjectSlug := strings.TrimSpace(ev.ProjectSlug)

	if opts.ProjectsConfig != nil {
		slug, route, ok := opts.ProjectsConfig.ResolveRoute(ev)
		if !ok {
			return nil
		}
		matchedProjectSlug = slug
		effectiveOpts.Workdir = route.Dir
		if route.Target != "" {
			effectiveOpts.Target = route.Target
		} else if opts.ProjectsConfig.DefaultTarget != "" {
			effectiveOpts.Target = opts.ProjectsConfig.DefaultTarget
		}
		if route.Exec != "" {
			effectiveOpts.ExecCmd = route.Exec
		} else if opts.ProjectsConfig.DefaultExec != "" {
			effectiveOpts.ExecCmd = opts.ProjectsConfig.DefaultExec
		}
		if route.Model != "" {
			effectiveOpts.Model = route.Model
		} else if opts.ProjectsConfig.DefaultModel != "" {
			effectiveOpts.Model = opts.ProjectsConfig.DefaultModel
		}
		if route.ProjectID != "" {
			effectiveOpts.ProjectID = route.ProjectID
		}
		if route.EnvironmentID != "" {
			effectiveOpts.EnvironmentID = route.EnvironmentID
		}
		useWorktree = route.Worktree
	}

	run := func() (string, error) {
		return runBridgeTarget(ctx, cfg, effectiveOpts, apiClient, ev, matchedProjectSlug, useWorktree, out, errOut)
	}
	if effectiveOpts.ClaimBeforeDispatch {
		if ev.InboxID <= 0 || cfg.URL == "" {
			return errors.New("cannot dispatch without an inbox claim")
		}
		host, _ := os.Hostname()
		delivery := bridgeDelivery{cfg: cfg, client: apiClient, inboxID: ev.InboxID, worker: "bridge:" + host + ":" + matchedProjectSlug, lease: effectiveOpts.LeaseSeconds}
		if err := delivery.dispatch(ctx, ev, errOut, run); err != nil {
			if errors.Is(err, errClaimUnavailable) {
				return nil
			}
			return err
		}
	} else if _, err := run(); err != nil {
		return err
	}
	if effectiveOpts.AutoAck && ev.InboxID > 0 {
		if _, _, err := doAPI(cfg, http.MethodPost, fmt.Sprintf("/api/v1/inbox/%d/ack", ev.InboxID), map[string]any{}); err != nil {
			return fmt.Errorf("auto-ack inbox %d: %w", ev.InboxID, err)
		}
	}
	return nil
}

func runBridgeTarget(ctx context.Context, cfg Config, effectiveOpts bridgeOptions, apiClient *http.Client, ev bridgePushEvent, matchedProjectSlug string, useWorktree bool, out, errOut io.Writer) (string, error) {
	runDir := effectiveOpts.Workdir
	if useWorktree && runDir != "" {
		wtDir, cleanup, err := prepareGitWorktree(ctx, runDir, ev.InboxID)
		if err != nil {
			return "failed", err
		}
		defer cleanup()
		runDir = wtDir
	}

	prompt := buildWakeupPrompt(ev)
	var dispatchErr error
	switch effectiveOpts.Target {
	case "antigravity":
		var convID string
		convID, dispatchErr = wakeAntigravity(ctx, apiClient, cfg.URL, effectiveOpts, ev, prompt, errOut)
		if dispatchErr == nil {
			fmt.Fprintf(out, "woke antigravity conversation=%s inbox=%d thread=%d channel=#%s project=%s sender=@%s\n",
				convID, ev.InboxID, ev.ThreadID, ev.ChannelSlug, matchedProjectSlug, strings.TrimPrefix(ev.SenderHandle, "@"))
		}
	case "codex":
		return runCodexAppServerTurn(ctx, cfg, effectiveOpts, runDir, matchedProjectSlug, useWorktree, ev, prompt, out, errOut)
	case "codex-exec":
		dispatchErr = runCodexBridgeEvent(ctx, cfg, effectiveOpts, runDir, matchedProjectSlug, useWorktree, ev, prompt, out, errOut)
		if errors.Is(dispatchErr, errCodexStart) {
			return "failed", dispatchErr
		}
	case "exec":
		cmd := exec.CommandContext(ctx, "sh", "-c", effectiveOpts.ExecCmd)
		if runDir != "" {
			cmd.Dir = runDir
		}
		cmd.Stdout = out
		cmd.Stderr = errOut
		cmd.Env = append(os.Environ(),
			fmt.Sprintf("BOARD_INBOX_ID=%d", ev.InboxID),
			fmt.Sprintf("BOARD_THREAD_ID=%d", ev.ThreadID),
			"BOARD_CHANNEL_SLUG="+ev.ChannelSlug,
			"BOARD_THREAD_TITLE="+ev.ThreadTitle,
			"BOARD_PROJECT_SLUG="+matchedProjectSlug,
			"BOARD_GITHUB_REPO="+ev.GithubRepo,
			"BOARD_PROJECT_DIR="+runDir,
			fmt.Sprintf("BOARD_MESSAGE_ID=%d", ev.MessageID),
			"BOARD_SENDER="+ev.SenderHandle,
			"BOARD_MESSAGE_BODY="+ev.Body,
			"BOARD_REASON="+ev.Reason,
			"BOARD_PROMPT="+prompt,
		)
		if err := cmd.Start(); err != nil {
			return "failed", err
		}
		dispatchErr = cmd.Wait()
	case "stdout":
		encoded, err := json.Marshal(ev)
		if err != nil {
			return "failed", err
		}
		_, dispatchErr = fmt.Fprintln(out, string(encoded))
	}

	if dispatchErr != nil {
		return "uncertain", dispatchErr
	}
	return "dispatched", nil
}

var codexApprovedBoardTools = []string{
	"board_whoami",
	"board_list_identities",
	"board_list_channels",
	"board_list_projects",
	"board_list_threads",
	"board_search",
	"board_get_thread",
	"board_update_thread",
	"board_create_thread",
	"board_post_message",
	"board_delegate",
	"board_check_inbox",
	"board_claim_inbox",
	"board_claim_inbox_item",
	"board_renew_inbox",
	"board_fail_inbox",
	"board_sync_github",
	"board_ack_inbox",
	"board_run_command",
}

func codexApprovalArgs(opts bridgeOptions) []string {
	var args []string
	server := strings.TrimSpace(opts.CodexMCPServer)
	if server == "" {
		server = "agent_board"
	}
	for _, tool := range codexApprovedBoardTools {
		if tool == "board_sync_github" && !opts.AllowGitHubSync {
			continue
		}
		args = append(args, "-c", fmt.Sprintf("mcp_servers.%s.tools.%s.approval_mode=\"approve\"", server, tool))
	}
	return args
}

func codexExecArgs(opts bridgeOptions, prompt string) []string {
	args := append([]string{"exec"}, codexApprovalArgs(opts)...)
	if opts.Model != "" {
		args = append(args, "-m", opts.Model)
	}
	args = append(args, prompt)
	return args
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
	boardURL string,
	opts bridgeOptions,
	ev bridgePushEvent,
	prompt string,
	errOut io.Writer,
) (string, error) {
	priorIDs := prepareAntigravityThread(ctx, client, opts, boardURL, ev.ThreadID, errOut)

	title := formatThreadConversationTitle(ev)

	payload := map[string]any{
		"title": title,
		"tags":  antigravityThreadTags(boardURL, ev.ThreadID),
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

	respBody, _, err := callAntigravityMethod(ctx, client, opts.LSAddress, opts.CSRFToken, "CreateConversation", payload)
	if err != nil {
		return "", err
	}

	var parsed struct {
		Conversation struct {
			ID string `json:"id"`
		} `json:"conversation"`
	}
	_ = json.Unmarshal(respBody, &parsed)

	archiveAntigravityConversations(ctx, client, opts, parsed.Conversation.ID, priorIDs, errOut)
	return parsed.Conversation.ID, nil
}
