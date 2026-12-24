package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math/rand/v2"
	"net/url"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"app/internal/setup"
)

type workerConfig struct {
	Profile  setup.Profile
	Identity int64
	Vendor   string
}
type workerEvent struct {
	State   string `json:"state"`
	Outcome string `json:"outcome,omitempty"`
}
type workerInfo struct {
	CredentialUnavailable bool   `json:"credential_unavailable,omitempty"`
	PID                   int    `json:"pid"`
	State                 string `json:"state"`
	Busy                  bool   `json:"busy"`
	Outcome               string `json:"outcome,omitempty"`
	Restarts              int    `json:"restarts"`
}

// Older spawners hashed the configured authority, including an explicit
// HTTPS default port. Hold both names for the lifetime of the managed child.
func lockManagedSpawner(root, origin string, identity int64) (func(), error) {
	u, err := url.Parse(origin)
	if err != nil {
		return nil, err
	}
	main, err := lockSpawner(spawnerPath(root, origin, identity), false)
	if err != nil {
		return nil, err
	}
	if u.Scheme != "https" || u.Port() != "" {
		return func() { main.Close() }, nil
	}
	legacy, err := lockSpawner(legacySpawnerPath(root, origin+":443", identity), false)
	if err != nil {
		main.Close()
		return nil, err
	}
	return func() { legacy.Close(); main.Close() }, nil
}
func managedWorker(ctx context.Context, root, exe string, input io.Reader, output io.Writer) error {
	return runIdentity(ctx, root, exe, input, output, setup.SystemVault{})
}
func runIdentity(ctx context.Context, root, exe string, input io.Reader, output io.Writer, vault setup.Vault) error {
	decoder, encoder := json.NewDecoder(input), json.NewEncoder(output)
	var cfg workerConfig
	if err := decoder.Decode(&cfg); err != nil {
		return err
	}
	p := cfg.Profile
	if canonical, err := setup.Origin(p.Origin); err != nil || canonical != p.Origin || cfg.Identity <= 0 || p.DeviceID <= 0 || p.Owner <= 0 {
		return setup.ErrBlocked
	}
	acquire := func() (func(), error) { return lockManagedSpawner(filepath.Dir(root), p.Origin, cfg.Identity) }
	release, err := acquire()
	// A child can be releasing the lock after its parent was lost. Retry
	// acquisition only. No tools or credentials are opened until it succeeds.
	for backoff := 100 * time.Millisecond; err != nil && backoff <= 1600*time.Millisecond; backoff *= 2 {
		if !sleepWithContext(ctx, backoff) {
			return ctx.Err()
		}
		release, err = acquire()
	}
	if err != nil {
		return encoder.Encode(workerEvent{State: "locked"})
	}
	defer release()
	cache, err := setup.Open(filepath.Join(root, "profiles"), p)
	if err != nil {
		return err
	}
	defer cache.Close()
	bindings, err := cache.Bindings(ctx)
	if err != nil {
		return err
	}
	found := false
	for _, r := range bindings {
		if r.IdentityID == cfg.Identity && r.Vendor == cfg.Vendor && !r.Disconnecting {
			found = true
		}
	}
	if !found {
		return setup.ErrBlocked
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	jobs := make(chan setup.Job)
	go func() {
		defer cancel()
		for {
			var job setup.Job
			if decoder.Decode(&job) != nil {
				return
			}
			select {
			case jobs <- job:
			case <-ctx.Done():
				return
			}
		}
	}()
	worker := &setup.Worker{Cache: cache, Vault: vault, Client: setup.Client{Origin: p.Origin}, IdentityID: cfg.Identity}
	probe := func() string {
		prog, err := findProgram(cfg.Vendor)
		if err != nil {
			return "missing"
		}
		worker.Prepare = prepareLocal(root, exe, prog)
		if err = worker.Recover(ctx); err != nil {
			if errors.Is(err, setup.ErrVault) {
				return "unavailable"
			}
			return "waiting"
		}
		return "running"
	}
	state := probe()
	if err = encoder.Encode(workerEvent{State: state}); err != nil {
		return err
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		case job := <-jobs:
			if job.ID == 0 {
				state = probe()
				if err = encoder.Encode(workerEvent{State: state}); err != nil {
					return err
				}
				continue
			}
			if state != "running" || job.IdentityID != cfg.Identity {
				return setup.ErrBlocked
			}
			turn, stop := context.WithTimeout(ctx, 30*time.Minute)
			err = worker.Deliver(turn, job)
			stop()
			result := workerEvent{State: "running", Outcome: "replied"}
			switch {
			case errors.Is(err, setup.ErrUncertain):
				result.Outcome = "uncertain"
			case errors.Is(err, setup.ErrBlocked), errors.Is(err, setup.ErrSignedOut), errors.Is(err, setup.ErrBusy):
				result.Outcome = "check-runner"
			case errors.Is(err, setup.ErrVault):
				result.State = "unavailable"
				result.Outcome = "unlock"
			case err != nil:
				result.Outcome = "waiting"
			}
			state = result.State
			if err = encoder.Encode(result); err != nil {
				return err
			}
		}
	}
}

type managedProcess struct {
	mu      sync.Mutex
	status  workerInfo
	cfg     workerConfig
	jobs    chan setup.Job
	changed func()
	command func() *exec.Cmd
	cancel  context.CancelFunc
	done    chan struct{}
}

func startProcess(ctx context.Context, cfg workerConfig, command func() *exec.Cmd, changed func()) *managedProcess {
	ctx, cancel := context.WithCancel(ctx)
	proc := &managedProcess{cfg: cfg, jobs: make(chan setup.Job, 1), changed: changed, command: command, cancel: cancel, done: make(chan struct{}), status: workerInfo{State: "waiting"}}
	go proc.supervise(ctx)
	return proc
}
func (p *managedProcess) credentialUnavailable(unavailable bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.status.CredentialUnavailable = unavailable
}
func (p *managedProcess) info() workerInfo { p.mu.Lock(); defer p.mu.Unlock(); return p.status }
func (p *managedProcess) submit(job setup.Job) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.status.Busy || p.status.PID == 0 || (job.ID != 0 && (p.status.State != "running" || p.status.CredentialUnavailable)) {
		return false
	}
	select {
	case p.jobs <- job:
		p.status.Busy = true
		return true
	default:
		return false
	}
}
func (p *managedProcess) supervise(ctx context.Context) {
	defer close(p.done)
	delay := time.Second
	for ctx.Err() == nil {
		started := time.Now()
		p.run(ctx)
		p.mu.Lock()
		locked := p.status.State == "locked"
		if !locked {
			p.status.State = "stopped"
		}
		p.status.Busy = false
		p.status.PID = 0
		// Never transfer a queued assignment to a replacement process.
		select {
		case <-p.jobs:
		default:
		}
		p.mu.Unlock()
		p.changed()
		if ctx.Err() != nil || locked {
			return
		}
		if time.Since(started) > time.Minute {
			delay = time.Second
		}
		if !sleepWithContext(ctx, restartDelay(delay)) {
			return
		}
		delay = min(delay*2, time.Minute)
		p.mu.Lock()
		p.status.Restarts++
		p.status.State = "waiting"
		p.mu.Unlock()
	}
}
func restartDelay(d time.Duration) time.Duration {
	return min(time.Minute, d+rand.N(max(d/5, time.Millisecond)))
}

func (p *managedProcess) run(ctx context.Context) {
	cmd := p.command()
	in, err := cmd.StdinPipe()
	if err != nil {
		return
	}
	defer in.Close()
	out, err := cmd.StdoutPipe()
	if err != nil {
		return
	}
	if err = cmd.Start(); err != nil {
		return
	}
	p.mu.Lock()
	p.status.PID = cmd.Process.Pid
	p.status.Busy = true
	p.mu.Unlock()
	send := json.NewEncoder(in)
	events := make(chan workerEvent, 1)
	exited := make(chan struct{})
	child, stop := context.WithCancel(ctx)
	go func() {
		defer close(exited)
		decoder := json.NewDecoder(out)
		for {
			var event workerEvent
			if decoder.Decode(&event) != nil {
				break
			}
			select {
			case events <- event:
			case <-child.Done():
			}
		}
		_ = cmd.Wait()
	}()
	defer func() {
		stop()
		in.Close()
		select {
		case <-exited:
		case <-time.After(6 * time.Second):
			_ = cmd.Process.Kill()
			<-exited
		}
	}()
	if send.Encode(p.cfg) != nil {
		return
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-exited:
			select {
			case event := <-events:
				p.receive(event)
			default:
			}
			return
		case event := <-events:
			p.receive(event)
			if event.State == "locked" {
				return
			}
		case job := <-p.jobs:
			if send.Encode(job) != nil {
				return
			}
		}
	}
}
func (p *managedProcess) receive(e workerEvent) {
	p.mu.Lock()
	changed := p.status.State != e.State || e.Outcome != ""
	p.status.State = e.State
	if e.Outcome != "" {
		p.status.Outcome = e.Outcome
	}
	p.status.Busy = false
	p.mu.Unlock()
	if changed {
		p.changed()
	}
}
func (p *managedProcess) close() {
	p.cancel()
	<-p.done
}
