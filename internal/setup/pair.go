package setup

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
)

var repoName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9-]{0,38}/[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,99}$`)
var displayName = regexp.MustCompile(`^[\pL\pN_][\pL\pN _.-]{0,79}$`)
var opaque = regexp.MustCompile(`^[\w-]{43}$`)

func Repository(remote string) string {
	remote = strings.TrimSpace(remote)
	var name string
	if strings.HasPrefix(remote, "git@github.com:") {
		name = strings.TrimPrefix(remote, "git@github.com:")
	} else if u, err := url.Parse(remote); err == nil && (u.Scheme == "https" || u.Scheme == "ssh") && strings.EqualFold(u.Host, "github.com") {
		name = strings.TrimPrefix(u.Path, "/")
	}
	name = strings.TrimSuffix(strings.TrimSuffix(name, "/"), ".git")
	if !repoName.MatchString(name) {
		return ""
	}
	return strings.ToLower(name)
}
func CanonicalFolder(path string) (string, error) {
	resolved, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	resolved, err = filepath.EvalSymlinks(resolved)
	if err != nil {
		return "", errors.New("choose an existing local folder")
	}
	info, err := os.Stat(resolved)
	if err != nil || !info.IsDir() {
		return "", errors.New("choose an existing local folder")
	}
	return resolved, nil
}
func DetectProject(ctx context.Context, folder string) (string, string) {
	cmd := exec.CommandContext(ctx, "git", "-C", folder, "config", "--local", "--get", "remote.origin.url")
	out, _ := cmd.Output()
	repo := Repository(string(out))
	name := filepath.Base(folder)
	if !displayName.MatchString(name) {
		name = ""
	}
	return name, repo
}

type Pairer struct {
	Client Client
	Vault  Vault
	Root   string
	Open   func(url, match string) error
}
type setupProof struct {
	Ref    string            `json:"ref"`
	Device string            `json:"device"`
	Known  map[string]string `json:"known,omitempty"`
}

type staged struct {
	Owner     int64     `json:"owner"`
	Origin    string    `json:"origin"`
	Workspace string    `json:"workspace"`
	Folder    string    `json:"folder"`
	Ref       string    `json:"ref"`
	Created   time.Time `json:"created"`
	Vendors   []string  `json:"vendors"`
}

func atomicWrite(path string, value []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".board-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(value); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}
func deviceRef(p Profile) string         { return "device/" + p.Key() }
func grantRef(ref, vendor string) string { return "grant/" + ref + "/" + vendor }

func (p Pairer) pending() string {
	return filepath.Join(p.Root, "pending", Challenge(p.Client.Origin)+".json")
}

// An approval identifies the owner. Never send another local account's credential
// merely because that account uses the same workspace origin.
func (p Pairer) device(ctx context.Context, st staged) (string, error) {
	profiles, err := Profiles(p.Root)
	if err != nil {
		return "", err
	}
	var value string
	for _, profile := range profiles {
		if profile.Owner != st.Owner || profile.Origin != st.Origin || profile.Workspace != st.Workspace {
			continue
		}
		c, err := Open(filepath.Join(p.Root, "profiles"), profile)
		if err != nil {
			return "", err
		}
		_, active, err := c.Enabled(ctx)
		c.Close()
		if err != nil {
			return "", err
		}
		if !active {
			continue
		}
		if value != "" {
			return "", ErrConflict
		}
		value, err = p.Vault.Read(ctx, deviceRef(profile))
		if err != nil || !opaque.MatchString(value) {
			return "", ErrVault
		}
	}
	if value == "" {
		value = Secret()
	}
	return value, nil
}

var ErrDenied = errors.New("permission declined")
var ErrInterrupted = errors.New("setup interrupted, resume on this computer")

func (p Pairer) Pair(ctx context.Context, folder string, vendors []string) (Installation, error) {
	var empty Installation
	if _, err := os.Stat(p.pending()); err == nil {
		return empty, ErrInterrupted
	}
	origin, err := Origin(p.Client.Origin)
	if err != nil || origin != p.Client.Origin {
		return empty, errors.New("invalid workspace origin")
	}
	folder, err = CanonicalFolder(folder)
	if err != nil {
		return empty, err
	}
	for i, v := range vendors {
		if !slices.Contains(Vendors, v) || slices.Contains(vendors[:i], v) {
			return empty, errors.New("invalid agent selection")
		}
	}
	if len(vendors) == 0 {
		return empty, errors.New("choose at least one agent")
	}
	workspace, err := p.Client.Capabilities(ctx)
	if err != nil {
		return empty, err
	}
	proof := Secret()
	name, repo := DetectProject(ctx, folder)
	verifier, state := Secret(), Secret()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return empty, errors.New("could not open the local approval callback")
	}
	defer listener.Close()
	start := Start{Version: Version, Device: Challenge("device/" + proof), Platform: runtime.GOOS, Repo: repo, Project: name,
		Vendors: vendors, Challenge: Challenge(verifier), State: state, Port: listener.Addr().(*net.TCPAddr).Port}
	var invite Invitation
	if err = p.Client.Request(ctx, "", "setup-sessions", start, &invite); err != nil {
		return empty, err
	}
	if invite.Version != Version || !opaque.MatchString(invite.Ref) || len(invite.Match) != 8 || invite.Workspace != workspace {
		return empty, errors.New("unexpected Board setup response")
	}
	approval, err := p.awaitApproval(ctx, listener, invite, state)
	if err != nil {
		return empty, err
	}
	st := staged{Owner: approval.owner, Origin: origin, Workspace: invite.Workspace, Folder: folder, Ref: invite.Ref, Created: time.Now(), Vendors: vendors}
	device, err := p.device(ctx, st)
	if err != nil {
		return empty, err
	}
	if err = verifyStore(ctx, p.Vault, grantRef(st.Ref, "device"), device); err != nil {
		return empty, err
	}
	credentials := map[string]string{"device": device}
	for _, v := range vendors {
		credentials[v] = Secret()
		if err = verifyStore(ctx, p.Vault, grantRef(st.Ref, v), credentials[v]); err != nil {
			p.forgetStage(ctx, st)
			return empty, err
		}
	}
	data, err := json.Marshal(st)
	if err == nil {
		err = atomicWrite(p.pending(), data)
	}
	if err != nil {
		p.forgetStage(ctx, st)
		return empty, err
	}
	exchange := Exchange{Proof: proof, Owner: st.Owner, Ref: st.Ref, Code: approval.code, Verifier: verifier, Credentials: credentials}
	if err = p.Client.Request(ctx, "", "setup-exchanges", exchange, nil); err != nil {
		if errors.Is(err, ErrConflict) || errors.Is(err, ErrRevoked) {
			p.forgetStage(ctx, st)
			return empty, err
		}
		return empty, ErrInterrupted
	}
	return p.confirm(ctx, st, device)
}

type approval struct {
	owner int64
	code  string
}

func (p Pairer) awaitApproval(ctx context.Context, listener net.Listener, invite Invitation, state string) (approval, error) {
	url := p.Client.Origin + "/setup/" + invite.Ref
	codes := make(chan approval, 1)
	done := make(chan struct{})
	server := &http.Server{ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 5 * time.Second, MaxHeaderBytes: 8192}
	server.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if r.Method != "POST" || r.Host != listener.Addr().String() || r.URL.Path != "/agent-board/callback" || r.URL.RawQuery != "" ||
			r.Header.Get("Origin") != p.Client.Origin || r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" {
			http.Error(w, "Invalid setup request.", 403)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 1024)
		if r.ParseForm() != nil || subtle.ConstantTimeCompare([]byte(r.PostForm.Get("state")), []byte(state)) != 1 {
			http.Error(w, "Invalid setup request.", 403)
			return
		}
		code := r.PostForm.Get("code")
		owner, err := strconv.ParseInt(r.PostForm.Get("owner"), 10, 64)
		if err != nil || owner <= 0 || (!opaque.MatchString(code) && code != "denied") {
			http.Error(w, "Invalid setup response.", 400)
			return
		}
		select {
		case codes <- approval{owner, code}:
			if code == "denied" {
				http.Redirect(w, r, p.Client.Origin+"/?setup=cancelled", 303)
			} else {
				http.Redirect(w, r, url, 303)
			}
		default:
			http.Error(w, "Already returned.", 409)
		}
	})
	go func() { defer close(done); _ = server.Serve(listener) }()
	defer func() {
		wait, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if server.Shutdown(wait) != nil {
			_ = server.Close()
		}
	}()
	if err := p.Open(url, invite.Match); err != nil {
		return approval{}, err
	}
	timer := time.NewTimer(10 * time.Minute)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return approval{}, ctx.Err()
	case <-done:
		return approval{}, errors.New("approval listener stopped")
	case <-timer.C:
		return approval{}, errors.New("approval expired")
	case code := <-codes:
		if code.code == "denied" {
			return approval{}, ErrDenied
		}
		return code, nil
	}
}

func (p Pairer) forgetStage(ctx context.Context, s staged) {
	_ = p.Vault.Remove(ctx, grantRef(s.Ref, "device"))
	for _, v := range s.Vendors {
		_ = p.Vault.Remove(ctx, grantRef(s.Ref, v))
	}
	_ = os.Remove(p.pending())
}
func (p Pairer) Resume(ctx context.Context) (Installation, error) {
	var st staged
	data, err := os.ReadFile(p.pending())
	if err != nil || json.Unmarshal(data, &st) != nil || st.Origin != p.Client.Origin || !opaque.MatchString(st.Ref) {
		return Installation{}, errors.New("no pending setup for this workspace")
	}
	workspace, err := p.Client.Capabilities(ctx)
	if err != nil {
		return Installation{}, err
	}
	if workspace != st.Workspace {
		return Installation{}, ErrConflict
	}
	device, err := p.Vault.Read(ctx, grantRef(st.Ref, "device"))
	if err != nil {
		return Installation{}, err
	}
	return p.confirm(ctx, st, device)
}

// Match a prior grant by the exact identity and device. Only a new grant
// gets a new credential. An extra project must not invalidate in-flight work.
func (p Pairer) known(ctx context.Context, st staged, device string) (map[string]string, error) {
	var preview struct {
		Owner       int64   `json:"owner"`
		Workspace   string  `json:"workspace"`
		ProjectID   int64   `json:"project_id"`
		ConfirmedAt int64   `json:"confirmed_at"`
		Existing    []Route `json:"existing"`
	}
	req := setupProof{Ref: st.Ref, Device: device}
	if err := p.Client.Request(ctx, "", "setup-preview", req, &preview); err != nil {
		return nil, err
	}
	if preview.Workspace != st.Workspace || preview.ProjectID <= 0 || preview.Owner <= 0 || preview.Owner != st.Owner {
		return nil, ErrConflict
	}
	known := map[string]string{}
	if preview.ConfirmedAt != 0 || len(preview.Existing) == 0 {
		return known, nil
	}
	c, err := Open(filepath.Join(p.Root, "profiles"), Profile{st.Origin, st.Workspace, preview.Owner, preview.Existing[0].DeviceID})
	if err != nil {
		return nil, err
	}
	defer c.Close()
	bindings, err := c.Bindings(ctx)
	if err != nil {
		return nil, err
	}
	for _, g := range preview.Existing {
		if !slices.Contains(st.Vendors, g.Vendor) || g.DeviceID != c.DeviceID {
			return nil, ErrConflict
		}
		for _, r := range bindings {
			if r.IdentityID != g.IdentityID || r.Vendor != g.Vendor || r.GrantID != g.GrantID {
				continue
			}
			if r.Disconnecting || (r.ProjectID == preview.ProjectID && r.Folder != st.Folder) {
				return nil, ErrConflict
			}
			if known[g.Vendor] == "" {
				key, err := p.Vault.Read(ctx, r.VaultRef)
				if err != nil {
					return nil, err
				}
				known[g.Vendor] = key
			}
		}
		if known[g.Vendor] == "" {
			return nil, ErrConflict
		}
		if err = verifyStore(ctx, p.Vault, grantRef(st.Ref, g.Vendor), known[g.Vendor]); err != nil {
			return nil, err
		}
	}
	return known, nil
}

func (p Pairer) confirm(ctx context.Context, st staged, device string) (Installation, error) {
	var config Installation
	p.Client.Workspace = st.Workspace
	known, err := p.known(ctx, st, device)
	if err == nil {
		input := setupProof{Ref: st.Ref, Device: device, Known: known}
		err = p.Client.Request(ctx, "", "setup-confirmations", input, &config)
	}
	if err != nil {
		if errors.Is(err, ErrConflict) || errors.Is(err, ErrExpired) {
			p.forgetStage(ctx, st)
			if errors.Is(err, ErrExpired) {
				return Installation{}, fmt.Errorf("%w, start setup again", ErrExpired)
			}
			return Installation{}, errors.New("approval changed or this project already has a different folder. Check existing connections and start setup again")
		}
		return Installation{}, ErrInterrupted
	}
	if config.Workspace != st.Workspace || config.Ref != st.Ref || len(config.Routes) == 0 || config.Owner != st.Owner || config.Owner <= 0 || config.DeviceID <= 0 {
		return Installation{}, ErrInterrupted
	}
	c, err := Open(filepath.Join(p.Root, "profiles"), Profile{st.Origin, st.Workspace, config.Owner, config.DeviceID})
	if err != nil {
		return Installation{}, err
	}
	defer c.Close()
	if err = verifyStore(ctx, p.Vault, deviceRef(c.Profile), device); err != nil {
		return Installation{}, ErrInterrupted
	}
	used := make(map[string]bool)
	var remove []string
	err = c.transaction(ctx, func(tx *sql.Tx) error {
		for _, r := range config.Routes {
			if !slices.Contains(st.Vendors, r.Vendor) || used[r.Vendor] || r.DeviceID != config.DeviceID || r.ProjectID <= 0 || r.IdentityID <= 0 || r.GrantID <= 0 || r.ID <= 0 {
				return ErrInterrupted
			}
			used[r.Vendor] = true
			var prior, folder string
			err := tx.QueryRow("SELECT vault_ref,folder FROM routes WHERE grant_id=? AND project_id=?", r.GrantID, r.ProjectID).Scan(&prior, &folder)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			if err == nil && folder != st.Folder {
				return fmt.Errorf("%s is already mapped to another folder, disconnect it first", r.Project)
			}
			ref := grantRef(st.Ref, r.Vendor)
			if err = tx.QueryRow("SELECT vault_ref FROM routes WHERE grant_id=? LIMIT 1", r.GrantID).Scan(&prior); err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			if prior != "" && prior != ref {
				old, oldErr := p.Vault.Read(ctx, prior)
				newKey, keyErr := p.Vault.Read(ctx, ref)
				if oldErr != nil || keyErr != nil || newKey != old {
					return ErrVault
				}
				remove = append(remove, ref)
				ref = prior
			}
			data, err := json.Marshal(r)
			if err != nil {
				return err
			}
			if _, err = tx.Exec(`DELETE FROM routes WHERE grant_id=? AND project_id=? AND id<>?`, r.GrantID, r.ProjectID, r.ID); err != nil {
				return err
			}
			if _, err = tx.Exec(`INSERT INTO routes(id,grant_id,identity_id,project_id,folder,vault_ref,data,paused) VALUES(?,?,?,?,?,?,?,?)
                ON CONFLICT(id) DO UPDATE SET vault_ref=excluded.vault_ref,data=excluded.data,paused=excluded.paused,disconnecting=0`,
				r.ID, r.GrantID, r.IdentityID, r.ProjectID, st.Folder, ref, string(data), r.Paused); err != nil {
				return err
			}
		}
		_, err := tx.Exec("UPDATE profile SET generation=generation+1,startup=?,disconnected=0", config.Startup)
		return err
	})
	if err != nil {
		return Installation{}, err
	}
	for _, v := range st.Vendors {
		if !used[v] {
			remove = append(remove, grantRef(st.Ref, v))
		}
	}
	for _, ref := range remove {
		_ = p.Vault.Remove(ctx, ref)
	}
	if err = os.Remove(p.pending()); err != nil {
		return Installation{}, err
	}
	_ = p.Vault.Remove(ctx, grantRef(st.Ref, "device"))
	return config, nil
}
