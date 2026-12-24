package setup

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testCache(t *testing.T, root, origin string, owner int64) *Cache {
	t.Helper()
	c, err := Open(root, Profile{origin, "pilot-locomart", owner, owner})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}
func snapshot(t *testing.T, c *Cache) Snapshot {
	t.Helper()
	s, err := c.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return s
}
func seedDelta(c *Cache) Delta {
	return Delta{Cursor: Cursor{Cursor: 1, Revision: 1}, Version: Version, Workspace: c.Workspace, Owner: c.Owner, Actor: c.Owner, ReceivedAt: 100,
		Reset: true, Channels: []Channel{{ID: 2, ProjectID: 1, Project: "Locomart"}}, Identities: []Identity{}, Routes: []Route{},
		Changes: []Message{{ID: 1, ProjectID: 1, ChannelID: 2, ThreadID: 3, Body: "hello"}}}
}
func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func TestDurableDraftOutboxAndCursor(t *testing.T) {
	root := t.TempDir()
	c := testCache(t, root, "https://pilot.invalid", 1)
	ctx := t.Context()
	d := seedDelta(c)
	must(t, c.apply(ctx, 0, Batch{}, d))
	draft := Draft{1, 2, 3, "please triage"}
	must(t, c.SaveDraft(ctx, draft))
	must(t, c.Close())
	c = testCache(t, root, c.Origin, 1)
	if s := snapshot(t, c); len(s.Drafts) != 1 || s.Drafts[0] != draft {
		t.Fatal(s)
	}
	op := Operation{Action: "send", ProjectID: 1, ChannelID: 2, ThreadID: 3, Body: draft.Body}
	id, err := c.Enqueue(ctx, op)
	must(t, err)
	op.ID = id
	_, err = c.Enqueue(ctx, op)
	must(t, err)
	must(t, c.Close())
	c = testCache(t, root, c.Origin, 1)
	if s := snapshot(t, c); len(s.Drafts) != 0 || len(s.Pending) != 1 || s.Pending[0].Operation != op || s.Pending[0].Status != "pending" {
		t.Fatal(s)
	}
	if s := snapshot(t, testCache(t, root, c.Origin, 2)); len(s.Pending)+len(s.Messages) != 0 {
		t.Fatal("account leak")
	}
	if s := snapshot(t, testCache(t, root, "https://other.invalid", 1)); len(s.Pending)+len(s.Messages) != 0 {
		t.Fatal("origin leak")
	}
	req, gen, err := c.prepare(ctx, nil)
	must(t, err)
	d.Reset = false
	d.Cursor.Cursor = 2
	d.Accepted = []Receipt{{id, "accepted"}}
	d.Changes = []Message{{ID: 2, ProjectID: 1, ChannelID: 999, ThreadID: 3, Body: draft.Body}}
	if c.apply(ctx, gen, req, d) == nil {
		t.Fatal("expected foreign key violation")
	}
	retry, newGen, err := c.prepare(ctx, nil)
	must(t, err)
	if newGen != gen || retry.Cursor.Cursor != 1 || len(retry.Operations) != 1 || retry.Operations[0].ID != id {
		t.Fatal("partial commit")
	}
	d.Changes[0].ChannelID = 2
	must(t, c.apply(ctx, gen, req, d))
	if err = c.apply(ctx, gen, req, d); !errors.Is(err, ErrStale) {
		t.Fatal("stale response committed", err)
	}
	if s := snapshot(t, c); len(s.Pending) != 0 || len(s.Messages) != 2 {
		t.Fatal(s)
	}
	if f, err := os.Stat(filepath.Join(root, c.Key(), "board.sqlite")); err != nil || f.Mode().Perm()&0077 != 0 && os.PathSeparator != '\\' {
		t.Fatal("database permissions")
	}
}
func TestLostResponseRevocationAndQuota(t *testing.T) {
	var c *Cache
	status := 200
	revoked := false
	deniedDevice := int64(2)
	var sent string
	count := 0
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count++
		if r.URL.Path != "/api/v1/sync" || r.Header.Get("Authorization") != "Bearer fixture" {
			t.Error("unexpected request")
		}
		var b Batch
		if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
			t.Error(err)
			return
		}
		d := seedDelta(c)
		if len(b.Operations) > 0 {
			id := b.Operations[0].ID
			if sent != "" && sent != id {
				t.Error("lost operation ID")
			}
			sent = id
			d.Accepted = []Receipt{{id, "conflict"}}
		}
		if status == 302 {
			http.Redirect(w, r, "https://other.invalid", 302)
			return
		}
		w.WriteHeader(status)
		if revoked {
			json.NewEncoder(w).Encode(map[string]any{"code": "device_revoked", "workspace": c.Workspace, "device_id": deniedDevice})
			return
		}
		if count == 2 {
			w.Write([]byte("{"))
			return
		}
		json.NewEncoder(w).Encode(d)
	}))
	defer api.Close()
	c = testCache(t, t.TempDir(), api.URL, 1)
	sync := func() error {
		_, err := c.Sync(context.Background(), Client{Origin: c.Origin}, "fixture", nil)
		return err
	}
	must(t, sync())
	_, err := c.Enqueue(t.Context(), Operation{Action: "send", ProjectID: 1, ChannelID: 2, ThreadID: 3, Body: "queued"})
	must(t, err)
	if sync() == nil {
		t.Fatal("partial response accepted")
	}
	status = 302
	if sync() == nil {
		t.Fatal("followed redirect")
	}
	status = 503
	if !errors.Is(sync(), ErrUnavailable) || len(snapshot(t, c).Pending) != 1 {
		t.Fatal("server outage was mistaken for a quota or lost work")
	}
	status = 429
	if !errors.Is(sync(), ErrQuota) || len(snapshot(t, c).Pending) != 1 {
		t.Fatal("quota")
	}
	status = 200
	must(t, sync())
	if s := snapshot(t, c); len(s.Pending) != 1 || s.Pending[0].Status != "conflict" {
		t.Fatal("silent retry")
	}
	b, _, err := c.prepare(t.Context(), nil)
	must(t, err)
	if len(b.Operations) != 0 {
		t.Fatal("conflict retried")
	}
	for _, value := range []int{401, 403} {
		status = value
		if !errors.Is(sync(), ErrOffline) || len(snapshot(t, c).Pending) != 1 {
			t.Fatal("proxy refusal erased local data")
		}
	}
	revoked = true
	status = 401
	if !errors.Is(sync(), ErrOffline) || len(snapshot(t, c).Pending) != 1 {
		t.Fatal("another device's revocation erased local data")
	}
	deniedDevice = c.DeviceID
	if !errors.Is(sync(), ErrRevoked) {
		t.Fatal("revoked")
	}
	if s := snapshot(t, c); !s.Disconnected || len(s.Channels)+len(s.Pending)+len(s.Messages) != 0 {
		t.Fatal("revoked content retained")
	}
}
func TestOrigin(t *testing.T) {
	for _, s := range []string{"http://example.org", "https://x/path", "https://user:secret@x", "file:///tmp", "https://x?next=bad", "http://localhost:1234", "https://x#secret", "https://x:0443", "https://x:", "https://x:0", "https://x:65536"} {
		if _, err := Origin(s); err == nil {
			t.Fatalf("accepted %q", s)
		}
	}
	if v, err := Origin("https://PILOT.invalid:443/"); v != "https://pilot.invalid" || err != nil {
		t.Fatal(v, err)
	}
}
func TestConcurrentWorkersOpeningExistingProfile(t *testing.T) {
	root := t.TempDir()
	c := testCache(t, root, "https://pilot.invalid", 2)
	start := make(chan struct{})
	result := make(chan error, 12)
	for range cap(result) {
		go func() {
			<-start
			worker, err := Open(root, c.Profile)
			if err == nil {
				err = worker.Close()
			}
			result <- err
		}()
	}
	close(start)
	for range cap(result) {
		if err := <-result; err != nil {
			t.Error(err)
		}
	}
}
func TestEncodedOfflineBatchesFitAndDrainInOrder(t *testing.T) {
	ctx := t.Context()
	c := testCache(t, t.TempDir(), "https://pilot.invalid", 1)
	d := seedDelta(c)
	must(t, c.apply(ctx, 0, Batch{}, d))
	base := Operation{Action: "send", ProjectID: 1, ChannelID: 2, ThreadID: 3, Body: "hello"}
	for _, mutate := range []func(*Operation){
		func(o *Operation) { o.Title = "bad\x00title" },
		func(o *Operation) { o.Body = "\uFEFF \t\uFEFF" },
		func(o *Operation) { o.Target = 1 << 53 },
		func(o *Operation) { o.Body = strings.Repeat("🌿", 8193) },
	} {
		op := base
		mutate(&op)
		if _, err := c.Enqueue(ctx, op); err == nil {
			t.Fatal("invalid input could stall sync")
		}
	}
	var ids []string
	for _, char := range []string{"<", "&", ">", "\u2028", "🌿", "\"", "\\", "🥑"} {
		op := base
		op.Body = "a" + strings.Repeat(char, 8191)
		id, err := c.Enqueue(ctx, op)
		must(t, err)
		ids = append(ids, id)
	}
	var batches int
	for len(ids) > 0 {
		req, gen, err := c.prepare(ctx, []Report{{GrantID: 1, Token: Secret(), State: "running"}})
		must(t, err)
		encoded, err := json.Marshal(req)
		must(t, err)
		if len(encoded) > 128*1024 || len(req.Operations) == 0 {
			t.Fatal("oversized or stuck sync")
		}
		d.Reset = false
		d.Accepted = nil
		for _, op := range req.Operations {
			if op.ID != ids[0] {
				t.Fatal("out of order")
			}
			d.Accepted = append(d.Accepted, Receipt{op.ID, "accepted"})
			ids = ids[1:]
		}
		must(t, c.apply(ctx, gen, req, d))
		batches++
	}
	if batches < 2 || len(snapshot(t, c).Pending) != 0 {
		t.Fatal("pending sends did not drain")
	}
}
