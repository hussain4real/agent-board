package setup

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

type memoryVault struct {
	mu     sync.Mutex
	data   map[string]string
	locked bool
}

func (v *memoryVault) Read(_ context.Context, key string) (string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.locked {
		return "", ErrVault
	}
	if value, ok := v.data[key]; ok {
		return value, nil
	}
	return "", ErrMissing
}
func (v *memoryVault) Store(_ context.Context, key, value string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.locked {
		return ErrVault
	}
	if v.data == nil {
		v.data = make(map[string]string)
	}
	v.data[key] = value
	return nil
}
func (v *memoryVault) Remove(_ context.Context, key string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.locked {
		return ErrVault
	}
	delete(v.data, key)
	return nil
}

type testRelay struct {
	Origin  string
	Amisha  string
	Erastus string
}

func relay(t *testing.T) testRelay {
	t.Helper()
	if os.Getenv("BOARD_TEST_RELAY") != "1" {
		t.Skip("run npm run test:helper with Node 22.18+")
	}
	script, mode := "relay/test/server.ts", "--test-parent"
	if os.Getenv("BOARD_TEST_WORKERD") == "1" {
		script, mode = "relay/test/sandbox.mjs", "--workerd-parent"
	}
	cmd := exec.Command("node", script, mode)
	cmd.Dir = "../.."
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "SYSTEMROOT=" + os.Getenv("SYSTEMROOT")}
	if mode == "--workerd-parent" {
		cmd.Env = append(cmd.Env, "NODE_PATH="+os.Getenv("NODE_PATH"))
	}
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	must(t, err)
	out, err := cmd.StdoutPipe()
	must(t, err)
	must(t, cmd.Start())
	t.Cleanup(func() { in.Close(); cmd.Wait() })
	var r testRelay
	line, err := bufio.NewReader(out).ReadBytes('\n')
	must(t, err)
	must(t, json.Unmarshal(line, &r))
	return r
}
func browser(t *testing.T, cookie, endpoint string, input, output any, status int) {
	t.Helper()
	var body io.Reader
	method := "GET"
	if input != nil {
		method = "POST"
		data, err := json.Marshal(input)
		must(t, err)
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(t.Context(), method, endpoint, body)
	must(t, err)
	req.Header.Set("Cookie", "__Host-board="+cookie)
	req.Header.Set("Origin", req.URL.Scheme+"://"+req.URL.Host)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	must(t, err)
	defer resp.Body.Close()
	if resp.StatusCode != status {
		t.Fatalf("browser HTTP %d, want %d", resp.StatusCode, status)
	}
	if output != nil {
		must(t, json.NewDecoder(resp.Body).Decode(output))
	}
}
func approveBrowser(t *testing.T, origin, cookie string, agents map[string]int64, project, channel int64, deny bool) func(string, string) error {
	t.Helper()
	return func(endpoint, match string) error {
		api := strings.Replace(endpoint, "/setup/", "/api/v1/setup-sessions/", 1)
		var view struct {
			Match string
			Phase string
		}
		browser(t, cookie, api, nil, &view, 200)
		if view.Phase != "review" || view.Match != match {
			t.Fatal("unexpected device")
		}
		var picks []map[string]any
		for vendor, id := range agents {
			picks = append(picks, map[string]any{"vendor": vendor, "identity_id": id})
		}
		input := map[string]any{"consent": true, "match": match, "startup": true, "agents": picks, "project_id": project, "channels": []int64{channel}, "deny": deny}
		var cb struct {
			Owner       int64
			Port        int
			State, Code string
		}
		browser(t, cookie, api+"/approval", input, &cb, 200)
		address := fmt.Sprintf("http://127.0.0.1:%d/agent-board/callback", cb.Port)
		callback := func(source, state string) int {
			data := url.Values{"owner": {fmt.Sprint(cb.Owner)}, "code": {cb.Code}, "state": {state}}
			req, err := http.NewRequestWithContext(t.Context(), "POST", address, strings.NewReader(data.Encode()))
			must(t, err)
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.Header.Set("Origin", source)
			client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
			res, err := client.Do(req)
			must(t, err)
			defer res.Body.Close()
			return res.StatusCode
		}
		if callback("https://other.invalid", cb.State) != 403 || callback(origin, Secret()) != 403 || callback(origin, cb.State) != 303 {
			t.Fatal("callback binding")
		}
		return nil
	}
}

type loseConfirmation struct{ once bool }

func (l *loseConfirmation) RoundTrip(r *http.Request) (*http.Response, error) {
	res, err := http.DefaultTransport.RoundTrip(r)
	if res != nil && !l.once && strings.HasSuffix(r.URL.Path, "/setup-confirmations") {
		res.Body.Close()
		l.once = true
		return nil, io.ErrUnexpectedEOF
	}
	return res, err
}
func TestSetupBrowserToVault(t *testing.T) {
	api := relay(t)
	ctx, root, folder := t.Context(), t.TempDir(), t.TempDir()
	v := &memoryVault{}
	p := Pairer{Client: Client{Origin: api.Origin, Transport: &loseConfirmation{}}, Root: root, Vault: v}
	p.Open = approveBrowser(t, api.Origin, api.Erastus, nil, 1, 3, true)
	if _, err := p.Pair(ctx, folder, Vendors); !errors.Is(err, ErrDenied) || len(v.data) != 0 {
		t.Fatal("denied setup was not inert", err)
	}
	p.Open = approveBrowser(t, api.Origin, api.Erastus, map[string]int64{"codex": 3, "claude-code": 4}, 1, 3, false)
	if _, err := p.Pair(ctx, folder, Vendors); !errors.Is(err, ErrInterrupted) {
		t.Fatal("expected interrupted confirmation", err)
	}
	config, err := p.Resume(ctx)
	must(t, err)
	if len(config.Routes) != 2 || !config.Startup || len(v.data) != 3 {
		t.Fatal("incorrect confirmed configuration")
	}
	cache, err := Open(filepath.Join(root, "profiles"), Profile{api.Origin, config.Workspace, config.Owner, config.DeviceID})
	must(t, err)
	defer cache.Close()
	if len(snapshot(t, cache).Routes) != 2 {
		t.Fatal("missing routes")
	}
	var reports []Report
	for _, r := range config.Routes {
		key, err := v.Read(ctx, grantRef(config.Ref, r.Vendor))
		must(t, err)
		reports = append(reports, Report{GrantID: r.GrantID, Token: key, State: "running"})
	}
	key, err := cache.Credentials(ctx, v)
	must(t, err)
	d, err := cache.Sync(ctx, p.Client, key, reports)
	must(t, err)
	if len(d.Jobs) != 2 {
		t.Fatal("expected independent checks")
	}
	d, err = cache.Sync(ctx, p.Client, key, reports)
	must(t, err)
	if len(d.Jobs) != 2 || len(d.Changes) != 0 {
		t.Fatal("reconnect duplicated checks")
	}
	must(t, filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		for _, value := range v.data {
			if bytes.Contains(data, []byte(value)) {
				t.Fatal("credential on disk")
			}
		}
		return err
	}))
	v.locked = true
	if _, err = p.Pair(ctx, folder, Vendors); !errors.Is(err, ErrVault) {
		t.Fatal("vault failed open")
	}
}
func TestProjectDiscovery(t *testing.T) {
	for raw, expected := range map[string]string{
		"https://name:secret@github.com/Acme/Locomart.git?token=hidden": "acme/locomart",
		"git@github.com:Acme/locomart.git":                              "acme/locomart",
		"ssh://git@github.com/Acme/locomart.git":                        "acme/locomart",
		"https://github.com.other.invalid/acme/repo":                    "",
		"git@github.com:Acme/locomart/secret":                           "",
		"/Users/local/folder":                                           "",
	} {
		if Repository(raw) != expected {
			t.Error("repository extraction mismatch")
		}
	}
}
func TestAddProjectRetainsCredentialAndRunningClaim(t *testing.T) {
	f := relay(t)
	first, second := t.TempDir(), t.TempDir()
	ctx, root, v := t.Context(), t.TempDir(), &memoryVault{}
	p := Pairer{Client: Client{Origin: f.Origin}, Root: root, Vault: v}
	connect := func(project, channel int64, folder string) (Installation, error) {
		p.Open = approveBrowser(t, f.Origin, f.Erastus, map[string]int64{"codex": 3}, project, channel, false)
		return p.Pair(ctx, folder, []string{"codex"})
	}
	start, err := connect(1, 3, first)
	must(t, err)
	profile := Profile{f.Origin, start.Workspace, start.Owner, start.DeviceID}
	c, err := Open(filepath.Join(root, "profiles"), profile)
	must(t, err)
	defer c.Close()
	token, err := v.Read(ctx, grantRef(start.Ref, "codex"))
	must(t, err)
	device, err := c.Credentials(ctx, v)
	must(t, err)
	poll := func() Delta {
		d, err := c.Sync(ctx, p.Client, device, []Report{{GrantID: start.Routes[0].GrantID, State: "running", Token: token}})
		must(t, err)
		return d
	}
	d := poll()
	if len(d.Jobs) != 1 {
		t.Fatal("expected a single check")
	}
	job := d.Jobs[0]
	attempt := Attempt{Job: job, Key: Secret()}
	act := func(name string) {
		var state Result
		must(t, p.Client.Request(ctx, token, fmt.Sprintf("jobs/%d/%s", job.ID, name), attempt, &state))
	}
	act("claim")
	act("dispatch")
	extra, err := connect(2, 5, second)
	must(t, err)
	if extra.DeviceID != start.DeviceID || extra.Routes[0].GrantID != start.Routes[0].GrantID || extra.Routes[0].ID == job.RouteID {
		t.Fatal("project lost device/identity scope")
	}
	attempt.Body = "Ready in first"
	act("reply")
	d = poll()
	if len(d.Routes) != 2 || len(d.Jobs) != 1 || d.Jobs[0].ProjectID != 2 {
		t.Fatal("unexpected verification after second project")
	}
	if _, err = connect(1, 4, second); err == nil {
		t.Fatal("overwrote existing folder")
	}
	if _, err = connect(1, 3, first); err != nil {
		t.Fatal(err)
	}
	if len(v.data) != 2 {
		t.Fatal("duplicate credentials")
	}
	d = poll()
	if len(d.Jobs) != 1 || d.Jobs[0].ProjectID != 2 {
		t.Fatal("reopened a completed check")
	}
	bindings, err := c.Bindings(ctx)
	must(t, err)
	if len(bindings) != 2 || bindings[0].VaultRef != bindings[1].VaultRef || bindings[0].Folder == bindings[1].Folder {
		t.Fatal("invalid folder assignments")
	}
	if bindings[0].Allows(d.Jobs[0]) || !bindings[1].Allows(d.Jobs[0]) {
		t.Fatal("incorrect local routing")
	}
}
func TestRemovedPendingApprovalAllowsFreshSetup(t *testing.T) {
	api := relay(t)
	ctx := t.Context()
	vault := &memoryVault{}
	p := Pairer{Client: Client{Origin: api.Origin}, Root: t.TempDir(), Vault: vault}
	workspace, err := p.Client.Capabilities(ctx)
	must(t, err)
	st := staged{Owner: 2, Origin: api.Origin, Workspace: workspace, Folder: t.TempDir(), Ref: Secret(), Vendors: []string{"codex"}}
	for _, v := range []string{"device", "codex"} {
		must(t, vault.Store(ctx, grantRef(st.Ref, v), Secret()))
	}
	stagedData, err := json.Marshal(st)
	must(t, err)
	must(t, atomicWrite(p.pending(), stagedData))
	if _, err = p.Resume(ctx); !errors.Is(err, ErrExpired) || len(vault.data) != 0 {
		t.Fatalf("stale stage prevented fresh approval: %v", err)
	}
	p.Open = approveBrowser(t, api.Origin, api.Erastus, map[string]int64{"codex": 3}, 1, 3, false)
	config, err := p.Pair(ctx, st.Folder, st.Vendors)
	must(t, err)
	if len(config.Routes) != 1 {
		t.Fatal("fresh approval missing")
	}
}
