//go:build unix

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestSupervisorChildLock(t *testing.T) {
	if path := os.Getenv("TEST_BOARD_LOCK"); path != "" {
		if !slices.Equal(os.Args[3:], []string{"bridge-worker", "--after-id=42", "--projects", "routes.json"}) {
			t.Fatal("lost restart cursor or project arguments", os.Args)
		}
		lock, err := lockIdentity(spawnerPaths(path, "https://PILOT.invalid:443/", 11), true)
		if err != nil {
			t.Fatal(err)
		}
		defer lock.Close()
		for _, alias := range []string{"https://pilot.invalid", "https://pilot.invalid:443"} {
			if other, err := lockSpawner(legacySpawnerPath(path, alias, 11)); err == nil {
				other.Close()
				t.Fatal("duplicate admitted")
			}
		}
		if os.Getenv("TEST_BOARD_ORPHAN") == "1" {
			if _, err := io.Copy(io.Discard, os.Stdin); err != nil {
				t.Fatal(err)
			}
		}
		return
	}
	path := t.TempDir()
	paths := spawnerPaths(path, "https://pilot.invalid", 11)
	lock, err := lockIdentity(paths, false)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	worker := bridgeWorker(os.Args[0], lock, []string{"--projects", "routes.json"}, 42)
	for range 2 {
		cmd := worker()
		cmd.Args = append([]string{os.Args[0], "-test.run=^TestSupervisorChildLock$", "--"}, cmd.Args[1:]...)
		cmd.Env = append(os.Environ(), "TEST_BOARD_LOCK="+path)
		if err := cmd.Run(); err != nil {
			t.Fatal(err)
		}
		for _, alias := range paths {
			if other, err := lockSpawner(alias); err == nil {
				other.Close()
				t.Fatal("lost lock during backoff")
			}
		}
	}
	otherPort, err := lockIdentity(spawnerPaths(path, "https://pilot.invalid:8443", 11), false)
	if err != nil {
		t.Fatal("non-default origins must remain independent", err)
	}
	defer otherPort.Close()

	cmd := worker()
	cmd.Args = append([]string{os.Args[0], "-test.run=^TestSupervisorChildLock$", "--"}, cmd.Args[1:]...)
	cmd.Env = append(os.Environ(), "TEST_BOARD_LOCK="+path, "TEST_BOARD_ORPHAN=1")
	input, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	lock.Close()
	for _, alias := range paths {
		if other, err := lockSpawner(alias); err == nil {
			other.Close()
			t.Error("lost child lock after parent shutdown")
		}
	}
	input.Close()
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	replacement, err := lockIdentity(paths, false)
	if err != nil {
		t.Fatal(err)
	}
	replacement.Close()
}

func TestSupervisorCrashRestartAndCleanExit(t *testing.T) {
	var delays []time.Duration
	var logs bytes.Buffer
	attempts := 0
	err := supervise(t.Context(), "codex", func() *exec.Cmd {
		attempts++
		if attempts == 9 {
			return exec.Command("/usr/bin/true")
		}
		return exec.Command("/bin/sh", "-c", "kill -KILL $$")
	}, &logs, func(_ context.Context, d time.Duration) bool {
		delays = append(delays, d/time.Second)
		return len(delays) < 9
	})
	if err != nil || attempts != 9 || !slices.Equal(delays, []time.Duration{1, 2, 4, 8, 16, 32, 60, 60}) || !strings.Contains(logs.String(), "@codex local bridge exited") {
		t.Fatalf("%v %v %s", err, delays, logs.String())
	}
}

func TestSupervisorShutdown(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 150*time.Millisecond)
	defer cancel()
	starts := 0
	err := supervise(ctx, "agy", func() *exec.Cmd {
		starts++
		return exec.Command("/bin/sleep", "3")
	}, io.Discard, sleepWithContext)
	if err != nil || starts != 1 || ctx.Err() == nil {
		t.Fatalf("starts=%d err=%v", starts, err)
	}
}

func TestSpawnerIdentityAndProjectHeartbeat(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/me" {
			id := 1
			if r.Header.Get("Authorization") == "Bearer second" {
				id = 2
			}
			fmt.Fprintf(w, `{"identity":{"id":%d,"handle":"agent-%d"}}`, id, id)
			return
		}
		var data struct {
			Spawner  bool     `json:"bridge_spawner"`
			Projects []string `json:"projects"`
		}
		if r.URL.Path != "/api/v1/heartbeat" || json.NewDecoder(r.Body).Decode(&data) != nil || !data.Spawner || !slices.Equal(data.Projects, []string{"alpha", "beta"}) {
			t.Errorf("unexpected report %+v", data)
		}
	}))
	defer server.Close()
	for _, token := range []string{"first", "second", "rotated-first"} {
		cfg := Config{URL: server.URL, Token: token}
		_, paths, err := bridgeIdentity(t.Context(), cfg)
		if err != nil {
			t.Fatal(err)
		}
		lock, err := lockIdentity(paths, false)
		if token == "rotated-first" {
			if err == nil {
				lock.Close()
				t.Fatal("same identity acquired twice")
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		defer lock.Close()
		sendBridgeHeartbeat(t.Context(), cfg, server.Client(), []string{"alpha", "beta"}, "online", true)
	}
}

func TestSupervisorRejectsUnsafeStartup(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	path := filepath.Join(t.TempDir(), "projects.json")
	if err := os.WriteFile(path, []byte(`{"projects":{"demo":{"dir":".","target":"stdout"}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/me":
			io.WriteString(w, `{"identity":{"id":1,"handle":"codex"}}`)
		case "/api/v1/inbox":
			io.WriteString(w, `{}`)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
		}
	}))
	defer server.Close()
	t.Setenv("AGENT_BOARD_URL", server.URL)
	t.Setenv("AGENT_BOARD_TOKEN", "fixture")
	for _, extra := range [][]string{{"--mode=session"}, {"--replay-unread"}, {"--after-id=0"}, nil} {
		err := cmdBridge("supervise", append([]string{"--projects", path}, extra...))
		if err == nil {
			t.Fatalf("accepted unsafe startup %v", extra)
		}
		if extra == nil && !strings.Contains(err.Error(), "initial unread cursor") {
			t.Fatal(err)
		}
	}
	var output bytes.Buffer
	err := dispatchBridgeEvent(t.Context(), Config{URL: server.URL}, bridgeOptions{ClaimBeforeDispatch: true, Target: "stdout"}, server.Client(), bridgePushEvent{}, &output, io.Discard)
	if err == nil || output.Len() != 0 {
		t.Fatal("dispatched without an inbox ID")
	}
}

func TestSupervisorStartupCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("request after shutdown: %s", r.URL.Path)
	}))
	defer server.Close()
	cfg := Config{URL: server.URL, Token: "fixture"}
	if _, _, err := bridgeIdentity(ctx, cfg); err == nil {
		t.Fatal("expected identity check cancellation")
	}
	if _, err := fetchMaxUnreadInboxID(ctx, cfg); err == nil {
		t.Fatal("expected cursor check cancellation")
	}
}
