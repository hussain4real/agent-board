package setup

import (
	"context"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type fakeRun func(context.Context) error

func (r fakeRun) Run(ctx context.Context) error { return r(ctx) }
func (fakeRun) Close()                          {}

type rig struct {
	api    testRelay
	worker *Worker
	c      *Cache
	report Report
	device string
}

func workerRig(t *testing.T) *rig {
	t.Helper()
	api := relay(t)
	ctx, root, folder := t.Context(), t.TempDir(), t.TempDir()
	v := &memoryVault{}
	p := Pairer{Client: Client{Origin: api.Origin}, Root: root, Vault: v,
		Open: approveBrowser(t, api.Origin, api.Erastus, map[string]int64{"codex": 3}, 1, 3, false)}
	config, err := p.Pair(ctx, folder, []string{"codex"})
	must(t, err)
	c, err := Open(filepath.Join(root, "profiles"), Profile{api.Origin, config.Workspace, config.Owner, config.DeviceID})
	must(t, err)
	t.Cleanup(func() { c.Close() })
	device, err := c.Credentials(ctx, v)
	must(t, err)
	key, err := v.Read(ctx, grantRef(config.Ref, "codex"))
	must(t, err)
	return &rig{api, &Worker{Cache: c, Vault: v, Client: p.Client, IdentityID: 3}, c, Report{GrantID: config.Routes[0].GrantID, Token: key, State: "running"}, device}
}
func (f *rig) poll(t *testing.T) Delta {
	t.Helper()
	d, err := f.c.Sync(t.Context(), f.worker.Client, f.device, []Report{f.report})
	must(t, err)
	return d
}

type drop struct {
	suffix   string
	lost     atomic.Bool
	renewals atomic.Int32
}

func (d *drop) RoundTrip(r *http.Request) (*http.Response, error) {
	res, err := http.DefaultTransport.RoundTrip(r)
	if strings.HasSuffix(r.URL.Path, "/renew") {
		d.renewals.Add(1)
	}
	if res != nil && strings.HasSuffix(r.URL.Path, d.suffix) && d.lost.CompareAndSwap(false, true) {
		res.Body.Close()
		return nil, io.ErrUnexpectedEOF
	}
	return res, err
}
func TestWorkerWelcomeAndFollowUp(t *testing.T) {
	f := workerRig(t)
	w, ctx := f.worker, t.Context()
	calls := atomic.Int32{}
	transport := &drop{suffix: "/unused"}
	w.Client.Transport = transport
	w.RenewInterval = 3 * time.Millisecond
	w.Prepare = func(ctx context.Context, turn *Turn) (Prepared, error) {
		time.Sleep(25 * time.Millisecond)
		return fakeRun(func(ctx context.Context) error {
			calls.Add(1)
			thread, err := turn.Thread(ctx)
			if err != nil || len(thread) == 0 {
				return ErrConflict
			}
			if turn.Job.Verification != 0 && len(thread) != 1 {
				return ErrConflict
			}
			_, err = turn.Reply(ctx, "Here is my answer.")
			return err
		}), nil
	}
	job := f.poll(t).Jobs[0]
	wrong := job
	wrong.ChannelID = 4
	if !errors.Is(w.Deliver(ctx, wrong), ErrBlocked) {
		t.Fatal("unapproved channel reached claim")
	}
	result := make(chan error, 2)
	for range 2 {
		go func() { result <- w.Deliver(ctx, job) }()
	}
	a, b := <-result, <-result
	if (a == nil) == (b == nil) || calls.Load() != 1 || transport.renewals.Load() == 0 {
		t.Fatal(a, b, calls.Load(), transport.renewals.Load())
	}
	if d := f.poll(t); len(d.Jobs) > 0 || d.Routes[0].Phase != "active" {
		t.Fatal("did not activate")
	}
	op := Operation{ID: Secret(), Action: "send", ThreadID: 1, ProjectID: 1, ChannelID: 3, Body: "A follow-up", Target: 3}
	browser(t, f.api.Amisha, f.api.Origin+"/api/v1/sync", Batch{Operations: []Operation{op}}, nil, 200)
	ordinary := f.poll(t).Jobs[0]
	if ordinary.Verification != 0 || ordinary.ThreadID != 1 {
		t.Fatal(ordinary)
	}
	must(t, w.Deliver(ctx, ordinary))
	if len(f.poll(t).Jobs) != 0 || calls.Load() != 2 {
		t.Fatal("follow-up duplicated")
	}
}
func TestCrashAfterDispatchDoesNotReplay(t *testing.T) {
	for _, stage := range []string{"/dispatch", "/reply", "no-reply"} {
		t.Run(stage, func(t *testing.T) {
			f := workerRig(t)
			w, ctx := f.worker, t.Context()
			tr := &drop{suffix: stage}
			w.Client.Transport = tr
			launches := 0
			w.Prepare = func(_ context.Context, turn *Turn) (Prepared, error) {
				return fakeRun(func(ctx context.Context) error {
					launches++
					if stage == "no-reply" {
						return nil
					}
					_, err := turn.Reply(ctx, "Only once.")
					return err
				}), nil
			}
			j := f.poll(t).Jobs[0]
			if err := w.Deliver(ctx, j); !errors.Is(err, ErrUncertain) {
				t.Fatal(err)
			}
			if stage == "/dispatch" && launches != 0 {
				t.Fatal("handed off after lost dispatch response")
			}
			restarted := *w
			must(t, restarted.Recover(ctx))
			d := f.poll(t)
			if len(d.Jobs) > 0 || restarted.Deliver(ctx, j) == nil || launches > 1 {
				t.Fatal("uncertain replay")
			}
			if stage == "/reply" {
				if d.Routes[0].Phase != "active" || launches != 1 {
					t.Fatal("lost saved reply")
				}
			} else if d.Routes[0].Phase != "uncertain" {
				t.Fatal("false readiness")
			}
		})
	}
}
func TestBackoffAndResumeOnlyBeforeDispatch(t *testing.T) {
	f := workerRig(t)
	w, ctx := f.worker, t.Context()
	j := f.poll(t).Jobs[0]
	w.Prepare = func(context.Context, *Turn) (Prepared, error) { return nil, ErrOffline }
	for attempt := 1; attempt <= 5; attempt++ {
		err := w.Deliver(ctx, j)
		if !errors.Is(err, ErrOffline) {
			t.Fatal(attempt, err)
		}
		var updated int64
		must(t, f.c.db.QueryRow("SELECT updated_at FROM attempts WHERE job_id=?", j.ID).Scan(&updated))
		before := time.UnixMilli(updated)
		can, delay, err := f.c.AttemptWindow(ctx, j, before)
		must(t, err)
		if can || (attempt < 5 && delay != time.Second<<attempt) {
			t.Fatal("backoff did not persist", attempt, delay)
		}
		can, _, err = f.c.AttemptWindow(ctx, j, before.Add(time.Hour))
		must(t, err)
		if can != (attempt < 5) {
			t.Fatal("retry limit", attempt)
		}
		_, err = f.c.db.Exec("UPDATE attempts SET updated_at=0 WHERE job_id=?", j.ID)
		must(t, err)
	}
	if !errors.Is(w.Deliver(ctx, j), ErrBlocked) {
		t.Fatal("retry limit bypassed")
	}
	resume := func() {
		browser(t, f.api.Erastus, f.api.Origin+"/api/v1/grants/1/resume", map[string]any{}, nil, 200)
		f.poll(t)
	}
	resume()
	calls := 0
	w.Prepare = func(context.Context, *Turn) (Prepared, error) {
		return fakeRun(func(context.Context) error { calls++; return context.DeadlineExceeded }), nil
	}
	if !errors.Is(w.Deliver(ctx, j), ErrUncertain) {
		t.Fatal("missing uncertain delivery")
	}
	resume()
	can, delay, err := f.c.AttemptWindow(ctx, j, time.Now().Add(time.Hour))
	must(t, err)
	if can || delay != 0 || w.Deliver(ctx, j) == nil || calls != 1 {
		t.Fatal("unsafe resume after dispatch")
	}
}

func TestRevocationCleanupRetriesLockedVault(t *testing.T) {
	f := workerRig(t)
	ctx := t.Context()
	v := f.worker.Vault.(*memoryVault)
	f.poll(t)
	browser(t, f.api.Erastus, f.api.Origin+"/api/v1/grants/1/revoke", map[string]any{}, nil, 200)
	if _, err := f.c.Sync(ctx, f.worker.Client, f.device, nil); !errors.Is(err, ErrRevoked) {
		t.Fatal(err)
	}
	v.locked = true
	if err := f.c.Cleanup(ctx, v); !errors.Is(err, ErrVault) {
		t.Fatal(err)
	}
	v.locked = false
	must(t, f.c.Cleanup(ctx, v))
	must(t, f.c.Cleanup(ctx, v))
	if len(v.data) != 0 || !snapshot(t, f.c).Disconnected {
		t.Fatal("revoked credential retained")
	}
}

type refuseReply struct{ calls atomic.Int32 }

func (d *refuseReply) RoundTrip(req *http.Request) (*http.Response, error) {
	if strings.HasSuffix(req.URL.Path, "/reply") {
		d.calls.Add(1)
		return &http.Response{StatusCode: 409, Body: http.NoBody, Header: make(http.Header)}, nil
	}
	return http.DefaultTransport.RoundTrip(req)
}

func TestConflictingSavedReplyIsQuarantinedWithoutBlockingWorker(t *testing.T) {
	f := workerRig(t)
	w, ctx := f.worker, t.Context()
	transport := &refuseReply{}
	w.Client.Transport = transport
	runs := 0
	w.Prepare = func(ctx context.Context, turn *Turn) (Prepared, error) {
		return fakeRun(func(ctx context.Context) error {
			runs++
			_, err := turn.Reply(ctx, "Saved reply")
			return err
		}), nil
	}
	job := f.poll(t).Jobs[0]
	if !errors.Is(w.Deliver(ctx, job), ErrUncertain) {
		t.Fatal("reply conflict reported as success")
	}
	must(t, w.Recover(ctx))
	must(t, w.Recover(ctx))
	if runs != 1 || transport.calls.Load() != 2 || snapshot(t, f.c).ReplyConflicts != 1 {
		t.Fatal("unexpected retry or lost reply")
	}
	ready, _, err := f.c.AttemptWindow(ctx, job, time.Now().Add(24*time.Hour))
	must(t, err)
	if ready {
		t.Fatal("quarantined job eligible to rerun")
	}
	var reply string
	must(t, f.c.db.QueryRow("SELECT reply FROM attempts WHERE job_id=?", job.ID).Scan(&reply))
	if reply != "Saved reply" {
		t.Fatal("original reply lost")
	}
}
