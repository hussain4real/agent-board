package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"sync"
	"time"

	"app/internal/setup"
)

var workspaceOrigin string // Set only in verified workspace-specific packages.

type localRequest struct {
	History   map[string]string `json:"history,omitempty"`
	desktop   bool
	Action    string          `json:"action"`
	Key       string          `json:"key"`
	Origin    string          `json:"origin"`
	Folder    string          `json:"folder"`
	Agents    []string        `json:"agents"`
	Grant     int64           `json:"grant_id"`
	On        bool            `json:"on"`
	Draft     setup.Draft     `json:"draft"`
	Operation setup.Operation `json:"operation"`
}
type localResponse struct {
	PID     int         `json:"pid,omitempty"`
	Mode    string      `json:"mode,omitempty"`
	Error   string      `json:"error,omitempty"`
	Message string      `json:"message,omitempty"`
	Folder  string      `json:"folder,omitempty"`
	State   *localState `json:"state,omitempty"`
}
type localState struct {
	PID          int           `json:"pid"`
	Version      int           `json:"version"`
	Origin       string        `json:"origin"`
	Accounts     []accountView `json:"accounts"`
	Installed    []string      `json:"installed"`
	Phase        string        `json:"phase"`
	Match        string        `json:"match,omitempty"`
	Issue        string        `json:"issue,omitempty"`
	StartupIssue bool          `json:"startup_issue"`
}
type localHost struct {
	ctx                 context.Context
	cancel              context.CancelFunc
	root, exe           string
	vault               setup.Vault
	open                func(string) error
	register            func(string, string, bool) error
	worker              func() *exec.Cmd
	window              func() error
	mu                  sync.Mutex
	accounts            map[string]*account
	phase, match, issue string
	startupIssue        bool
	pairing             context.CancelFunc
	pairDone            chan struct{}
	startupMu           sync.Mutex
	gate                chan struct{}
	staged              bool
	retiring            bool
}

func (h *localHost) add(p setup.Profile) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.retiring {
		return setup.ErrBlocked
	}
	if a := h.accounts[p.Key()]; a != nil {
		a.wake()
		return nil
	}
	a, err := openAccount(h.ctx, h.root, h.vault, p, h.worker, h.gate, func() { _ = h.startup() })
	if err != nil {
		return err
	}
	h.accounts[p.Key()] = a
	return nil
}
func (h *localHost) load(startup bool) error {
	profiles, err := setup.Profiles(h.root)
	if err != nil {
		return err
	}
	for _, p := range profiles {
		if startup {
			cache, err := setup.Open(filepath.Join(h.root, "profiles"), p)
			if err != nil {
				return err
			}
			enabled, active, err := cache.Enabled(h.ctx)
			cache.Close()
			if err != nil {
				return err
			}
			if !enabled || !active {
				continue
			}
		}
		if err = h.add(p); err != nil {
			return err
		}
	}
	return nil
}
func (h *localHost) list() []*account {
	h.mu.Lock()
	defer h.mu.Unlock()
	accounts := make([]*account, 0, len(h.accounts))
	for _, a := range h.accounts {
		accounts = append(accounts, a)
	}
	sort.Slice(accounts, func(i, j int) bool { return accounts[i].cache.Key() < accounts[j].cache.Key() })
	return accounts
}
func (h *localHost) shutdown() {
	h.cancel()
	h.mu.Lock()
	done := h.pairDone
	h.mu.Unlock()
	if done != nil {
		<-done
	}
	for _, a := range h.list() {
		a.close()
	}
}
func (h *localHost) startup() error {
	h.startupMu.Lock()
	defer h.startupMu.Unlock()
	on := false
	for _, a := range h.list() {
		enabled, active, err := a.cache.Enabled(h.ctx)
		if err != nil {
			return err
		}
		if enabled && active {
			on = true
		}
	}
	err := h.register(h.exe, h.root, on)
	h.mu.Lock()
	h.startupIssue = err != nil
	h.mu.Unlock()
	if err != nil {
		return errors.New("sign-in startup is unavailable. Keep Agent Board open and try again")
	}
	return nil
}
func installedVendors() []string {
	result := []string{}
	for _, vendor := range setup.Vendors {
		if _, err := findProgram(vendor); err == nil {
			result = append(result, vendor)
		}
	}
	return result
}
func (h *localHost) status(ctx context.Context, req localRequest) (*localState, error) {
	h.mu.Lock()
	state := localState{PID: os.Getpid(), Version: setup.Version, Origin: workspaceOrigin, Phase: h.phase, Match: h.match, Issue: h.issue, StartupIssue: h.startupIssue,
		Accounts: []accountView{}}
	h.mu.Unlock()
	state.Installed = installedVendors()
	for _, a := range h.list() {
		s, err := a.view(ctx, req.History[a.cache.Key()], req.desktop)
		if err != nil {
			return nil, err
		}
		if state.Origin == "" {
			state.Origin = s.Origin
		}
		state.Accounts = append(state.Accounts, s)
	}
	return &state, nil
}
func (h *localHost) startPair(req localRequest) (string, error) {
	origin, err := setup.Origin(req.Origin)
	if err != nil {
		return "", err
	}
	if req.Action != "recover" {
		if req.Folder == "" {
			return "", errors.New("choose a local folder")
		}
		req.Folder, err = setup.CanonicalFolder(req.Folder)
		if err != nil {
			return "", err
		}
		if req.Agents == nil {
			req.Agents = installedVendors()
		}
		if len(req.Agents) == 0 {
			return "", errors.New("open a supported agent and make its CLI available")
		}
		for _, v := range req.Agents {
			if !slices.Contains(setup.Vendors, v) {
				return "", setup.ErrBlocked
			}
		}
	}
	h.mu.Lock()
	if h.pairing != nil || h.retiring {
		h.mu.Unlock()
		return "", errors.New("finish the current approval or run board setup --cancel")
	}
	ctx, cancel := context.WithCancel(h.ctx)
	done := make(chan struct{})
	h.phase, h.match, h.issue, h.pairing, h.pairDone = "preparing", "", "", cancel, done
	h.mu.Unlock()
	started := make(chan string, 1)
	go func() {
		defer close(done)
		defer cancel()
		pairer := setup.Pairer{Client: setup.Client{Origin: origin}, Root: h.root, Vault: h.vault,
			Open: func(url, match string) error {
				h.mu.Lock()
				h.phase, h.match = "approving", match
				h.mu.Unlock()
				if err := h.open(url); err != nil {
					return err
				}
				started <- match
				return nil
			}}
		var config setup.Installation
		var err error
		if req.Action == "recover" {
			config, err = pairer.Resume(ctx)
		} else {
			config, err = pairer.Pair(ctx, req.Folder, req.Agents)
		}
		if err == nil {
			err = h.add(setup.Profile{Origin: origin, Workspace: config.Workspace, Owner: config.Owner, DeviceID: config.DeviceID})
			if err == nil {
				_ = h.startup()
			}
		}
		h.mu.Lock()
		h.phase = "connected"
		h.match = ""
		h.pairing = nil
		if err != nil {
			h.phase = "blocked"
			h.issue = err.Error()
			if errors.Is(err, context.Canceled) || errors.Is(err, setup.ErrDenied) {
				h.phase = "cancelled"
				h.issue = ""
			}
			if errors.Is(err, setup.ErrInterrupted) {
				h.phase = "interrupted"
			}
		}
		h.mu.Unlock()
	}()
	select {
	case code := <-started:
		return "Match " + code + " in your browser before you approve.", nil
	case <-done:
		h.mu.Lock()
		defer h.mu.Unlock()
		if h.issue != "" {
			return "", errors.New(h.issue)
		}
		return h.phase, nil
	case <-h.ctx.Done():
		return "", h.ctx.Err()
	}
}
func (h *localHost) do(ctx context.Context, r localRequest) (localResponse, error) {
	var response localResponse
	if r.Action == "ping" {
		h.mu.Lock()
		defer h.mu.Unlock()
		mode := "active"
		if h.staged {
			mode = "staged"
		} else if h.retiring {
			mode = "retiring"
		}
		return localResponse{Message: buildInfo(), PID: os.Getpid(), Mode: mode}, nil
	}
	if r.Action == "retire" && !r.desktop {
		return h.retire(r.Key)
	}
	if r.Action == "activate" && !r.desktop {
		return response, h.activate(r.Key)
	}
	h.mu.Lock()
	blocked := h.retiring || h.staged
	h.mu.Unlock()
	if blocked && r.Action != "quit" {
		return response, errors.New("the helper is updating")
	}
	switch r.Action {
	case "desktop":
		if err := h.load(false); err != nil {
			return response, err
		}
		return response, h.window()
	case "folder":
		folder, err := chooseFolder(ctx)
		return localResponse{Folder: folder}, err
	case "status":
		view, err := h.status(ctx, r)
		return localResponse{State: view}, err
	case "setup", "recover":
		message, err := h.startPair(r)
		return localResponse{Message: message}, err
	case "cancel":
		h.mu.Lock()
		if h.pairing == nil {
			h.mu.Unlock()
			return response, nil
		}
		done := h.pairDone
		h.pairing()
		h.mu.Unlock()
		select {
		case <-done:
			return response, nil
		case <-ctx.Done():
			return response, ctx.Err()
		}
	case "quit":
		time.AfterFunc(150*time.Millisecond, h.cancel)
		return localResponse{Message: "Closing the local helper."}, nil
	}
	accounts := h.list()
	if r.Key == "" && len(accounts) == 1 {
		r.Key = accounts[0].cache.Key()
	}
	h.mu.Lock()
	a := h.accounts[r.Key]
	h.mu.Unlock()
	if a == nil {
		return response, errors.New("choose the paired profile first")
	}
	switch r.Action {
	case "pause", "resume", "revoke":
		return response, a.change(ctx, r.Grant, r.Action)
	case "draft":
		return response, a.cache.SaveDraft(ctx, r.Draft)
	case "send":
		id, err := a.cache.Enqueue(ctx, r.Operation)
		if err == nil {
			a.wake()
		}
		return localResponse{Message: id}, err
	case "discard":
		return response, a.cache.DiscardConflict(ctx, r.Operation.ID)
	case "startup":
		if err := a.cache.SetStartup(ctx, r.On); err != nil {
			return response, err
		}
		return response, h.startup()
	case "sync":
		a.wake()
		return response, nil
	}
	return response, errors.New("unknown helper action")
}
func (h *localHost) command(conn io.ReadWriteCloser) {
	defer conn.Close()
	var req localRequest
	if err := json.NewDecoder(io.LimitReader(conn, 65536)).Decode(&req); err != nil {
		return
	}
	result, err := h.do(h.ctx, req)
	if err != nil {
		result.Error = err.Error()
	}
	if err := json.NewEncoder(conn).Encode(result); req.Action == "retire" && result.Error == "" {
		if err == nil {
			h.cancel()
		} else {
			h.mu.Lock()
			h.cancelRetirement()
			h.mu.Unlock()
		}
	}
}
func managedRoot() (string, error) {
	path, err := configPath()
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(path), "managed"), nil
}
func runHelper(ctx context.Context, root, exe string, startup, staged bool) error {
	return runLocalHost(ctx, root, exe, startup, staged, setup.SystemVault{}, openSystem, configureStartup)
}
func runLocalHost(ctx context.Context, root, exe string, startup, staged bool, vault setup.Vault, opener func(string) error, register func(string, string, bool) error) error {
	lock, err := lockSpawner(filepath.Join(root, "helper.lock"), false)
	if err != nil {
		return errors.New("local helper already running or unavailable")
	}
	defer lock.Close()
	ctx, cancel := context.WithCancel(ctx)
	h := &localHost{ctx: ctx, cancel: cancel, root: root, exe: exe, open: opener, vault: vault, register: register,
		accounts: map[string]*account{}, worker: func() *exec.Cmd { return exec.Command(exe, "local-worker") }}
	defer h.shutdown()
	if staged {
		h.staged = true
		h.gate = make(chan struct{})
		timeout := time.AfterFunc(30*time.Second, func() {
			h.mu.Lock()
			if h.staged {
				h.cancel()
			}
			h.mu.Unlock()
		})
		defer timeout.Stop()
	}
	if err = h.load(startup); err != nil {
		return err
	}
	if startup && len(h.list()) == 0 {
		return nil
	}
	desktop := newDesktop(h)
	h.window = desktop.launch
	defer desktop.close()
	return serveControl(ctx, root, h.command)
}

func callControl(root string, request localRequest, launch bool) (localResponse, error) {
	var result localResponse
	conn, err := connectControl(root)
	if err != nil && launch {
		exe, err := os.Executable()
		if err != nil {
			return result, err
		}
		exe, _, err = managedBuild().Active(root, exe)
		if err != nil {
			return result, err
		}
		cmd := exec.Command(exe, "local-helper")
		isolate(cmd)
		if err = cmd.Start(); err != nil {
			return result, err
		}
		_ = cmd.Process.Release()
		for range 100 {
			time.Sleep(50 * time.Millisecond)
			conn, err = connectControl(root)
			if err == nil {
				break
			}
		}
		if err != nil {
			return result, errors.New("the local helper could not start")
		}
	} else if err != nil {
		return result, errors.New("the local helper is not running")
	}
	defer conn.Close()
	if err = json.NewEncoder(conn).Encode(request); err != nil {
		return result, err
	}
	if err = json.NewDecoder(io.LimitReader(conn, 16<<20)).Decode(&result); err != nil {
		return result, fmt.Errorf("helper response: %w", err)
	}
	if result.Error != "" {
		return result, errors.New(result.Error)
	}
	return result, nil
}
