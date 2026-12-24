package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

// All paths here are disposable, with no OS registration or runner invocations.
func TestManagedStartupOwnership(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "startup", "example.lnk")
	put := func(v string) func(string) error {
		return func(p string) error { return os.WriteFile(p, []byte(v), 0600) }
	}
	for _, v := range []string{"first", "first", "upgrade"} {
		if err := updateStartup(file, root, true, put(v)); err != nil {
			t.Fatal(err)
		}
	}
	if err := updateStartup(file, root, true, func(string) error { return errors.New("simulated OS refusal") }); err == nil {
		t.Fatal("did not surface refusal")
	}
	if got, err := os.ReadFile(file); err != nil || string(got) != "upgrade" {
		t.Fatal("replaced previous startup file")
	}
	if err := updateStartup(file, root, false, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(file); !os.IsNotExist(err) {
		t.Fatal("owned item remains")
	}
	if err := put("someone else")(file); err != nil {
		t.Fatal(err)
	}
	for _, on := range []bool{true, false} {
		if err := updateStartup(file, root, on, put("replacement")); err == nil {
			t.Fatal("ignored foreign item")
		}
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if err := updateStartup(file, root, true, put("owned")); err != nil {
		t.Fatal(err)
	}
	if err := put("user edited")(file); err != nil {
		t.Fatal(err)
	}
	if err := updateStartup(file, root, false, nil); err == nil {
		t.Fatal("removed edited item")
	}
	if runtime.GOOS != "windows" {
		dst := filepath.Join(root, "other")
		if err := os.Rename(file, dst); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(dst, file); err != nil {
			t.Fatal(err)
		}
		if err := updateStartup(file, root, true, put("owned")); err == nil {
			t.Fatal("followed symlink")
		}
		if b, _ := os.ReadFile(dst); string(b) != "user edited" {
			t.Fatal("overwrote unrelated data")
		}
	}
}
func TestManagedStartupFormats(t *testing.T) {
	home := t.TempDir()
	exe := filepath.Join(home, "User & Team", "100% $test", "Agent Board")
	for _, platform := range []string{"darwin", "linux", "windows"} {
		path, text, err := startupEntry(platform, home, home, exe)
		if err != nil || !strings.HasPrefix(path, home) {
			t.Fatal(platform, err)
		}
		switch platform {
		case "windows":
			if !strings.HasSuffix(path, "Agent Board.lnk") || text != "" {
				t.Fatal("unexpected link")
			}
		case "darwin":
			if !strings.Contains(text, "&amp;") || !strings.Contains(text, "--startup") {
				t.Fatal("unsafe plist")
			}
		case "linux":
			if !strings.Contains(text, "100%%") || !strings.Contains(text, `\\$test`) || !strings.Contains(text, "--startup") {
				t.Fatal("unsafe desktop item")
			}
		}
		if _, _, err = startupEntry(platform, home, home, exe+"\n"); err == nil {
			t.Fatal("invalid path accepted")
		}
	}
}

func TestDesktopRequiresOriginAndOneUseTicket(t *testing.T) {
	d := newDesktop(&localHost{exe: "fixture"})
	d.addr = "127.0.0.1:12345"
	path := filepath.Join(t.TempDir(), "ticket.html")
	if err := os.WriteFile(path, []byte("one-use"), 0600); err != nil {
		t.Fatal(err)
	}
	d.tickets["test"] = launchTicket{expires: time.Now().Add(time.Minute), file: path}
	post := func(path, host, origin, session, payload string) int {
		r := httptest.NewRequest(http.MethodPost, "http://"+host+path, strings.NewReader(payload))
		r.Header.Set("Origin", origin)
		r.Header.Set("X-Board-Session", session)
		r.Header.Set("Content-Type", "application/json")
		if path == "/open" {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		w := httptest.NewRecorder()
		d.ServeHTTP(w, r)
		io.Copy(io.Discard, w.Result().Body)
		return w.Code
	}
	if post("/open", d.addr, "null", "", "ticket=test") != 200 || post("/open", d.addr, "null", "", "ticket=test") != 403 {
		t.Fatal("ticket reuse")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("consumed ticket remained on disk")
	}
	var session string
	for s := range d.sessions {
		session = s
	}
	origin := "http://" + d.addr
	const body = `{"action":"ping"}`
	if post("/local", d.addr, origin, session, body) != 200 || post("/local", d.addr, origin, "", body) != 403 ||
		post("/local", d.addr, "https://attacker.invalid", session, body) != 403 ||
		post("/local", "other.invalid", origin, session, body) != 403 {
		t.Fatal("local session binding")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if sleepWithContext(ctx, time.Minute) {
		t.Fatal("did not stop")
	}
}
func TestDesktopClearsUnredeemedWindowsOnShutdown(t *testing.T) {
	failure := errors.New("unavailable")
	host := &localHost{root: t.TempDir(), open: func(string) error { return failure }}
	d := newDesktop(host)
	d.assets = fstest.MapFS{"index.html": {Data: []byte("fixture")}}
	t.Cleanup(d.close)
	count := func(want int) {
		t.Helper()
		files, err := os.ReadDir(filepath.Join(host.root, "windows"))
		if err != nil || len(files) != want {
			t.Fatalf("launch files = %d, expected %d, error %v", len(files), want, err)
		}
	}
	if err := d.launch(); !errors.Is(err, failure) {
		t.Fatal(err)
	}
	count(0)
	host.open = func(string) error { return nil }
	for range 2 {
		if err := d.launch(); err != nil {
			t.Fatal(err)
		}
	}
	count(2)
	d.close()
	count(0)
	if err := d.launch(); err == nil {
		t.Fatal("desktop opened after shutdown")
	}
}
