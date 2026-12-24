package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"app/internal/setup"
)

type localProgram struct {
	path   string
	prefix []string
}

func findProgram(vendor string) (localProgram, error) {
	binary := map[string]string{"claude-code": "claude", "codex": "codex", "antigravity": "agy"}[vendor]
	if binary == "" {
		return localProgram{}, setup.ErrBlocked
	}
	home, _ := os.UserHomeDir()
	bins := []string{filepath.Join(home, ".local", "bin"), filepath.Join(home, ".antigravity", "bin"), "/opt/homebrew/bin", "/usr/local/bin"}
	if runtime.GOOS == "windows" {
		binary += ".exe"
		bins = []string{filepath.Join(home, ".local", "bin"), filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Antigravity", "bin")}
	}
	candidates := []string{binary}
	for _, dir := range bins {
		candidates = append(candidates, filepath.Join(dir, binary))
	}
	for _, path := range candidates {
		if exe, err := exec.LookPath(path); err == nil && filepath.IsAbs(exe) {
			return localProgram{path: exe}, nil
		}
	}
	// Avoid cmd.exe wrappers and their shell interpolation on npm installs.
	if runtime.GOOS == "windows" && vendor == "codex" {
		js := filepath.Join(os.Getenv("APPDATA"), "npm", "node_modules", "@openai", "codex", "bin", "codex.js")
		node, err := exec.LookPath("node.exe")
		info, statErr := os.Stat(js)
		if err == nil && statErr == nil && !info.IsDir() && filepath.IsAbs(js) && filepath.IsAbs(node) {
			return localProgram{node, []string{js}}, nil
		}
	}
	return localProgram{}, setup.ErrBlocked
}
func (p localProgram) command(ctx context.Context, dir string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, p.path, append(append([]string{}, p.prefix...), args...)...)
	cmd.Dir = dir
	cmd.WaitDelay = 3 * time.Second
	// Some installed launchers find a sibling runtime via /usr/bin/env.
	// A login item won't inherit the user's interactive shell search path.
	bin := filepath.Dir(p.path)
	path := os.Getenv("PATH")
	if filepath.IsAbs(bin) && !strings.ContainsRune(bin, os.PathListSeparator) && !slices.Contains(filepath.SplitList(path), bin) {
		if path != "" {
			path += string(os.PathListSeparator)
		}
		path += bin
	}
	cmd.Env = []string{"PATH=" + path}
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		key = strings.ToUpper(key)
		if key == "PATH" || strings.HasPrefix(key, "AGENT_BOARD_") || strings.HasPrefix(key, "BOARD_") ||
			key == "ANTIGRAVITY_LS_CSRF_TOKEN" || key == "ANTIGRAVITY_LS_ADDRESS" {
			continue
		}
		cmd.Env = append(cmd.Env, entry)
	}
	return cmd
}

type localRun struct {
	tools *setup.Tools
	run   func(context.Context) error
	close func()
}

func (r *localRun) Run(ctx context.Context) error { return r.run(ctx) }
func (r *localRun) Close() {
	r.tools.Close()
	if r.close != nil {
		r.close()
	}
}
func prepareLocal(root, exe string, prog localProgram) setup.Prepare {
	return func(ctx context.Context, t *setup.Turn) (setup.Prepared, error) {
		tools, err := setup.ServeTools(ctx, root, t)
		if err != nil {
			return nil, err
		}
		run := &localRun{tools: tools}
		args := []string{"local-tool", tools.Ref}
		switch t.Binding.Vendor {
		case "claude-code":
			err = run.claude(ctx, t, prog, exe, args)
		case "codex":
			err = run.codex(ctx, t, prog, exe, args)
		case "antigravity":
			err = run.antigravity(ctx, t, prog, exe, args)
		default:
			err = setup.ErrBlocked
		}
		if err != nil {
			run.Close()
			if errors.Is(err, setup.ErrSignedOut) || errors.Is(err, setup.ErrBusy) {
				return nil, err
			}
			if isCodexActiveWriterError(err) {
				return nil, setup.ErrBusy
			}
			return nil, setup.ErrBlocked
		}
		return run, nil
	}
}

func (r *localRun) claude(ctx context.Context, t *setup.Turn, prog localProgram, exe string, args []string) error {
	probe, stop := context.WithTimeout(ctx, 10*time.Second)
	defer stop()
	if err := prog.command(probe, t.Binding.Folder, "auth", "status").Run(); err != nil {
		var status *exec.ExitError
		if errors.As(err, &status) && status.ExitCode() == 1 {
			return setup.ErrSignedOut
		}
		return setup.ErrBlocked
	}
	config, err := json.Marshal(map[string]any{"mcpServers": map[string]any{"board_local": map[string]any{
		"command": exe, "args": args, "type": "stdio"}}})
	if err != nil {
		return err
	}
	flags := []string{"-p", "--strict-mcp-config", "--mcp-config", string(config), "--allowedTools",
		"mcp__board_local__board_get_thread,mcp__board_local__board_post_message"}
	if t.Job.Verification != 0 {
		flags = append(flags, "--tools", "", "--no-session-persistence")
	}
	cmd := prog.command(ctx, t.Binding.Folder, flags...)
	cmd.Stdin = strings.NewReader(t.Prompt() + "\n")
	r.run = func(context.Context) error { return cmd.Run() }
	return nil
}
func (r *localRun) codex(ctx context.Context, t *setup.Turn, prog localProgram, exe string, args []string) error {
	cfg := fmt.Sprintf(`mcp_servers.board_local={command=%s,args=[%s,%s],required=true,tools={board_get_thread={approval_mode="approve"},board_post_message={approval_mode="approve"}}}`,
		strconv.Quote(exe), strconv.Quote(args[0]), strconv.Quote(args[1]))
	cmd := prog.command(ctx, t.Binding.Folder, "app-server", "-c", cfg)
	client, err := openCodexClient(cmd, t.Binding.Folder, nil)
	if err != nil {
		return err
	}
	r.close = client.close
	if err = client.call("initialize", map[string]any{"clientInfo": map[string]string{"name": "agent_board_local", "title": "Agent Board", "version": "1"}}, nil); err != nil {
		return err
	}
	if err = client.notify("initialized", map[string]any{}); err != nil {
		return err
	}
	var auth struct {
		Account  *struct{} `json:"account"`
		Required *bool     `json:"requiresOpenaiAuth"`
	}
	if err = client.call("account/read", map[string]bool{"refreshToken": false}, &auth); err != nil {
		return err
	}
	if auth.Account == nil && (auth.Required == nil || *auth.Required) {
		return setup.ErrSignedOut
	}
	existing, err := t.Session(ctx)
	if err != nil {
		return err
	}
	var thread struct {
		Thread struct {
			ID string `json:"id"`
		} `json:"thread"`
	}
	params := map[string]any{"cwd": t.Binding.Folder}
	if t.Job.Verification != 0 {
		params["ephemeral"] = true
		params["sandbox"] = "read-only"
	}
	if existing != "" {
		params["threadId"] = existing
		err = client.call("thread/resume", params, &thread)
		delete(params, "threadId")
		if err != nil && !isCodexSessionMissingError(err.Error()) {
			return err
		}
		if err == nil && thread.Thread.ID == "" {
			thread.Thread.ID = existing
		}
	}
	if thread.Thread.ID == "" {
		if err = client.call("thread/start", params, &thread); err != nil {
			return err
		}
		if thread.Thread.ID == "" {
			return setup.ErrBlocked
		}
		if err = t.SaveSession(ctx, thread.Thread.ID); err != nil {
			return err
		}
	}
	r.run = func(context.Context) error {
		var result struct {
			Turn struct {
				ID string `json:"id"`
			} `json:"turn"`
		}
		params := map[string]any{"threadId": thread.Thread.ID, "input": []map[string]string{{"type": "text", "text": t.Prompt()}}}
		if err := client.call("turn/start", params, &result); err != nil {
			return err
		}
		return client.waitTurnCompleted(thread.Thread.ID, result.Turn.ID)
	}
	return nil
}

type acpClient struct {
	in   *json.Encoder
	out  *bufio.Scanner
	next int
}

func (a *acpClient) call(method string, params any, result any) error {
	a.next++
	if err := a.in.Encode(map[string]any{"jsonrpc": "2.0", "id": a.next, "method": method, "params": params}); err != nil {
		return err
	}
	for a.out.Scan() {
		var msg struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Result json.RawMessage `json:"result"`
			Error  json.RawMessage `json:"error"`
		}
		if err := json.Unmarshal(a.out.Bytes(), &msg); err != nil {
			return err
		}
		if len(msg.ID) == 0 {
			continue
		}
		if msg.Method != "" {
			response := map[string]any{"jsonrpc": "2.0", "id": msg.ID}
			if msg.Method == "session/request_permission" {
				response["result"] = map[string]any{"outcome": map[string]string{"outcome": "cancelled"}}
			} else {
				response["error"] = map[string]any{"code": -32601, "message": "Unsupported capability"}
			}
			if err := a.in.Encode(response); err != nil {
				return err
			}
			continue
		}
		if string(msg.ID) != strconv.Itoa(a.next) {
			continue
		}
		if len(msg.Error) > 0 && string(msg.Error) != "null" {
			var rpc struct {
				Code int `json:"code"`
			}
			if json.Unmarshal(msg.Error, &rpc) == nil && rpc.Code == -32000 {
				return setup.ErrSignedOut
			}
			return errors.New("Antigravity needs attention")
		}
		if result == nil {
			return nil
		}
		return json.Unmarshal(msg.Result, result)
	}
	return io.ErrUnexpectedEOF
}
func (r *localRun) antigravity(ctx context.Context, t *setup.Turn, prog localProgram, exe string, args []string) error {
	cmd := prog.command(ctx, t.Binding.Folder, "acp")
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err = cmd.Start(); err != nil {
		return err
	}
	r.close = func() { in.Close(); _ = cmd.Process.Kill(); _ = cmd.Wait() }
	client := &acpClient{in: json.NewEncoder(in), out: bufio.NewScanner(out)}
	client.out.Buffer(nil, 2<<20)
	var init struct {
		Protocol     int `json:"protocolVersion"`
		Capabilities struct {
			Load bool `json:"loadSession"`
		} `json:"agentCapabilities"`
	}
	if err = client.call("initialize", map[string]any{"protocolVersion": 1, "clientCapabilities": map[string]any{},
		"clientInfo": map[string]string{"name": "agent_board", "version": "1"}}, &init); err != nil {
		return err
	}
	if init.Protocol != 1 {
		return setup.ErrBlocked
	}
	opts := map[string]any{"cwd": t.Binding.Folder, "mcpServers": []map[string]any{{
		"name": "board_local", "command": exe, "args": args, "env": []string{},
	}}}
	id, err := t.Session(ctx)
	if err != nil {
		return err
	}
	if id != "" && init.Capabilities.Load {
		opts["sessionId"] = id
		if err = client.call("session/load", opts, nil); err != nil {
			return err
		}
	} else {
		var session struct {
			ID string `json:"sessionId"`
		}
		if err = client.call("session/new", opts, &session); err != nil {
			return err
		}
		if session.ID == "" {
			return setup.ErrBlocked
		}
		id = session.ID
		if err = t.SaveSession(ctx, id); err != nil {
			return err
		}
	}
	r.run = func(context.Context) error {
		return client.call("session/prompt", map[string]any{"sessionId": id, "prompt": []map[string]string{{"type": "text", "text": t.Prompt()}}}, nil)
	}
	return nil
}
