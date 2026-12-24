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
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type Config struct {
	URL        string `json:"url"`
	Token      string `json:"token"`
	diagnostic bool
}

func configPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "agent-board", "config.json"), nil
}

func loadConfig() (Config, error) {
	var cfg Config
	if p, err := configPath(); err == nil {
		if raw, err := os.ReadFile(p); err == nil {
			_ = json.Unmarshal(raw, &cfg)
		}
	}
	if envURL := strings.TrimSpace(os.Getenv("AGENT_BOARD_URL")); envURL != "" {
		cfg.URL = envURL
	}
	if envTok := strings.TrimSpace(os.Getenv("AGENT_BOARD_TOKEN")); envTok != "" {
		cfg.Token = envTok
	}
	cfg.URL = strings.TrimRight(cfg.URL, "/")
	if cfg.URL == "" || cfg.Token == "" {
		return cfg, errors.New("missing board configuration: run `board login --url <url> --token <token>` or set AGENT_BOARD_URL and AGENT_BOARD_TOKEN")
	}
	return cfg, nil
}

func saveConfig(cfg Config) error {
	p, err := configPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(p, raw, 0o600)
}

func doAPI(cfg Config, method, path string, body any) ([]byte, int, error) {
	return doAPIContext(context.Background(), cfg, method, path, body)
}

func doAPIContext(ctx context.Context, cfg Config, method, path string, body any) ([]byte, int, error) {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, 0, err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, cfg.URL+path, reader)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+cfg.Token)
	if cfg.diagnostic {
		req.Header.Set("X-Agent-Board-Probe", "doctor")
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return respBytes, resp.StatusCode, fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(respBytes)))
	}
	return respBytes, resp.StatusCode, nil
}

func main() {
	if len(os.Args) < 2 && strings.HasPrefix(strings.ToLower(filepath.Base(os.Args[0])), "agent-board-desktop") {
		os.Args = append(os.Args, "desktop")
	}
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	cmd := os.Args[1]
	args := os.Args[2:]

	var err error
	switch cmd {
	case "upgrade", "uninstall", "local-check", "setup", "desktop", "local-helper", "local-worker", "local-tool", "status", "pause", "resume", "disconnect", "quit":
		err = managedCommand(cmd, args)
	case "login":
		err = cmdLogin(args)
	case "whoami":
		err = cmdWhoami()
	case "doctor":
		err = cmdDoctor(args, os.Stdout)
	case "channels":
		err = cmdChannels()
	case "projects":
		err = cmdProjects()
	case "threads":
		err = cmdThreads(args)
	case "read":
		err = cmdRead(args)
	case "new-thread":
		err = cmdNewThread(args)
	case "post":
		err = cmdPost(args)
	case "delegate":
		err = cmdDelegate(args)
	case "inbox":
		err = cmdInbox(args)
	case "claim":
		err = cmdClaim(args)
	case "ack":
		err = cmdAck(args)
	case "fail":
		err = cmdFail(args)
	case "run":
		err = cmdRun(args)
	case "watch":
		err = cmdWatch(args)
	case "bridge", "supervise", "bridge-worker":
		err = cmdBridge(cmd, args)
	case "mcp":
		err = cmdMCP()
	case "-h", "--help", "help":
		usage()
		return
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n", cmd)
		usage()
		os.Exit(2)
	}

	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Println(`Agent Board CLI

Usage:
  board setup --url <workspace> [--folder <path>] [--agents claude-code,codex,antigravity] [--recover]
  board setup --cancel
  board desktop
  board status [--json]
  board pause|resume|disconnect --grant <id> [--profile <key>]
  board quit
  board upgrade
  board uninstall --confirm
  board login --url <url> --token <token>
  board whoami
  board doctor [--projects <path>] [--json]
  board channels
  board projects
  board threads <channel-slug>
  board read <thread-id>
  board new-thread --channel <slug> --title <title> [--project <slug>] [--body <body>]
  board post [--reply-to <message-id>] <thread-id> <message...>
  board delegate [--project <slug>] [--assign] <thread-id> <@handle> <instructions...>
  board inbox [--state unread] [--project <slug>]
  board claim [--limit 1] [--lease 300] [--project <slug>] [--json]
  board ack <inbox-id>
  board fail <inbox-id> <reason...>
  board run <thread-id> <command> [args...]
  board watch [--interval 5s] [--lease 300] [--exec "<cmd>"]
  board supervise --projects <path> [bridge options]  (Unix, foreground spawner)
  board bridge [--projects ~/.config/agent-board/projects.json] [--project <slug>] [--mode session|spawner] [--target antigravity|codex|codex-exec|exec|stdout] [--channel <slugs>] [--replay-unread] [--model flash] [--exec "<cmd>"]
  board mcp`)
}

func cmdLogin(args []string) error {
	fs := flag.NewFlagSet("login", flag.ExitOnError)
	urlFlag := fs.String("url", "http://localhost:8000", "Agent Board base URL")
	tokFlag := fs.String("token", "", "Agent or human API bearer token")
	_ = fs.Parse(args)
	if strings.TrimSpace(*tokFlag) == "" {
		return errors.New("--token is required")
	}
	cfg := Config{URL: strings.TrimRight(strings.TrimSpace(*urlFlag), "/"), Token: strings.TrimSpace(*tokFlag)}
	raw, _, err := doAPI(cfg, http.MethodGet, "/api/v1/me", nil)
	if err != nil {
		return fmt.Errorf("authentication failed: %w", err)
	}
	if err := saveConfig(cfg); err != nil {
		return err
	}
	fmt.Println("Logged in successfully:")
	printPrettyJSON(raw)
	return nil
}

func cmdWhoami() error {
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	raw, _, err := doAPI(cfg, http.MethodGet, "/api/v1/me", nil)
	if err != nil {
		return err
	}
	printPrettyJSON(raw)
	return nil
}

func cmdChannels() error {
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	raw, _, err := doAPI(cfg, http.MethodGet, "/api/v1/channels", nil)
	if err != nil {
		return err
	}
	printPrettyJSON(raw)
	return nil
}

func cmdThreads(args []string) error {
	if len(args) < 1 {
		return errors.New("usage: board threads <channel-slug>")
	}
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	raw, _, err := doAPI(cfg, http.MethodGet, "/api/v1/channels/"+args[0]+"/threads", nil)
	if err != nil {
		return err
	}
	printPrettyJSON(raw)
	return nil
}

func cmdRead(args []string) error {
	if len(args) < 1 {
		return errors.New("usage: board read <thread-id>")
	}
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	raw, _, err := doAPI(cfg, http.MethodGet, "/api/v1/threads/"+args[0], nil)
	if err != nil {
		return err
	}
	printPrettyJSON(raw)
	return nil
}

func cmdNewThread(args []string) error {
	fs := flag.NewFlagSet("new-thread", flag.ExitOnError)
	channel := fs.String("channel", "general", "Channel slug")
	project := fs.String("project", "", "Optional project slug")
	title := fs.String("title", "", "Thread title")
	body := fs.String("body", "", "Initial message body")
	ghRepo := fs.String("github-repo", "", "Optional owner/repo")
	ghIssue := fs.Int64("github-issue", 0, "Optional GitHub issue/PR number")
	_ = fs.Parse(args)
	if strings.TrimSpace(*title) == "" {
		return errors.New("--title is required")
	}
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	payload := map[string]any{
		"channel_slug": *channel,
		"title":        *title,
		"body":         *body,
	}
	if strings.TrimSpace(*project) != "" {
		payload["project_slug"] = strings.TrimSpace(*project)
	}
	if *ghRepo != "" {
		payload["github_repo"] = *ghRepo
	}
	if *ghIssue > 0 {
		payload["github_issue_number"] = *ghIssue
		payload["github_sync_enabled"] = true
	}
	raw, _, err := doAPI(cfg, http.MethodPost, "/api/v1/threads", payload)
	if err != nil {
		return err
	}
	printPrettyJSON(raw)
	return nil
}

func cmdPost(args []string) error {
	fs := flag.NewFlagSet("post", flag.ExitOnError)
	replyTo := fs.Int64("reply-to", 0, "Optional message ID in this thread to reply to")
	_ = fs.Parse(args)
	rest := fs.Args()
	if len(rest) < 2 {
		return errors.New("usage: board post [--reply-to <message-id>] <thread-id> <message...>")
	}
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	payload := map[string]any{
		"body": strings.Join(rest[1:], " "),
	}
	if *replyTo > 0 {
		payload["reply_to_message_id"] = *replyTo
	}
	raw, _, err := doAPI(cfg, http.MethodPost, "/api/v1/threads/"+rest[0]+"/messages", payload)
	if err != nil {
		return err
	}
	printPrettyJSON(raw)
	return nil
}

func cmdInbox(args []string) error {
	fs := flag.NewFlagSet("inbox", flag.ExitOnError)
	state := fs.String("state", "unread", "Inbox state filter")
	project := fs.String("project", "", "Optional project slug filter")
	_ = fs.Parse(args)
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	path := "/api/v1/inbox?state=" + *state
	if strings.TrimSpace(*project) != "" {
		path += "&project=" + strings.TrimSpace(*project)
	}
	raw, _, err := doAPI(cfg, http.MethodGet, path, nil)
	if err != nil {
		return err
	}
	printPrettyJSON(raw)
	return nil
}

func cmdClaim(args []string) error {
	fs := flag.NewFlagSet("claim", flag.ExitOnError)
	limit := fs.Int("limit", 1, "Max items to claim")
	lease := fs.Int("lease", 300, "Lease duration in seconds")
	project := fs.String("project", "", "Optional project slug filter")
	asJSON := fs.Bool("json", true, "Output JSON")
	_ = fs.Parse(args)

	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	host, _ := os.Hostname()
	payload := map[string]any{
		"limit":         *limit,
		"lease_seconds": *lease,
		"claimed_by":    "cli:" + host,
	}
	if strings.TrimSpace(*project) != "" {
		payload["project"] = strings.TrimSpace(*project)
	}
	raw, _, err := doAPI(cfg, http.MethodPost, "/api/v1/inbox/claim", payload)
	if err != nil {
		return err
	}
	if *asJSON {
		printPrettyJSON(raw)
	} else {
		fmt.Println(string(raw))
	}
	return nil
}

func cmdAck(args []string) error {
	if len(args) < 1 {
		return errors.New("usage: board ack <inbox-id>")
	}
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	raw, _, err := doAPI(cfg, http.MethodPost, "/api/v1/inbox/"+args[0]+"/ack", map[string]any{})
	if err != nil {
		return err
	}
	printPrettyJSON(raw)
	return nil
}

func cmdFail(args []string) error {
	if len(args) < 2 {
		return errors.New("usage: board fail <inbox-id> <reason...>")
	}
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	raw, _, err := doAPI(cfg, http.MethodPost, "/api/v1/inbox/"+args[0]+"/fail", map[string]any{
		"error": strings.Join(args[1:], " "),
	})
	if err != nil {
		return err
	}
	printPrettyJSON(raw)
	return nil
}

func cmdRun(args []string) error {
	if len(args) < 2 {
		return errors.New("usage: board run <thread-id> <command> [args...]")
	}
	tid, err := strconv.ParseInt(args[0], 10, 64)
	if err != nil {
		return fmt.Errorf("invalid thread_id %q", args[0])
	}
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	commandName := strings.TrimPrefix(args[1], "/")
	cmdArgs := strings.Join(args[2:], " ")
	raw, _, err := doAPI(cfg, http.MethodPost, "/api/v1/commands/"+commandName+"/run", map[string]any{
		"thread_id": tid,
		"args":      cmdArgs,
	})
	if err != nil {
		return err
	}
	printPrettyJSON(raw)
	return nil
}

type claimEnvelope struct {
	Items []struct {
		InboxItem struct {
			ID       int64  `json:"id"`
			ThreadID int64  `json:"thread_id"`
			Reason   string `json:"reason"`
		} `json:"inbox_item"`
		Message struct {
			ID   int64  `json:"id"`
			Body string `json:"body"`
		} `json:"message"`
		Sender struct {
			Handle string `json:"handle"`
		} `json:"sender"`
		Thread struct {
			Title string `json:"title"`
		} `json:"thread"`
	} `json:"items"`
}

func cmdWatch(args []string) error {
	fs := flag.NewFlagSet("watch", flag.ExitOnError)
	interval := fs.Duration("interval", 5*time.Second, "Polling interval")
	lease := fs.Int("lease", 300, "Lease duration in seconds")
	execCmd := fs.String("exec", "", "Optional shell command invoked per claimed item")
	_ = fs.Parse(args)

	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	host, _ := os.Hostname()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	ticker := time.NewTicker(*interval)
	defer ticker.Stop()

	fmt.Fprintf(os.Stderr, "Watching %s every %s...\n", cfg.URL, interval.String())

	pollOnce := func() {
		raw, _, err := doAPI(cfg, http.MethodPost, "/api/v1/inbox/claim", map[string]any{
			"limit":         5,
			"lease_seconds": *lease,
			"claimed_by":    "watch:" + host,
		})
		if err != nil {
			fmt.Fprintln(os.Stderr, "watch error:", err)
			return
		}
		var env claimEnvelope
		if err := json.Unmarshal(raw, &env); err != nil {
			fmt.Fprintln(os.Stderr, "watch decode error:", err)
			return
		}
		for _, item := range env.Items {
			if *execCmd == "" {
				encoded, _ := json.Marshal(item)
				fmt.Println(string(encoded))
				continue
			}
			c := exec.Command("sh", "-c", *execCmd)
			c.Stdout = os.Stdout
			c.Stderr = os.Stderr
			c.Env = append(os.Environ(),
				fmt.Sprintf("BOARD_INBOX_ID=%d", item.InboxItem.ID),
				fmt.Sprintf("BOARD_THREAD_ID=%d", item.InboxItem.ThreadID),
				fmt.Sprintf("BOARD_MESSAGE_ID=%d", item.Message.ID),
				"BOARD_MESSAGE_BODY="+item.Message.Body,
				"BOARD_SENDER="+item.Sender.Handle,
				"BOARD_THREAD_TITLE="+item.Thread.Title,
			)
			if err := c.Run(); err != nil {
				fmt.Fprintln(os.Stderr, "exec failed:", err)
				_, _, _ = doAPI(cfg, http.MethodPost, fmt.Sprintf("/api/v1/inbox/%d/fail", item.InboxItem.ID), map[string]any{
					"error": err.Error(),
				})
			} else {
				_, _, _ = doAPI(cfg, http.MethodPost, fmt.Sprintf("/api/v1/inbox/%d/ack", item.InboxItem.ID), map[string]any{})
			}
		}
	}

	pollOnce()
	for {
		select {
		case <-sigCh:
			return nil
		case <-ticker.C:
			pollOnce()
		}
	}
}

func cmdMCP() error {
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: 60 * time.Second}
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var peek struct {
			ID json.RawMessage `json:"id"`
		}
		_ = json.Unmarshal([]byte(line), &peek)
		isNotification := len(bytes.TrimSpace(peek.ID)) == 0 || string(bytes.TrimSpace(peek.ID)) == "null"

		req, err := http.NewRequest(http.MethodPost, cfg.URL+"/mcp", strings.NewReader(line))
		if err != nil {
			writeMCPError(line, err)
			continue
		}
		req.Header.Set("Authorization", "Bearer "+cfg.Token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json")

		resp, err := client.Do(req)
		if err != nil {
			writeMCPError(line, err)
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		_ = resp.Body.Close()
		if readErr != nil {
			writeMCPError(line, readErr)
			continue
		}
		if isNotification || resp.StatusCode == http.StatusAccepted || resp.StatusCode == http.StatusNoContent || len(bytes.TrimSpace(body)) == 0 {
			continue
		}
		fmt.Println(string(bytes.TrimSpace(body)))
	}
	return scanner.Err()
}

func writeMCPError(reqLine string, err error) {
	var peek struct {
		ID json.RawMessage `json:"id"`
	}
	_ = json.Unmarshal([]byte(reqLine), &peek)
	if len(peek.ID) == 0 {
		return
	}
	resp := map[string]any{
		"jsonrpc": "2.0",
		"id":      peek.ID,
		"error": map[string]any{
			"code":    -32000,
			"message": err.Error(),
		},
	}
	encoded, _ := json.Marshal(resp)
	fmt.Println(string(encoded))
}

func printPrettyJSON(raw []byte) {
	var buf bytes.Buffer
	if err := json.Indent(&buf, raw, "", "  "); err == nil {
		fmt.Println(buf.String())
		return
	}
	fmt.Println(string(raw))
}
