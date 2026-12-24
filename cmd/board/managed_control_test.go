//go:build unix || windows

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"app/internal/setup"
)

func TestManagedControlRoundTrip(t *testing.T) {
	root := filepath.Join(t.TempDir(), strings.Repeat("long folder ", 7)+"profile")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- serveControl(ctx, root, func(c io.ReadWriteCloser) {
			defer c.Close()
			var query string
			if json.NewDecoder(c).Decode(&query) == nil {
				_ = json.NewEncoder(c).Encode(query)
			}
		})
	}()
	for range 5 {
		var c io.ReadWriteCloser
		for c == nil {
			select {
			case err := <-done:
				t.Fatalf("control stopped early: %v", err)
			case <-ctx.Done():
				t.Fatal("control timed out")
			default:
			}
			var err error
			c, err = connectControl(root)
			if err != nil {
				c = nil
				time.Sleep(time.Millisecond * 5)
			}
		}
		if err := json.NewEncoder(c).Encode("status"); err != nil {
			c.Close()
			t.Fatal(err)
		}
		var reply string
		err := json.NewDecoder(c).Decode(&reply)
		c.Close()
		if err != nil || reply != "status" {
			t.Fatal("no response", err)
		}
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("control did not shut down")
	}
}

func TestManagedLegacyWorkerExclusion(t *testing.T) {
	root := t.TempDir()
	path := spawnerPath(root, "https://PILOT.invalid:443/", 3)
	lock, err := lockSpawner(path, false)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	different, err := lockSpawner(spawnerPath(root, "https://pilot.invalid", 4), false)
	if err != nil {
		t.Fatal("unrelated identity blocked", err)
	}
	different.Close()
	var in, out bytes.Buffer
	cfg := workerConfig{Profile: setup.Profile{Origin: "https://pilot.invalid", Workspace: "pilot-locomart", Owner: 1, DeviceID: 1}, Vendor: "codex", Identity: 3}
	if err = json.NewEncoder(&in).Encode(cfg); err != nil {
		t.Fatal(err)
	}
	if err = runIdentity(t.Context(), filepath.Join(root, "managed"), "unused", &in, &out, nil); err != nil {
		t.Fatal(err)
	}
	var event workerEvent
	if json.NewDecoder(&out).Decode(&event) != nil || event.State != "locked" {
		t.Fatal("legacy worker was not respected")
	}
	if _, err = os.Stat(filepath.Join(root, "managed")); !os.IsNotExist(err) {
		t.Fatal("opened the profile during a lock conflict")
	}
	lock.Close()
	available, err := lockSpawner(spawnerPath(root, cfg.Profile.Origin, cfg.Identity), false)
	if err != nil {
		t.Fatal("stale lock", err)
	}
	available.Close()
}

func TestManagedSessionLockSerializesWriters(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shared sessions")
	var active, writes atomic.Int32
	var group sync.WaitGroup
	for range 10 {
		group.Go(func() {
			err := withFileLock(path, func() error {
				if active.Add(1) != 1 {
					t.Error("concurrent session writers")
				}
				defer active.Add(-1)
				time.Sleep(2 * time.Millisecond)
				writes.Add(1)
				return nil
			})
			if err != nil {
				t.Error(err)
			}
		})
	}
	group.Wait()
	if writes.Load() != 10 {
		t.Fatal("lost session update")
	}
}
func TestManagedReportRotation(t *testing.T) {
	var a account
	for _, n := range []int{25, 3, 14, 12, 1, 0} {
		reports := make([]setup.Report, n)
		for i := range reports {
			reports[i].GrantID = int64(i + 1)
		}
		seen := map[int64]bool{}
		for range (n+11)/12 + 1 {
			batch, delay := a.batchReports(reports)
			if len(batch) != min(n, 12) || delay <= 0 || delay > 30*time.Second {
				t.Fatalf("%d reports, delay %v", n, delay)
			}
			current := map[int64]bool{}
			for _, r := range batch {
				if current[r.GrantID] {
					t.Fatal("duplicate identity in a sync")
				}
				current[r.GrantID] = true
				seen[r.GrantID] = true
			}
		}
		if len(seen) != n {
			t.Fatal("missing worker report")
		}
	}
}
func TestManagedExplicitPortExcludesOlderManualSpawners(t *testing.T) {
	root := t.TempDir()
	origin := "https://pilot.invalid"
	normal := legacySpawnerPath(root, origin, 2)
	older := legacySpawnerPath(root, origin+":443", 2)
	active, err := lockSpawner(older, false)
	if err != nil {
		t.Fatal(err)
	}
	if release, err := lockManagedSpawner(root, origin, 2); err == nil {
		release()
		t.Fatal("managed worker ignored an existing explicit-port lock")
	}
	active.Close()
	release, err := lockManagedSpawner(root, origin, 2)
	if err != nil {
		t.Fatal("a partial acquisition left the canonical lock held", err)
	}
	for _, path := range []string{normal, older} {
		if other, err := lockSpawner(path, false); err == nil {
			other.Close()
			t.Fatal("manual worker could start over an existing managed worker")
		}
	}
	release()
	for _, path := range []string{normal, older} {
		other, err := lockSpawner(path, false)
		if err != nil {
			t.Fatal("child retained its lock", err)
		}
		other.Close()
	}
}
