package release

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func testBuild(t *testing.T) (Build, ed25519.PrivateKey, manifest, []byte) {
	t.Helper()
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	build := Build{Origin: "https://test.example", PublicKey: base64.RawURLEncoding.EncodeToString(pub), Version: "1.0.9", OS: "linux", Arch: "amd64", Protocol: 1}
	data := []byte("non-executable fixture")
	file := File{"linux", "amd64", "cli", "agent-board-1.0.10-linux-amd64", "6.1", fmt.Sprintf("%x", sha256.Sum256(data)), int64(len(data))}
	now := time.Now()
	return build, key, manifest{build.Origin, "1.0.10", 1, now.UnixMilli(), now.Add(time.Hour).UnixMilli(), []File{file}}, data
}
func sign(key ed25519.PrivateKey, m manifest) []byte {
	payload, _ := json.Marshal(m)
	encode := base64.RawURLEncoding.EncodeToString
	raw, _ := json.Marshal(map[string]string{"payload": encode(payload), "signature": encode(ed25519.Sign(key, payload))})
	return raw
}
func TestRejectUnverifiedReleases(t *testing.T) {
	build, key, m, _ := testBuild(t)
	now := time.Now()
	if _, err := build.verify(sign(key, m), now, false); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*manifest){
		func(m *manifest) { m.Protocol++ }, func(m *manifest) { m.Version = "1.0.9"; m.Files[0].Filename = "agent-board-1.0.9-linux-amd64" },
		func(m *manifest) { m.Origin = "https://other.example" }, func(m *manifest) { m.Files = nil },
		func(m *manifest) { m.Files = append(m.Files, m.Files[0]) }, func(m *manifest) { m.Files[0].Filename = "../file" },
		func(m *manifest) { m.Files[0].Arch = "arm64" }, func(m *manifest) { m.Files[0].Bytes = MaxSize + 1 },
		func(m *manifest) { m.Expires = now.UnixMilli() - 1 }, func(m *manifest) { m.Issued = now.Add(time.Minute * 2).UnixMilli() },
		func(m *manifest) { m.Files[0].Minimum = "bad" },
	} {
		changed := m
		changed.Files = append([]File{}, m.Files...)
		change(&changed)
		if _, err := build.verify(sign(key, changed), now, false); err == nil {
			t.Fatalf("accepted invalid release %+v", changed)
		}
	}
	bad := sign(key, m)
	bad[20] ^= 1
	if _, err := build.verify(bad, now, false); err == nil {
		t.Fatal("accepted modified envelope")
	}
	build.PublicKey = ""
	if _, err := build.verify(sign(key, m), now, false); err == nil {
		t.Fatal("accepted unsigned installation")
	}
	if !MeetsMinimum("11.0.1", "10.5") || MeetsMinimum("10.2", "10.2.5") || MeetsMinimum("", "1.0") {
		t.Fatal("platform check")
	}
}

type transport func(*http.Request) (*http.Response, error)

func (fn transport) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }
func TestUpgradeOfflineRestartAndFailedSwitch(t *testing.T) {
	root := t.TempDir()
	build, key, m, data := testBuild(t)
	ready := func() error { return nil }
	unavailable := errors.New("startup failed")
	fail := func() error { return unavailable }
	fetch := func(input []byte) (Package, string, error) {
		return build.Fetch(context.Background(), root, transport(func(r *http.Request) (*http.Response, error) {
			var raw []byte
			switch r.URL.String() {
			case build.Origin + "/downloads/manifest.json":
				raw = sign(key, m)
			case build.Origin + "/downloads/" + m.Files[0].Filename:
				raw = input
			default:
				t.Fatalf("unexpected download address")
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(raw))}, nil
		}))
	}
	if _, _, err := fetch([]byte("corrupt")); err == nil {
		t.Fatal("accepted corrupt binary")
	}
	pkg, path, err := fetch(data)
	if err != nil {
		t.Fatal(err)
	}
	if err = pkg.Activate(root, fail); !errors.Is(err, unavailable) {
		t.Fatal("missing startup failure")
	}
	assertCurrent := func(want string) {
		t.Helper()
		current, _, err := build.Active(root, "original")
		if err != nil || current != want {
			t.Fatalf("expected %s, got %s, %v", want, current, err)
		}
	}
	assertCurrent("original")
	if err = pkg.Activate(root, func() error { return ErrActivationUnknown }); !errors.Is(err, ErrActivationUnknown) {
		t.Fatal("lost receipt treated as failure")
	}
	assertCurrent(path)
	if err = pkg.Activate(root, ready); err != nil {
		t.Fatal(err)
	}
	assertCurrent(path)
	m.Version = "1.1.0"
	m.Files[0].Filename = "agent-board-1.1.0-linux-amd64"
	upgrade, next, err := fetch(data)
	if err != nil {
		t.Fatal(err)
	}
	if err = upgrade.Activate(root, fail); !errors.Is(err, unavailable) {
		t.Fatal("rollback failed")
	}
	assertCurrent(path)
	if err = os.WriteFile(next, []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = upgrade.Activate(root, ready); err == nil {
		t.Fatal("accepted changed executable")
	}
	assertCurrent(path)
	os.WriteFile(filepath.Join(root, "other"), data, 0600)
	if err = build.Remove(root); err != nil {
		t.Fatal(err)
	}
	assertCurrent("original")
	for _, keep := range []string{"other", filepath.Base(next)} {
		p := filepath.Join(root, keep)
		if keep != "other" {
			p = next
		}
		if _, err = os.Stat(p); err != nil {
			t.Fatal("uninstall disturbed unrelated files")
		}
	}
}
func TestDownloadRedirectDoesNotFetchOffOrigin(t *testing.T) {
	build, _, _, _ := testBuild(t)
	requests := 0
	_, _, err := build.Fetch(context.Background(), t.TempDir(), transport(func(*http.Request) (*http.Response, error) {
		requests++
		return &http.Response{StatusCode: 302, Header: http.Header{"Location": {"https://elsewhere.example/"}}, Body: http.NoBody}, nil
	}))
	if err == nil || requests != 1 {
		t.Fatal("followed download redirect")
	}
}
