package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"app/internal/release"
	"app/internal/setup"
)

var releaseVersion, releasePublicKey, minimumSystem string

func managedBuild() release.Build {
	return release.Build{Origin: workspaceOrigin, PublicKey: releasePublicKey, Version: releaseVersion, OS: runtime.GOOS, Arch: runtime.GOARCH, Protocol: setup.Version}
}
func buildInfo() string { return fingerprint(releaseVersion) }
func fingerprint(version string) string {
	return fmt.Sprintf("%s/%s/%d/%d/%s", workspaceOrigin, version, setup.Version, setup.SchemaVersion(), setup.Challenge(releasePublicKey))
}
func checkPlatform() error {
	if releaseVersion == "" && releasePublicKey == "" {
		return nil
	}
	if !release.MeetsMinimum(platformVersion(), minimumSystem) {
		return errors.New("this Agent Board build requires a newer supported operating system")
	}
	return nil
}
func checkBuild(exe string) error {
	if _, err := fs.Stat(desktopFiles(exe), "index.html"); err != nil {
		return errors.New("missing desktop assets")
	}
	fmt.Println(buildInfo())
	return nil
}

// Holding the host mutex excludes new accounts. The account mutex serializes
// the last job submission with the decision that all workers are idle.
func (h *localHost) cancelRetirement() {
	h.retiring = false
	for _, a := range h.accounts {
		a.mu.Lock()
		a.draining = false
		a.mu.Unlock()
		a.wake()
	}
}
func (h *localHost) retire(key string) (localResponse, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if key != buildInfo() || h.pairing != nil || h.retiring || h.staged {
		return localResponse{}, setup.ErrBlocked
	}
	for _, a := range h.accounts {
		a.mu.Lock()
		for _, w := range a.workers {
			if w.info().Busy {
				a.mu.Unlock()
				h.cancelRetirement()
				return localResponse{}, errors.New("wait for current work to finish")
			}
		}
		a.draining = true
		a.mu.Unlock()
	}
	h.retiring = true
	return localResponse{Message: "draining"}, nil
}
func (h *localHost) activate(key string) error {
	h.mu.Lock()
	staged := h.staged && !h.retiring && key == buildInfo()
	h.mu.Unlock()
	if !staged {
		return setup.ErrBlocked
	}
	if err := h.startup(); err != nil {
		return err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.staged || h.ctx.Err() != nil {
		return setup.ErrBlocked
	}
	h.staged = false
	close(h.gate)
	return nil
}

func upgrade(ctx context.Context, root, exe string) error {
	change, err := lockSpawner(filepath.Join(root, "change.lock"), false)
	if err != nil {
		return errors.New("another installation change is in progress")
	}
	defer change.Close()
	build := managedBuild()
	if build.PublicKey == "" {
		return errors.New("upgrade requires a signed workspace build")
	}
	previous, version, err := build.Active(root, exe)
	if err != nil {
		return err
	}
	build.Version = version
	health, err := callControl(root, localRequest{Action: "ping"}, false)
	if err != nil || health.Message != fingerprint(version) || health.Mode != "active" {
		return errors.New("open the matching installed helper before upgrading")
	}
	client := setup.Client{Origin: workspaceOrigin}
	if _, err = client.Capabilities(ctx); err != nil {
		return err
	}
	pkg, next, err := build.Fetch(ctx, root, nil)
	if err != nil {
		return err
	}
	if !release.MeetsMinimum(platformVersion(), pkg.File.Minimum) {
		return errors.New("this computer needs a newer operating system")
	}
	check, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	info, err := exec.CommandContext(check, next, "local-check").Output()
	if err != nil || strings.TrimSpace(string(info)) != fingerprint(pkg.Version) {
		return errors.New("update requires a different storage or workspace version")
	}
	if _, err = callControl(root, localRequest{Action: "retire", Key: health.Message}, false); err != nil {
		return err
	}
	if !waitForExit(root) {
		return errors.New("previous helper still owns the computer. Update cancelled")
	}
	return switchBuild(root, previous, version, next, pkg, stageHelper)
}

func waitForExit(root string) bool {
	// A missing control socket says nothing about children still shutting down.
	for range 300 {
		lock, err := lockSpawner(filepath.Join(root, "helper.lock"), false)
		if err == nil {
			lock.Close()
			return true
		}
		time.Sleep(50 * time.Millisecond)
	}
	return false
}

func switchBuild(root, previous, version, next string, pkg release.Package, stage func(string, string, string, func(func() error) error) error) error {
	err := stage(root, next, pkg.Version, func(commit func() error) error { return pkg.Activate(root, commit) })
	if err == nil || errors.Is(err, release.ErrActivationUnknown) {
		return err
	}
	if !waitForExit(root) {
		return errors.New("could not confirm update outcome. Inspect board status before continuing")
	}
	if restore := stage(root, previous, version, func(commit func() error) error { return commit() }); restore != nil {
		return errors.Join(err, errors.New("could not restart the previous helper"), restore)
	}
	return fmt.Errorf("previous helper restored after update failed: %w", err)
}

func stageHelper(root, path, version string, commit func(func() error) error) error {
	cmd := exec.Command(path, "local-helper", "--staged")
	isolate(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	exited := make(chan struct{})
	go func() { _ = cmd.Wait(); close(exited) }()
	key := fingerprint(version)
	for range 200 {
		select {
		case <-exited:
			return errors.New("replacement failed to start")
		case <-time.After(50 * time.Millisecond):
		}
		res, err := callControl(root, localRequest{Action: "ping"}, false)
		if err != nil || res.Message != key || res.PID != cmd.Process.Pid || res.Mode != "staged" {
			continue
		}
		err = commit(func() error {
			return activateCandidate(cmd.Process.Pid, key, func(req localRequest) (localResponse, error) {
				return callControl(root, req, false)
			})
		})
		if err == nil || errors.Is(err, release.ErrActivationUnknown) {
			return err
		}
		// Only the candidate started by this process may be stopped.
		_ = cmd.Process.Kill()
		<-exited
		return err
	}
	_ = cmd.Process.Kill()
	<-exited
	return errors.New("replacement did not report ready")
}

func activateCandidate(pid int, key string, call func(localRequest) (localResponse, error)) error {
	response, err := call(localRequest{Action: "activate", Key: key})
	if err == nil || response.Error != "" {
		return err
	}
	// The helper can start polling before its acknowledgement arrives.
	// A lost response is never permission to kill a possibly active worker.
	status, err := call(localRequest{Action: "ping"})
	if err == nil && status.Message == key && status.PID == pid && status.Mode == "active" {
		return nil
	}
	return release.ErrActivationUnknown
}

func uninstall(ctx context.Context, root, exe string, vault setup.Vault, register func(string, string, bool) error) error {
	change, err := lockSpawner(filepath.Join(root, "change.lock"), false)
	if err != nil {
		return err
	}
	defer change.Close()
	lock, err := lockSpawner(filepath.Join(root, "helper.lock"), false)
	if err != nil {
		return errors.New("quit the helper before uninstalling")
	}
	defer lock.Close()
	if err = setup.RemoveInactive(ctx, root, vault); err != nil {
		return err
	}
	if err = register(exe, root, false); err != nil {
		return err
	}
	return managedBuild().Remove(root)
}
