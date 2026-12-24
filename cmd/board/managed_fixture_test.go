//go:build board_fixture

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"app/internal/setup"
)

// Only present in the opt-in disposable browser-test binary. Never fall back
// to an installed agent, the user's browser, an OS vault, or real startup.
type fixtureVault string

func (v fixtureVault) name(key string) string {
	return filepath.Join(string(v), "fake-"+setup.Challenge(key))
}
func (v fixtureVault) Read(_ context.Context, key string) (string, error) {
	if strings.HasSuffix(key, "/codex") {
		if _, err := os.Stat(filepath.Join(string(v), "locked-codex-grant")); err == nil {
			return "", setup.ErrVault
		}
	}
	data, err := os.ReadFile(v.name(key))
	return string(data), err
}
func (v fixtureVault) Store(_ context.Context, key, value string) error {
	return os.WriteFile(v.name(key), []byte(value), 0600)
}
func (v fixtureVault) Remove(_ context.Context, key string) error { return os.Remove(v.name(key)) }

// Only hard links to this test binary may play an installed agent.
func fixtureProgram(home, path string) bool {
	if dir := filepath.Dir(path); dir != home && dir != filepath.Join(home, ".local", "bin") {
		return false
	}
	original := "board"
	if os.PathSeparator == '\\' {
		original += ".exe"
	}
	want, err := os.Stat(filepath.Join(home, original))
	if err != nil {
		return false
	}
	got, err := os.Lstat(path)
	return err == nil && got.Mode().IsRegular() && os.SameFile(want, got)
}

type fixtureTransport struct{ http.RoundTripper }

func (t fixtureTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Scheme != "http" || req.URL.Hostname() != "127.0.0.1" || req.URL.Port() == "" {
		return nil, errors.New("fixtures only use loopback")
	}
	if origin := os.Getenv("AB_FIXTURE_ORIGIN"); origin != "" && "http://"+req.URL.Host != origin {
		return nil, errors.New("incorrect fixture origin")
	}
	return t.RoundTripper.RoundTrip(req)
}

func TestMain(m *testing.M) {
	http.DefaultTransport = fixtureTransport{http.DefaultTransport}
	home, err := os.UserHomeDir()
	if err != nil || home == "" || home != os.Getenv("AB_FIXTURE_HOME") {
		os.Exit(90)
	}
	if _, err := os.Stat(filepath.Join(home, ".isolated")); err != nil {
		os.Exit(91)
	}
	exe, err := os.Executable()
	if err != nil || !fixtureProgram(home, exe) {
		os.Exit(92)
	}
	ctx := context.Background()
	role := strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe")
	if role == "claude" || role == "codex" || role == "agy" {
		err = fixtureAgent(role, home)
	} else if len(os.Args) > 1 {
		root, _ := managedRoot()
		switch os.Args[1] {
		case "local-helper":
			open := func(url string) error {
				name := "approval"
				if strings.HasPrefix(url, "file:") {
					name = "window"
				}
				// Two desktop launches can finish together. Publish one
				// complete URL for the test browser, never a partial file.
				next, err := os.CreateTemp(home, ".launch-")
				if err != nil {
					return err
				}
				defer os.Remove(next.Name())
				_, err = next.WriteString(url)
				closed := next.Close()
				if err != nil {
					return err
				}
				if closed != nil {
					return closed
				}
				return os.Rename(next.Name(), filepath.Join(home, name))
			}
			startup := func(_, _ string, on bool) error {
				return os.WriteFile(filepath.Join(home, "startup"), []byte(fmt.Sprint(on)), 0600)
			}
			err = runLocalHost(ctx, root, exe, len(os.Args) > 2, false, fixtureVault(home), open, startup)
		case "local-worker":
			for _, name := range []string{"claude-code", "codex", "antigravity"} {
				p, findErr := findProgram(name)
				if findErr != nil || !fixtureProgram(home, p.path) {
					os.Exit(93)
				}
			}
			err = runIdentity(ctx, root, exe, os.Stdin, os.Stdout, fixtureVault(home))
		case "desktop", "setup", "status", "local-tool", "pause", "resume", "disconnect", "quit":
			err = managedCommand(os.Args[1], os.Args[2:])
		default:
			os.Exit(94)
		}
	} else {
		os.Exit(95)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(0)
}

var toolRef = regexp.MustCompile(`"local-tool",\s*"([a-zA-Z0-9_-]{43})"`)

func fixtureAgent(role, home string) error {
	if _, err := exec.LookPath(filepath.Base(os.Args[0])); err != nil {
		return errors.New("runner directory missing at sign-in")
	}
	cwd, _ := os.Getwd()
	if !strings.HasPrefix(cwd, home+string(filepath.Separator)) {
		return errors.New("wrong folder")
	}
	args := strings.Join(os.Args[1:], " ")
	if strings.Contains(args, "skip-permissions") || strings.Contains(args, "Bearer ") || strings.Contains(args, "approval_policy=") {
		return errors.New("unsafe arguments")
	}
	reply := func(config string) error {
		deadline := time.Now().Add(100 * time.Second)
		for {
			if _, err := os.Stat(filepath.Join(home, "hold-"+role)); os.IsNotExist(err) {
				break
			}
			if time.Now().After(deadline) {
				return errors.New("simulated delay exceeded deadline")
			}
			time.Sleep(100 * time.Millisecond)
		}
		match := toolRef.FindStringSubmatch(config)
		if len(match) != 2 {
			return errors.New("missing scoped tools")
		}
		requests := strings.Join([]string{
			`{"id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25"}}`,
			`{"id":2,"method":"tools/list"}`,
			`{"id":3,"method":"tools/call","params":{"name":"board_get_thread","arguments":{}}}`,
			`{"id":4,"method":"tools/call","params":{"name":"board_post_message","arguments":{"body":"wrong thread","thread_id":123}}}`,
			`{"id":5,"method":"tools/call","params":{"name":"board_post_message","arguments":{"body":"Hello from ` + role + `."}}}`,
		}, "\n") + "\n"
		cmd := exec.Command(filepath.Join(home, filepath.Base(os.Args[0])), "local-tool", match[1])
		cmd.Path = filepath.Join(home, "board")
		if os.PathSeparator == '\\' {
			cmd.Path += ".exe"
		}
		cmd.Args[0] = cmd.Path
		cmd.Stdin = strings.NewReader(requests)
		out, err := cmd.Output()
		if err != nil {
			return err
		}
		if !bytes.Contains(out, []byte("Posted direct reply")) || !bytes.Contains(out, []byte("Action unavailable")) {
			return errors.New("tool scope failed")
		}
		f, err := os.OpenFile(filepath.Join(home, "calls"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		defer f.Close()
		_, err = fmt.Fprintln(f, role, filepath.Base(cwd))
		return err
	}
	if role == "claude" {
		if args == "auth status" {
			if _, err := os.Stat(filepath.Join(home, "claude-locked")); err == nil {
				return errors.New("test signed out")
			}
			return nil
		}
		if !strings.Contains(args, "--strict-mcp-config") {
			return errors.New("broad tool access")
		}
		if _, err := io.ReadAll(os.Stdin); err != nil {
			return err
		}
		return reply(args)
	}
	decoder, encoder := json.NewDecoder(os.Stdin), json.NewEncoder(os.Stdout)
	for {
		var request struct {
			ID     int
			Method string
			Params json.RawMessage
		}
		if err := decoder.Decode(&request); err != nil {
			return nil
		}
		if request.ID == 0 {
			continue
		}
		var result any = struct{}{}
		switch request.Method {
		case "initialize":
			result = map[string]any{"protocolVersion": 1}
		case "account/read":
			if !strings.Contains(string(request.Params), `"refreshToken":false`) {
				return errors.New("attempted token refresh")
			}
			result = map[string]any{"requiresOpenaiAuth": true, "account": map[string]string{"type": "chatgpt"}}
		case "thread/start", "thread/resume":
			result = map[string]any{"thread": map[string]string{"id": "codex-thread"}}
		case "turn/start":
			if err := reply(args); err != nil {
				return err
			}
			result = map[string]any{"turn": map[string]string{"id": "turn-1"}}
		case "session/load", "session/new":
			args = string(request.Params)
			result = map[string]any{"sessionId": "agent-session"}
		case "session/prompt":
			if err := reply(args); err != nil {
				return err
			}
			result = map[string]string{"stopReason": "end_turn"}
		default:
			return errors.New("unexpected RPC")
		}
		if err := encoder.Encode(map[string]any{"id": request.ID, "result": result}); err != nil {
			return err
		}
		if request.Method == "turn/start" {
			if err := encoder.Encode(map[string]any{"method": "turn/completed", "params": map[string]any{
				"threadId": "codex-thread", "turn": map[string]string{"id": "turn-1", "status": "completed"},
			}}); err != nil {
				return err
			}
		}
	}
}
