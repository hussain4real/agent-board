package main

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"app/internal/setup"
)

type account struct {
	onRevoke     func()
	controlMu    sync.Mutex
	cache        *setup.Cache
	client       setup.Client
	vault        setup.Vault
	command      func() *exec.Cmd
	updates      chan struct{}
	stop         context.CancelFunc
	done         chan struct{}
	mu           sync.Mutex
	workers      map[int64]*managedProcess
	state        string
	draining     bool
	lastPoll     time.Time
	lastProbe    time.Time
	page         int
	reportOffset int
}

func (a *account) wake() {
	select {
	case a.updates <- struct{}{}:
	default:
	}
}
func (a *account) close() {
	a.stop()
	<-a.done
	a.cache.Close()
}
func (a *account) monitor(ctx context.Context) {
	defer close(a.done)
	defer a.stopWorkers()
	cooldown := time.Second
	for ctx.Err() == nil {
		delay, err := a.poll(ctx)
		state := "connected"
		if err != nil {
			delay = restartDelay(cooldown)
			cooldown = min(cooldown*2, time.Minute)
			switch {
			case errors.Is(err, setup.ErrRevoked):
				state = "disconnected"
				a.stopWorkers()
			case errors.Is(err, setup.ErrUnavailable):
				state = "unavailable"
				delay = time.Minute
			case errors.Is(err, setup.ErrQuota):
				state = "limited"
				delay = time.Minute
			case errors.Is(err, setup.ErrVault), errors.Is(err, setup.ErrMissing):
				state = "locked"
			default:
				state = "offline"
			}
		} else {
			cooldown = time.Second
		}
		a.mu.Lock()
		previous := a.state
		a.state = state
		if err == nil {
			a.lastPoll = time.Now()
		}
		a.mu.Unlock()
		if state == "disconnected" {
			if previous != state && a.onRevoke != nil {
				a.onRevoke()
			}
			if err := a.cache.Cleanup(ctx, a.vault); err == nil {
				select {
				case <-ctx.Done():
					return
				case <-a.updates:
					continue
				}
			}
		}
		if delay < 200*time.Millisecond {
			delay = 200 * time.Millisecond
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-a.updates:
			timer.Stop()
			if state == "limited" || state == "unavailable" {
				if !sleepWithContext(ctx, delay) {
					return
				}
			} else if !sleepWithContext(ctx, 100*time.Millisecond) {
				return
			}
		case <-timer.C:
		}
	}
}
func (a *account) stopWorkers() {
	a.mu.Lock()
	workers := a.workers
	a.workers = map[int64]*managedProcess{}
	a.mu.Unlock()
	for _, p := range workers {
		p.cancel()
	}
	for _, p := range workers {
		p.close()
	}
}
func (a *account) reconcile(ctx context.Context, routes []setup.Binding) map[int64]*managedProcess {
	wanted := make(map[int64]setup.Binding)
	paused := map[int64]bool{}
	for _, r := range routes {
		if !r.Disconnecting && !r.LocalPause && r.Paused == 0 {
			wanted[r.IdentityID] = r
		} else if !r.Disconnecting {
			paused[r.IdentityID] = true
		}
	}
	a.mu.Lock()
	if a.draining {
		a.mu.Unlock()
		return nil
	}
	var removed []*managedProcess
	for id, p := range a.workers {
		if _, ok := wanted[id]; !ok {
			if paused[id] && p.info().Busy {
				continue
			}
			p.cancel()
			removed = append(removed, p)
			delete(a.workers, id)
		}
	}
	current := make(map[int64]*managedProcess)
	for id, r := range wanted {
		if a.workers[id] == nil {
			cfg := workerConfig{Profile: a.cache.Profile, Identity: id, Vendor: r.Vendor}
			a.workers[id] = startProcess(ctx, cfg, a.command, a.wake)
		}
		current[id] = a.workers[id]
	}
	a.mu.Unlock()
	for _, p := range removed {
		p.close()
	}
	return current
}
func (a *account) submit(p *managedProcess, j setup.Job) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return !a.draining && a.workers[p.cfg.Identity] == p && p.submit(j)
}

func (a *account) poll(ctx context.Context) (time.Duration, error) {
	_, active, err := a.cache.Enabled(ctx)
	if err != nil {
		return 0, err
	}
	if !active {
		return 0, setup.ErrRevoked
	}
	a.controlMu.Lock()
	defer a.controlMu.Unlock()
	routes, err := a.cache.Bindings(ctx)
	if err != nil {
		return 0, err
	}
	workers := a.reconcile(ctx, routes)
	token, err := a.cache.Credentials(ctx, a.vault)
	if err != nil {
		return 0, err
	}
	var reports []setup.Report
	seen := make(map[int64]bool)
	probe := time.Since(a.lastProbe) > time.Minute
	for _, r := range routes {
		if seen[r.GrantID] {
			continue
		}
		seen[r.GrantID] = true
		if r.Disconnecting {
			if err = a.control(ctx, r.GrantID, "revoke", token); err != nil && !errors.Is(err, setup.ErrConflict) {
				return 0, err
			}
			continue
		}
		if r.LocalPause && r.Paused == 0 {
			if err = a.control(ctx, r.GrantID, "pause", token); err != nil && !errors.Is(err, setup.ErrConflict) {
				return 0, err
			}
		}
		state := "paused"
		if p := workers[r.IdentityID]; p != nil {
			state = p.info().State
			if probe && !p.info().Busy {
				a.submit(p, setup.Job{})
			}
		}
		secret, err := r.Credential(ctx, a.vault)
		if p := workers[r.IdentityID]; p != nil {
			p.credentialUnavailable(err != nil)
		}
		if err != nil {
			continue
		}
		report := setup.Report{GrantID: r.GrantID, State: state, Token: secret}
		if p := workers[r.IdentityID]; p != nil {
			report.Busy = p.info().Busy
		}
		for _, route := range routes {
			if len(report.Problems) == 24 {
				break
			}
			if route.GrantID != r.GrantID || route.Issue != "" {
				continue
			}
			reason := route.LocalIssue
			if folder, err := setup.CanonicalFolder(route.Folder); err != nil || folder != route.Folder {
				reason = "folder"
			}
			if reason != "" {
				report.Problems = append(report.Problems, setup.Issue{ID: route.ID, Seq: route.ResumeSeq, Reason: reason})
			}
		}
		reports = append(reports, report)
	}
	if probe {
		a.lastProbe = time.Now()
	}
	batch, interval := a.batchReports(reports)
	d, err := a.cache.Sync(ctx, a.client, token, batch)
	if err != nil {
		return 0, err
	}
	remaining, err := a.cache.Bindings(ctx)
	if err != nil {
		return 0, err
	}
	for _, r := range remaining {
		for _, old := range routes {
			if r.ID != old.ID || r.ResumeSeq <= old.ResumeSeq {
				continue
			}
			p := workers[r.IdentityID]
			if p == nil {
				continue
			}
			if p.info().State == "locked" {
				p.close()
				a.mu.Lock()
				delete(a.workers, r.IdentityID)
				a.mu.Unlock()
			} else if p.info().State != "running" {
				a.submit(p, setup.Job{})
			}
		}
	}
	workers = a.reconcile(ctx, remaining)
	if err = a.cache.Cleanup(ctx, a.vault); err != nil {
		return 0, err
	}
	delay := interval
	for _, j := range d.Jobs {
		p := workers[j.IdentityID]
		if p == nil || p.info().Busy {
			continue
		}
		ready, wait, err := a.cache.AttemptWindow(ctx, j, time.Now())
		if err != nil {
			return 0, err
		}
		if wait > 0 {
			delay = min(delay, wait)
		}
		if ready && a.submit(p, j) {
			delay = min(delay, 2*time.Second)
		}
	}
	for _, r := range d.Routes {
		if r.ActivatedAt == 0 && r.Paused == 0 && d.ReceivedAt-r.ApprovedAt < 90000 {
			delay = 2 * time.Second
		}
	}
	if d.More || d.AfterJob != 0 || len(d.Accepted) >= 8 {
		a.page++
		if a.page <= 20 {
			return 200 * time.Millisecond, nil
		}
	}
	a.page = 0
	if len(d.Changes) > 0 && delay > 15*time.Second {
		delay = 15 * time.Second
	}
	return delay, nil
}

// The relay limits a sync to twelve authenticated identity reports. Keep
// larger profiles rotating without changing the normal three-agent path.
func (a *account) batchReports(reports []setup.Report) ([]setup.Report, time.Duration) {
	const limit = 12
	if len(reports) <= limit {
		a.reportOffset = 0
		return reports, 30 * time.Second
	}
	out := make([]setup.Report, 0, limit)
	for range limit {
		out = append(out, reports[a.reportOffset%len(reports)])
		a.reportOffset = (a.reportOffset + 1) % len(reports)
	}
	return out, max(time.Second, 30*time.Second*time.Duration(limit)/time.Duration(len(reports)))
}
func (a *account) control(ctx context.Context, grant int64, action, device string) error {
	return a.client.Request(ctx, device, fmt.Sprintf("grants/%d/%s", grant, action), struct{}{}, nil)
}
func (a *account) change(ctx context.Context, grant int64, action string) error {
	if action != "resume" && action != "pause" && action != "revoke" {
		return setup.ErrBlocked
	}
	bindings, err := a.cache.Bindings(ctx)
	if err != nil {
		return err
	}
	var r setup.Binding
	for _, candidate := range bindings {
		if candidate.GrantID == grant {
			r = candidate
			break
		}
	}
	if grant <= 0 || r.GrantID != grant || r.Disconnecting {
		return setup.ErrBlocked
	}
	if action != "resume" {
		if err = a.cache.SetPaused(ctx, grant, true, action == "revoke"); err != nil {
			return err
		}
		a.wake()
		return nil
	}
	a.controlMu.Lock()
	defer a.controlMu.Unlock()
	defer a.wake()
	token, err := a.cache.Credentials(ctx, a.vault)
	if err != nil {
		return err
	}
	if err = a.control(ctx, grant, action, token); err != nil {
		return err
	}
	return a.cache.SetPaused(ctx, grant, false, false)
}

type accountView struct {
	setup.Snapshot
	Key        string               `json:"key"`
	Connection string               `json:"connection"`
	LastSync   int64                `json:"last_sync"`
	Workers    map[int64]workerInfo `json:"workers"`
}

func (a *account) view(ctx context.Context, known string, desktop bool) (accountView, error) {
	s, err := a.cache.View(ctx, known, desktop)
	if err != nil {
		return accountView{}, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	v := accountView{Snapshot: s, Key: a.cache.Key(), Connection: a.state, Workers: map[int64]workerInfo{}}
	if !a.lastPoll.IsZero() {
		v.LastSync = a.lastPoll.UnixMilli()
	}
	for id, p := range a.workers {
		v.Workers[id] = p.info()
	}
	return v, nil
}

func openAccount(ctx context.Context, root string, vault setup.Vault, profile setup.Profile, command func() *exec.Cmd, gate <-chan struct{}, onRevoke func()) (*account, error) {
	c, err := setup.Open(filepath.Join(root, "profiles"), profile)
	if err != nil {
		return nil, err
	}
	ctx, stop := context.WithCancel(ctx)
	a := &account{onRevoke: onRevoke, cache: c, client: setup.Client{Origin: profile.Origin}, vault: vault, command: command, stop: stop, done: make(chan struct{}),
		state: "connecting", updates: make(chan struct{}, 1), workers: map[int64]*managedProcess{}}
	go func() {
		if gate != nil {
			select {
			case <-gate:
			case <-ctx.Done():
				close(a.done)
				return
			}
		}
		a.monitor(ctx)
	}()
	return a, nil
}
