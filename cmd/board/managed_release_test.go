package main

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"app/internal/release"
	"app/internal/setup"
)

func TestManagedStagedHostAndRetirement(t *testing.T) {
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	problem := errors.New("sign-in item unavailable")
	h := &localHost{ctx: ctx, cancel: stop, gate: make(chan struct{}), staged: true, register: func(string, string, bool) error { return problem }}
	if _, err := h.do(ctx, localRequest{Action: "desktop"}); err == nil {
		t.Fatal("candidate accepted input")
	}
	if err := h.activate("wrong"); err == nil {
		t.Fatal("activated unrelated build")
	}
	if err := h.activate(buildInfo()); err == nil {
		t.Fatal("activation ignored startup error")
	}
	select {
	case <-h.gate:
		t.Fatal("workers started before confirmation")
	default:
	}
	h.register = func(string, string, bool) error { return nil }
	if err := h.activate(buildInfo()); err != nil {
		t.Fatal(err)
	}
	select {
	case <-h.gate:
	default:
		t.Fatal("activation did not start workers")
	}
	h.accounts = map[string]*account{"test": {command: func() *exec.Cmd { t.Fatal("unexpected launch"); return nil }, workers: map[int64]*managedProcess{1: {status: workerInfo{Busy: true}}}}}
	if _, err := h.retire(buildInfo()); err == nil {
		t.Fatal("busy worker interrupted")
	}
	a := h.accounts["test"]
	worker := a.workers[1]
	worker.cfg.Identity = 1
	worker.jobs = make(chan setup.Job, 1)
	worker.status = workerInfo{PID: 42, State: "running"}
	if a.draining {
		t.Fatal("failed retirement stopped new work")
	}
	if _, err := h.retire(buildInfo()); err != nil {
		t.Fatal(err)
	}
	if a.submit(worker, setup.Job{ID: 1}) {
		t.Fatal("work admitted after retirement")
	}
	if _, err := h.do(ctx, localRequest{Action: "setup"}); err == nil {
		t.Fatal("retiring helper took new work")
	}
}

func TestManagedSwitchRestoresPreviousHelper(t *testing.T) {
	root := t.TempDir()
	calls := []string{}
	err := switchBuild(root, "previous", "1.0.0", "next", release.Package{}, func(_, exe, _ string, _ func(func() error) error) error {
		calls = append(calls, exe)
		if exe == "next" {
			return errors.New("start failed")
		}
		return nil
	})
	if err == nil || !strings.Contains(err.Error(), "restored") || strings.Join(calls, ",") != "next,previous" {
		t.Fatal(err, calls)
	}
	lock, err := lockSpawner(filepath.Join(root, "helper.lock"), false)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err = uninstall(t.Context(), root, "", nil, func(string, string, bool) error { t.Fatal("changed startup before exit"); return nil }); err == nil {
		t.Fatal("removed running helper")
	}
}
func TestManagedLostActivationReceipt(t *testing.T) {
	lost := errors.New("response lost")
	for _, tc := range []struct {
		status   localResponse
		expected error
	}{
		{localResponse{Message: "v1", PID: 1, Mode: "active"}, nil},
		{localResponse{Message: "v2", PID: 1, Mode: "active"}, release.ErrActivationUnknown},
		{localResponse{Message: "v1", PID: 2, Mode: "active"}, release.ErrActivationUnknown},
		{localResponse{Message: "v1", PID: 1, Mode: "staged"}, release.ErrActivationUnknown},
		{localResponse{}, release.ErrActivationUnknown},
	} {
		activations := 0
		err := activateCandidate(1, "v1", func(req localRequest) (localResponse, error) {
			if req.Action == "activate" {
				activations++
				return localResponse{}, lost
			}
			return tc.status, nil
		})
		if activations != 1 || !errors.Is(err, tc.expected) {
			t.Fatal(activations, err)
		}
	}
	calls := 0
	err := switchBuild(t.TempDir(), "previous", "0.0.1", "next", release.Package{}, func(_, _, _ string, _ func(func() error) error) error {
		calls++
		return release.ErrActivationUnknown
	})
	if !errors.Is(err, release.ErrActivationUnknown) || calls != 1 {
		t.Fatal("restarted previous helper without a confirmed exit")
	}
}
