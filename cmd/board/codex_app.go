package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"time"
)

type codexAppRPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *codexAppRPCError) Error() string {
	return fmt.Sprintf("codex app-server RPC %d: %s", e.Code, e.Message)
}

type codexAppMessage struct {
	JSONRPC string            `json:"jsonrpc,omitempty"`
	ID      *int64            `json:"id,omitempty"`
	Method  string            `json:"method,omitempty"`
	Params  json.RawMessage   `json:"params,omitempty"`
	Result  json.RawMessage   `json:"result,omitempty"`
	Error   *codexAppRPCError `json:"error,omitempty"`
}

type codexAppClient struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	reader *bufio.Reader
	stderr *syncBuffer
	nextID int64
}

func codexAppServerArgs(opts bridgeOptions) []string {
	args := []string{"app-server", "--stdio"}
	args = append(args, codexApprovalArgs(opts)...)
	if opts.Model != "" {
		args = append(args, "-c", fmt.Sprintf("model=%q", opts.Model))
	}
	return args
}

func codexQueueArgs(opts bridgeOptions, threadID, prompt string) []string {
	args := []string{"queue"}
	args = append(args, codexApprovalArgs(opts)...)
	// codex queue rejects -m/--model; queued messages inherit the open thread's model.
	args = append(args, "--thread", threadID, "--message", prompt)
	return args
}

func formatThreadConversationTitle(ev bridgePushEvent) string {
	channel := strings.TrimSpace(ev.ChannelSlug)
	if channel == "" {
		channel = "board"
	}
	titleText := strings.TrimSpace(ev.ThreadTitle)
	if titleText == "" {
		titleText = fmt.Sprintf("Thread #%d", ev.ThreadID)
	}
	return truncateRunes(fmt.Sprintf("Agent Board #%s · #%d: %s", channel, ev.ThreadID, titleText), 120)
}

func isCodexActiveWriterError(err error) bool {
	if err == nil {
		return false
	}
	lower := strings.ToLower(err.Error())
	return strings.Contains(lower, "active writer") || strings.Contains(lower, "already has an active")
}

func startCodexAppClient(ctx context.Context, runDir string, opts bridgeOptions, errOut io.Writer) (*codexAppClient, error) {
	cmd := exec.CommandContext(ctx, codexBinary, codexAppServerArgs(opts)...)
	return openCodexClient(cmd, runDir, errOut)
}
func openCodexClient(cmd *exec.Cmd, runDir string, errOut io.Writer) (*codexAppClient, error) {
	if runDir != "" {
		cmd.Dir = runDir
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderrBuf := &syncBuffer{}
	if errOut != nil {
		cmd.Stderr = io.MultiWriter(errOut, stderrBuf)
	} else {
		cmd.Stderr = stderrBuf
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &codexAppClient{
		cmd:    cmd,
		stdin:  stdin,
		reader: bufio.NewReaderSize(stdout, 64*1024),
		stderr: stderrBuf,
	}, nil
}

func (c *codexAppClient) close() {
	_ = c.stdin.Close()
	done := make(chan struct{})
	go func() {
		_ = c.cmd.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		if c.cmd.Process != nil {
			_ = c.cmd.Process.Kill()
		}
		<-done
	}
}

func (c *codexAppClient) sendRaw(payload any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = c.stdin.Write(append(raw, '\n'))
	return err
}

func (c *codexAppClient) notify(method string, params any) error {
	return c.sendRaw(map[string]any{
		"jsonrpc": "2.0",
		"method":  method,
		"params":  params,
	})
}

func (c *codexAppClient) replyUnsupportedServerRequest(id int64, method string) {
	_ = c.sendRaw(map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"error": map[string]any{
			"code":    -32601,
			"message": fmt.Sprintf("agent-board bridge does not handle server request %q", method),
		},
	})
}

func (c *codexAppClient) readNext() (codexAppMessage, error) {
	for {
		rawLine, err := c.reader.ReadBytes('\n')
		if len(rawLine) > 0 {
			line := bytes.TrimSpace(rawLine)
			if len(line) > 0 {
				var msg codexAppMessage
				if unmarshalErr := json.Unmarshal(line, &msg); unmarshalErr == nil {
					// Never deadlock if the server sends a server->client JSON-RPC request.
					if msg.ID != nil && msg.Method != "" {
						c.replyUnsupportedServerRequest(*msg.ID, msg.Method)
						if err != nil {
							if !errors.Is(err, io.EOF) {
								return codexAppMessage{}, err
							}
							break
						}
						continue
					}
					return msg, nil
				}
			}
		}
		if err != nil {
			if !errors.Is(err, io.EOF) {
				return codexAppMessage{}, err
			}
			break
		}
	}
	stderrText := strings.TrimSpace(c.stderr.String())
	if stderrText != "" {
		return codexAppMessage{}, fmt.Errorf("codex app-server exited unexpectedly: %s", stderrText)
	}
	return codexAppMessage{}, io.EOF
}

func (c *codexAppClient) call(method string, params any, out any) error {
	c.nextID++
	reqID := c.nextID
	if err := c.sendRaw(map[string]any{
		"jsonrpc": "2.0",
		"id":      reqID,
		"method":  method,
		"params":  params,
	}); err != nil {
		return err
	}
	for {
		msg, err := c.readNext()
		if err != nil {
			return fmt.Errorf("%s: %w", method, err)
		}
		if msg.ID == nil || *msg.ID != reqID {
			continue
		}
		if msg.Error != nil {
			return msg.Error
		}
		if out != nil && len(msg.Result) > 0 {
			if err := json.Unmarshal(msg.Result, out); err != nil {
				return fmt.Errorf("decode %s result: %w", method, err)
			}
		}
		return nil
	}
}

func (c *codexAppClient) waitTurnCompleted(threadID, turnID string) error {
	for {
		msg, err := c.readNext()
		if err != nil {
			return fmt.Errorf("wait turn/completed: %w", err)
		}
		if msg.Method != "turn/completed" {
			continue
		}
		var notif struct {
			ThreadID string `json:"threadId"`
			Turn     struct {
				ID     string `json:"id"`
				Status string `json:"status"`
				Error  *struct {
					Message string `json:"message"`
				} `json:"error"`
			} `json:"turn"`
		}
		if err := json.Unmarshal(msg.Params, &notif); err != nil {
			continue
		}
		if threadID != "" && notif.ThreadID != "" && notif.ThreadID != threadID {
			continue
		}
		if turnID != "" && notif.Turn.ID != "" && notif.Turn.ID != turnID {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(notif.Turn.Status)) {
		case "", "completed":
			return nil
		default:
			if notif.Turn.Error != nil && strings.TrimSpace(notif.Turn.Error.Message) != "" {
				return fmt.Errorf("codex turn %s: %s", notif.Turn.Status, strings.TrimSpace(notif.Turn.Error.Message))
			}
			return fmt.Errorf("codex turn finished with status %q", notif.Turn.Status)
		}
	}
}

func runCodexAppServerTurn(
	ctx context.Context,
	cfg Config,
	opts bridgeOptions,
	runDir string,
	projectSlug string,
	useWorktree bool,
	ev bridgePushEvent,
	prompt string,
	out, errOut io.Writer,
) (string, error) {
	client, err := startCodexAppClient(ctx, runDir, opts, errOut)
	if err != nil {
		return "failed", err
	}
	defer client.close()

	if err := client.call("initialize", map[string]any{
		"clientInfo": map[string]any{
			"name":    "agent_board",
			"title":   "Agent Board",
			"version": "1.0.0",
		},
	}, nil); err != nil {
		return "failed", err
	}
	if err := client.notify("initialized", map[string]any{}); err != nil {
		return "failed", err
	}

	canPersist := !useWorktree && ev.ThreadID > 0
	var sessionsPath, sessionKey, existingID string
	if canPersist {
		var pathErr error
		sessionsPath, pathErr = resolveCodexSessionsPath(opts.CodexSessionsPath)
		if pathErr == nil {
			sessionKey = codexThreadSessionKey(cfg.URL, projectSlug, runDir, ev.IdentityID, ev.ThreadID)
			existingID = getCodexThreadSession(sessionsPath, sessionKey)
		}
	}

	var (
		threadID string
		resumed  bool
	)

	if existingID != "" {
		resumeParams := map[string]any{
			"threadId":       existingID,
			"approvalPolicy": "never",
		}
		if runDir != "" {
			resumeParams["cwd"] = runDir
		}
		if opts.Model != "" {
			resumeParams["model"] = opts.Model
		}
		var resumeResp struct {
			Thread struct {
				ID string `json:"id"`
			} `json:"thread"`
		}
		resumeErr := client.call("thread/resume", resumeParams, &resumeResp)
		if resumeErr == nil {
			threadID = strings.TrimSpace(resumeResp.Thread.ID)
			if threadID == "" {
				threadID = existingID
			}
			resumed = true
		} else if isCodexActiveWriterError(resumeErr) {
			// Codex Desktop currently has this thread open and holds its writer lock:
			// queue the follow-up directly into the live open desktop thread.
			if _, qErr := runCodexCommand(ctx, runDir, codexQueueArgs(opts, existingID, prompt), out, errOut); qErr != nil {
				if errors.Is(qErr, errCodexStart) {
					return "failed", qErr
				}
				return "uncertain", fmt.Errorf("codex queue for open thread %s: %w", existingID, qErr)
			}
			if out != nil {
				fmt.Fprintf(out, "queued codex session=%s inbox=%d thread=%d channel=#%s project=%s sender=@%s\n",
					existingID, ev.InboxID, ev.ThreadID, ev.ChannelSlug, projectSlug, strings.TrimPrefix(ev.SenderHandle, "@"))
			}
			return "queued", nil
		} else if isCodexSessionMissingError(resumeErr.Error()) {
			if canPersist && sessionsPath != "" {
				_ = setCodexThreadSession(sessionsPath, sessionKey, "")
			}
			if errOut != nil {
				fmt.Fprintf(errOut, "codex session %s unavailable for thread #%d; starting a fresh app-server thread\n", existingID, ev.ThreadID)
			}
		} else {
			return "failed", resumeErr
		}
	}

	if threadID == "" {
		startParams := map[string]any{
			"approvalPolicy": "never",
		}
		if runDir != "" {
			startParams["cwd"] = runDir
		}
		if opts.Model != "" {
			startParams["model"] = opts.Model
		}
		var startResp struct {
			Thread struct {
				ID string `json:"id"`
			} `json:"thread"`
		}
		if err := client.call("thread/start", startParams, &startResp); err != nil {
			return "failed", err
		}
		threadID = strings.TrimSpace(startResp.Thread.ID)
		if threadID == "" {
			return "failed", errors.New("codex app-server thread/start returned empty thread id")
		}
		if canPersist && sessionsPath != "" {
			_ = setCodexThreadSession(sessionsPath, sessionKey, threadID)
		}
		if nameErr := client.call("thread/name/set", map[string]any{
			"threadId": threadID,
			"name":     formatThreadConversationTitle(ev),
		}, nil); nameErr != nil && errOut != nil {
			fmt.Fprintf(errOut, "warning: failed to name codex thread %s: %v\n", threadID, nameErr)
		}
	}

	var turnResp struct {
		Turn struct {
			ID string `json:"id"`
		} `json:"turn"`
	}
	turnParams := map[string]any{
		"threadId": threadID,
		"input": []map[string]string{
			{"type": "text", "text": prompt},
		},
	}
	if opts.Model != "" {
		turnParams["model"] = opts.Model
	}
	if err := client.call("turn/start", turnParams, &turnResp); err != nil {
		return "uncertain", err
	}

	if err := client.waitTurnCompleted(threadID, strings.TrimSpace(turnResp.Turn.ID)); err != nil {
		return "uncertain", err
	}
	if out != nil {
		fmt.Fprintf(out, "woke codex session=%s resumed=%t inbox=%d thread=%d channel=#%s project=%s sender=@%s\n",
			threadID, resumed, ev.InboxID, ev.ThreadID, ev.ChannelSlug, projectSlug, strings.TrimPrefix(ev.SenderHandle, "@"))
	}
	return "dispatched", nil
}
