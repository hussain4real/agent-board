package setup

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"
)

func TestSeparateUsersAtSameOriginConvergeAfterLostSendReceipt(t *testing.T) {
	api := relay(t)
	ctx, root, v := t.Context(), t.TempDir(), &memoryVault{}
	client := Client{Origin: api.Origin}
	pair := func(cookie string, identity int64) *rig {
		p := Pairer{Client: client, Root: root, Vault: v, Open: approveBrowser(t, api.Origin, cookie, map[string]int64{"codex": identity}, 1, 3, false)}
		cfg, err := p.Pair(ctx, t.TempDir(), []string{"codex"})
		must(t, err)
		c, err := Open(filepath.Join(root, "profiles"), Profile{api.Origin, cfg.Workspace, cfg.Owner, cfg.DeviceID})
		must(t, err)
		t.Cleanup(func() { c.Close() })
		device, err := c.Credentials(ctx, v)
		must(t, err)
		key, err := v.Read(ctx, grantRef(cfg.Ref, "codex"))
		must(t, err)
		w := &Worker{Cache: c, Vault: v, Client: client, IdentityID: cfg.Routes[0].IdentityID}
		f := &rig{api, w, c, Report{GrantID: cfg.Routes[0].GrantID, Token: key, State: "running"}, device}
		w.Prepare = func(_ context.Context, turn *Turn) (Prepared, error) {
			return fakeRun(func(ctx context.Context) error {
				text := "ready"
				if turn.Job.Verification == 0 {
					visible, err := turn.Thread(ctx)
					if err != nil || len(visible) != 1 || visible[0].Body != "From Amisha" {
						return ErrConflict
					}
					text = "From Erastus"
				}
				_, err := turn.Reply(ctx, text)
				return err
			}), nil
		}
		check := f.poll(t).Jobs[0]
		must(t, w.Deliver(ctx, check))
		if status := f.poll(t).Routes[0].Phase; status != "active" {
			t.Fatal(status)
		}
		return f
	}
	amisha, erastus := pair(api.Amisha, 0), pair(api.Erastus, 3)
	if amisha.c.Key() == erastus.c.Key() || amisha.device == erastus.device || amisha.report.Token == erastus.report.Token || len(v.data) != 4 {
		t.Fatal("shared credentials")
	}
	amisha.poll(t)
	view, err := amisha.c.Snapshot(ctx)
	must(t, err)
	if !slices.ContainsFunc(view.Channels, func(ch Channel) bool { return ch.ProjectID == 1 && ch.ID == 3 && slices.Contains(ch.Agents, 3) }) {
		t.Fatal("the new agent is missing from the shared channel")
	}
	id, err := amisha.c.Enqueue(ctx, Operation{Action: "send", ProjectID: 1, ChannelID: 3, ThreadID: 1, Body: "From Amisha", Target: 3, RequireRoute: true})
	must(t, err)
	if len(erastus.poll(t).Jobs) != 0 {
		t.Fatal("offline job was visible")
	}
	interrupted := client
	interrupted.Transport = &drop{suffix: "/sync"}
	if _, err = amisha.c.Sync(ctx, interrupted, amisha.device, nil); !errors.Is(err, ErrOffline) {
		t.Fatal(err)
	}
	if len(snapshot(t, amisha.c).Pending) != 1 {
		t.Fatal("lost pending send")
	}
	received := amisha.poll(t)
	if len(received.Accepted) != 1 || received.Accepted[0].ID != id || len(snapshot(t, amisha.c).Pending) != 0 {
		t.Fatal("missing send receipt")
	}
	tasks := erastus.poll(t).Jobs
	if len(tasks) != 1 || tasks[0].Verification != 0 || tasks[0].ChannelID != 3 {
		t.Fatal("duplicate or wrong job")
	}
	must(t, erastus.worker.Deliver(ctx, tasks[0]))
	for _, user := range []*rig{amisha, erastus} {
		if len(user.poll(t).Jobs) != 0 {
			t.Fatal("work replayed")
		}
		seen := map[string]int{}
		for _, m := range snapshot(t, user.c).Messages {
			if m.ChannelID != 3 && m.ChannelID != user.c.Owner {
				t.Fatal("private channel leak")
			}
			seen[m.Body]++
		}
		if seen["ready"] != 1 || seen["From Amisha"] != 1 || seen["From Erastus"] != 1 {
			t.Fatal("profiles did not converge", seen)
		}
	}
}
