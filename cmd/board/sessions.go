package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

var (
	antigravityPollInterval = 2 * time.Second
	antigravityWaitTimeout  = 60 * time.Second
	codexBinary             = "codex"
)

type antigravityConversation struct {
	ID    string `json:"id"`
	State struct {
		RunState string `json:"runState"`
	} `json:"state"`
}

func antigravityMethodEndpoint(lsAddress, method string) (string, error) {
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
	u.Path = "/product.v1.ConversationService/" + method
	u.RawQuery = ""
	u.Fragment = ""
	return u.String(), nil
}

func antigravityEndpoint(lsAddress string) (string, error) {
	return antigravityMethodEndpoint(lsAddress, "CreateConversation")
}

func callAntigravityMethod(
	ctx context.Context,
	client *http.Client,
	lsAddress, csrfToken, method string,
	payload any,
) ([]byte, int, error) {
	endpoint, err := antigravityMethodEndpoint(lsAddress, method)
	if err != nil {
		return nil, 0, err
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return nil, 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(encoded))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Connect-Protocol-Version", "1")
	req.Header.Set("x-antigravity-csrf-token", csrfToken)

	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return respBody, resp.StatusCode, fmt.Errorf("%s HTTP %d: %s", method, resp.StatusCode, strings.TrimSpace(string(respBody)))
	}
	return respBody, resp.StatusCode, nil
}

func isAntigravityRunning(runState string) bool {
	switch strings.ToUpper(strings.TrimSpace(runState)) {
	case "RUN_STATE_RUNNING", "RUN_STATE_CANCELLING":
		return true
	default:
		return false
	}
}

func antigravityBoardTag(boardURL string) string {
	norm := strings.ToLower(strings.TrimRight(strings.TrimSpace(boardURL), "/"))
	if norm == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(norm))
	return "board-" + hex.EncodeToString(sum[:6])
}

func antigravityThreadTags(boardURL string, threadID int64) []string {
	tags := []string{"agent-board", fmt.Sprintf("thread-%d", threadID)}
	if boardTag := antigravityBoardTag(boardURL); boardTag != "" {
		tags = append(tags, boardTag)
	}
	return tags
}

func listAntigravityThreadConversations(
	ctx context.Context,
	client *http.Client,
	opts bridgeOptions,
	boardURL string,
	threadID int64,
) ([]antigravityConversation, error) {
	if threadID <= 0 {
		return nil, nil
	}
	payload := map[string]any{
		"tags":            antigravityThreadTags(boardURL, threadID),
		"includeArchived": false,
		"pageSize":        20,
	}
	if opts.ProjectID != "" {
		payload["projectId"] = opts.ProjectID
	}
	raw, _, err := callAntigravityMethod(ctx, client, opts.LSAddress, opts.CSRFToken, "ListConversations", payload)
	if err != nil {
		return nil, err
	}
	var parsed struct {
		Conversations []antigravityConversation `json:"conversations"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	return parsed.Conversations, nil
}

// prepareAntigravityThread waits briefly if a conversation for threadID is currently running
// so back-to-back messages do not spawn overlapping sessions, and returns the IDs of finished
// prior conversations that should be archived once the new turn is created.
func prepareAntigravityThread(
	ctx context.Context,
	client *http.Client,
	opts bridgeOptions,
	boardURL string,
	threadID int64,
	errOut io.Writer,
) []string {
	if threadID <= 0 {
		return nil
	}
	deadline := time.Now().Add(antigravityWaitTimeout)
	for {
		convs, err := listAntigravityThreadConversations(ctx, client, opts, boardURL, threadID)
		if err != nil {
			if errOut != nil {
				fmt.Fprintf(errOut, "warning: ListConversations for thread #%d failed (%v); continuing\n", threadID, err)
			}
			return nil
		}

		anyRunning := false
		idleIDs := make([]string, 0, len(convs))
		for _, c := range convs {
			if strings.TrimSpace(c.ID) == "" {
				continue
			}
			if isAntigravityRunning(c.State.RunState) {
				anyRunning = true
			} else {
				idleIDs = append(idleIDs, c.ID)
			}
		}

		if !anyRunning || !time.Now().Before(deadline) {
			return idleIDs
		}

		wait := antigravityPollInterval
		if remaining := time.Until(deadline); remaining < wait {
			wait = remaining
		}
		if wait <= 0 {
			return idleIDs
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return idleIDs
		case <-timer.C:
		}
	}
}

func archiveAntigravityConversations(
	ctx context.Context,
	client *http.Client,
	opts bridgeOptions,
	excludeID string,
	ids []string,
	errOut io.Writer,
) {
	for _, id := range ids {
		if id == "" || id == excludeID {
			continue
		}
		_, _, err := callAntigravityMethod(ctx, client, opts.LSAddress, opts.CSRFToken, "UpdateConversation", map[string]any{
			"conversationId": id,
			"annotations": map[string]any{
				"archived": true,
			},
		})
		if err != nil && errOut != nil {
			fmt.Fprintf(errOut, "warning: failed to archive previous Antigravity conversation %s: %v\n", id, err)
		}
	}
}

var (
	codexSessionsMu sync.Mutex
	codexSessionRe  = regexp.MustCompile(`(?im)\bsession\s+id:\s*([0-9a-fA-F-]{8,64})\b`)
)

func defaultCodexSessionsPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "agent-board", "codex-sessions.json"), nil
}

func resolveCodexSessionsPath(override string) (string, error) {
	if trimmed := strings.TrimSpace(override); trimmed != "" {
		return expandHomeDir(trimmed), nil
	}
	return defaultCodexSessionsPath()
}

func codexThreadSessionKey(boardURL, projectSlug, workdir string, identityID, threadID int64) string {
	base := strings.TrimRight(strings.TrimSpace(boardURL), "/")
	scope := strings.ToLower(strings.TrimSpace(projectSlug))
	if scope == "" {
		scope = strings.TrimSpace(workdir)
	}
	return fmt.Sprintf("%s|%d|%s|%d", base, identityID, scope, threadID)
}

func loadCodexSessionsMap(path string) map[string]string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return make(map[string]string)
	}
	out := make(map[string]string)
	if err := json.Unmarshal(raw, &out); err != nil {
		return make(map[string]string)
	}
	return out
}

func getCodexThreadSession(path, key string) string {
	codexSessionsMu.Lock()
	defer codexSessionsMu.Unlock()
	if path == "" || key == "" {
		return ""
	}
	var sessionID string
	_ = withFileLock(path, func() error {
		sessionID = strings.TrimSpace(loadCodexSessionsMap(path)[key])
		return nil
	})
	return sessionID
}

func setCodexThreadSession(path, key, sessionID string) error {
	codexSessionsMu.Lock()
	defer codexSessionsMu.Unlock()
	if path == "" || key == "" {
		return nil
	}
	return withFileLock(path, func() error {
		sessions := loadCodexSessionsMap(path)
		if strings.TrimSpace(sessionID) == "" {
			delete(sessions, key)
		} else {
			sessions[key] = strings.TrimSpace(sessionID)
		}
		dir := filepath.Dir(path)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
		encoded, err := json.MarshalIndent(sessions, "", "  ")
		if err != nil {
			return err
		}
		tmpFile, err := os.CreateTemp(dir, ".codex-sessions-*.tmp")
		if err != nil {
			return err
		}
		tmpPath := tmpFile.Name()
		cleanup := true
		defer func() {
			if cleanup {
				_ = os.Remove(tmpPath)
			}
		}()
		if err := tmpFile.Chmod(0o600); err != nil {
			_ = tmpFile.Close()
			return err
		}
		if _, err := tmpFile.Write(encoded); err != nil {
			_ = tmpFile.Close()
			return err
		}
		if err := tmpFile.Close(); err != nil {
			return err
		}
		if err := os.Rename(tmpPath, path); err != nil {
			return err
		}
		cleanup = false
		return nil
	})
}

func parseCodexSessionID(output string) string {
	matches := codexSessionRe.FindAllStringSubmatch(output, -1)
	if len(matches) == 0 {
		return ""
	}
	return strings.TrimSpace(matches[len(matches)-1][1])
}

func isCodexSessionMissingError(output string) bool {
	lower := strings.ToLower(output)
	return strings.Contains(lower, "not found") ||
		strings.Contains(lower, "no such session") ||
		strings.Contains(lower, "no recorded session") ||
		strings.Contains(lower, "does not exist") ||
		strings.Contains(lower, "unknown session")
}

func codexResumeArgs(opts bridgeOptions, sessionID, prompt string) []string {
	args := []string{"exec", "resume"}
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
	args = append(args, sessionID, prompt)
	return args
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func runCodexCommand(
	ctx context.Context,
	runDir string,
	args []string,
	out, errOut io.Writer,
) (string, error) {
	var captured syncBuffer
	cmd := exec.CommandContext(ctx, codexBinary, args...)
	if runDir != "" {
		cmd.Dir = runDir
	}
	if out != nil {
		cmd.Stdout = io.MultiWriter(out, &captured)
	} else {
		cmd.Stdout = &captured
	}
	if errOut != nil {
		cmd.Stderr = io.MultiWriter(errOut, &captured)
	} else {
		cmd.Stderr = &captured
	}
	err := cmd.Run()
	return captured.String(), err
}

func runCodexBridgeEvent(
	ctx context.Context,
	cfg Config,
	opts bridgeOptions,
	runDir string,
	projectSlug string,
	useWorktree bool,
	ev bridgePushEvent,
	prompt string,
	out, errOut io.Writer,
) error {
	// Ephemeral worktrees are removed after each run, so avoid pinning a session to a temporary cwd.
	if useWorktree || ev.ThreadID <= 0 {
		_, err := runCodexCommand(ctx, runDir, codexExecArgs(opts, prompt), out, errOut)
		return err
	}

	sessionsPath, pathErr := resolveCodexSessionsPath(opts.CodexSessionsPath)
	sessionKey := codexThreadSessionKey(cfg.URL, projectSlug, runDir, ev.IdentityID, ev.ThreadID)
	existingID := ""
	if pathErr == nil {
		existingID = getCodexThreadSession(sessionsPath, sessionKey)
	}

	if existingID != "" {
		output, err := runCodexCommand(ctx, runDir, codexResumeArgs(opts, existingID, prompt), out, errOut)
		if err == nil {
			if newID := parseCodexSessionID(output); newID != "" && pathErr == nil {
				_ = setCodexThreadSession(sessionsPath, sessionKey, newID)
			}
			return nil
		}
		if !isCodexSessionMissingError(output) {
			return err
		}
		if pathErr == nil {
			_ = setCodexThreadSession(sessionsPath, sessionKey, "")
		}
		if errOut != nil {
			fmt.Fprintf(errOut, "codex session %s unavailable for thread #%d; starting a fresh session\n", existingID, ev.ThreadID)
		}
	}

	output, err := runCodexCommand(ctx, runDir, codexExecArgs(opts, prompt), out, errOut)
	if newID := parseCodexSessionID(output); newID != "" && pathErr == nil {
		_ = setCodexThreadSession(sessionsPath, sessionKey, newID)
	}
	return err
}
