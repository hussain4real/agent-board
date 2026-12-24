package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

func bridgeIdentity(ctx context.Context, cfg Config) (string, []string, error) {
	cfg.diagnostic = true
	raw, _, err := doAPIContext(ctx, cfg, http.MethodGet, "/api/v1/me", nil)
	if err != nil {
		return "", nil, errors.New("cannot verify bridge identity with Agent Board")
	}
	var me struct {
		Identity struct {
			ID     int64  `json:"id"`
			Handle string `json:"handle"`
		} `json:"identity"`
	}
	if json.Unmarshal(raw, &me) != nil || me.Identity.ID <= 0 || me.Identity.Handle == "" {
		return "", nil, errors.New("invalid bridge identity")
	}
	path, err := configPath()
	if err != nil {
		return "", nil, err
	}
	return me.Identity.Handle, spawnerPaths(filepath.Dir(path), cfg.URL, me.Identity.ID), nil
}

func spawnerPaths(root, origin string, id int64) []string {
	origin = strings.TrimRight(strings.ToLower(origin), "/")
	// Older manual clients hash the configured authority verbatim. Keep
	// both lock names for the full lifetime of the parent and each child.
	if u, err := url.Parse(origin); err == nil && u.Scheme == "https" && u.Host != "" && u.Path == "" &&
		u.RawQuery == "" && u.Fragment == "" && (u.Port() == "" || u.Port() == "443") {
		origin = strings.TrimSuffix(origin, ":443")
		return []string{legacySpawnerPath(root, origin, id), legacySpawnerPath(root, origin+":443", id)}
	}
	return []string{legacySpawnerPath(root, origin, id)}
}

type spawnerLocks []*os.File

func (locks spawnerLocks) Close() {
	for _, lock := range locks {
		lock.Close()
	}
}

func lockSpawner(path string) (*os.File, error) {
	return openSpawnerLock(path, 0)
}

func lockIdentity(paths []string, inherited bool) (spawnerLocks, error) {
	var locks spawnerLocks
	for i, path := range paths {
		fd := 0
		if inherited {
			fd = 3 + i // os/exec maps ExtraFiles to descriptors starting at 3.
		}
		lock, err := openSpawnerLock(path, fd)
		if err != nil {
			locks.Close()
			return nil, err
		}
		locks = append(locks, lock)
	}
	return locks, nil
}

func legacySpawnerPath(root, origin string, id int64) string {
	key := fmt.Sprintf("%x-%d.lock", sha256.Sum256([]byte(origin)), id)
	return filepath.Join(root, "bridges", key)
}

func superviseBridge(ctx context.Context, handle string, locks spawnerLocks, args []string, floor int64) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return supervise(ctx, handle, bridgeWorker(exe, locks, args, floor), os.Stderr, sleepWithContext)
}

func bridgeWorker(exe string, locks spawnerLocks, args []string, floor int64) func() *exec.Cmd {
	childArgs := append([]string{"bridge-worker", fmt.Sprintf("--after-id=%d", floor)}, args...)
	return func() *exec.Cmd {
		cmd := exec.Command(exe, childArgs...)
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		cmd.ExtraFiles = locks
		return cmd
	}
}

func supervise(ctx context.Context, handle string, child func() *exec.Cmd, out io.Writer, wait func(context.Context, time.Duration) bool) error {
	const initial = time.Second
	delay := initial
	for ctx.Err() == nil {
		cmd := child()
		started := time.Now()
		if err := cmd.Start(); err != nil {
			return err
		}
		fmt.Fprintf(out, "@%s local bridge process started (pid=%d)\n", handle, cmd.Process.Pid)
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		var err error
		select {
		case <-ctx.Done():
			_ = cmd.Process.Signal(syscall.SIGTERM)
			<-done
			fmt.Fprintf(out, "@%s local bridge stopped\n", handle)
			return nil
		case err = <-done:
		}
		if ctx.Err() != nil || err == nil {
			fmt.Fprintf(out, "@%s local bridge exited; supervision stopped\n", handle)
			return nil
		}
		if time.Since(started) >= time.Minute {
			delay = initial
		}
		fmt.Fprintf(out, "@%s local bridge exited (%v), restarting in %s\n", handle, err, delay)
		if !wait(ctx, delay) {
			return nil
		}
		delay = min(2*delay, time.Minute)
	}
	return nil
}
