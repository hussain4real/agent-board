// Package release verifies and stages workspace-specific Board helper updates.
// The release public key is embedded in a controlled build, never read from the relay.
package release

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const MaxSize = 25 << 20

var ErrActivationUnknown = errors.New("update acknowledgement lost. Inspect board status before continuing")
var invalid = errors.New("unverified or incompatible Agent Board release")
var versionFormat = regexp.MustCompile(`^(0|[1-9]\d{0,4})(\.(0|[1-9]\d{0,4})){2}$`)
var originFormat = regexp.MustCompile(`^https://[a-z0-9.-]+$`)
var digestFormat = regexp.MustCompile(`^[a-f0-9]{64}$`)
var minimumFormat = regexp.MustCompile(`^\d{1,5}(\.\d{1,5}){1,2}$`)

type Build struct {
	Origin, PublicKey, Version, OS, Arch string
	Protocol                             int
}
type File struct {
	OS, Arch, Kind, Filename, Minimum, SHA256 string
	Bytes                                     int64
}
type manifest struct {
	Origin, Version string
	Protocol        int
	Issued          int64 `json:"issued_at"`
	Expires         int64 `json:"expires_at"`
	Files           []File
}
type Package struct {
	Version  string
	File     File
	envelope []byte
}

func compare(a, b string) int {
	var va, vb [3]int
	for i, p := range strings.Split(a, ".") {
		va[i], _ = strconv.Atoi(p)
	}
	for i, p := range strings.Split(b, ".") {
		vb[i], _ = strconv.Atoi(p)
	}
	for i := range va {
		if va[i] != vb[i] {
			return va[i] - vb[i]
		}
	}
	return 0
}
func MeetsMinimum(actual, minimum string) bool {
	return minimumFormat.MatchString(actual) && minimumFormat.MatchString(minimum) && compare(actual, minimum) >= 0
}
func (b Build) valid() bool {
	u, err := url.Parse(b.Origin)
	return err == nil && originFormat.MatchString(b.Origin) && u.String() == b.Origin && versionFormat.MatchString(b.Version) && b.Protocol > 0
}
func (b Build) verify(data []byte, now time.Time, installed bool) (Package, error) {
	var signed struct{ Payload, Signature string }
	var m manifest
	decode := base64.RawURLEncoding.Strict().DecodeString
	key, err := decode(b.PublicKey)
	if !b.valid() || err != nil || len(key) != ed25519.PublicKeySize || len(data) > 65536 || json.Unmarshal(data, &signed) != nil {
		return Package{}, invalid
	}
	payload, err := decode(signed.Payload)
	if err != nil {
		return Package{}, invalid
	}
	sig, err := decode(signed.Signature)
	if err != nil || !ed25519.Verify(key, payload, sig) || json.Unmarshal(payload, &m) != nil || m.Origin != b.Origin || m.Protocol != b.Protocol ||
		!versionFormat.MatchString(m.Version) || len(m.Files) == 0 || len(m.Files) > 12 ||
		m.Issued <= 0 || m.Expires <= m.Issued || m.Expires-m.Issued > (30*24*time.Hour).Milliseconds() {
		return Package{}, invalid
	}
	// Once verified and installed, offline use does not depend on a fresh download window.
	if !installed && (m.Issued > now.Add(time.Minute).UnixMilli() || now.UnixMilli() >= m.Expires || compare(m.Version, b.Version) <= 0) {
		return Package{}, invalid
	}
	var selected File
	seen := make(map[string]bool)
	for _, f := range m.Files {
		prefix, suffix := "agent-board-", ""
		if f.Kind == "desktop" {
			prefix += "desktop-"
			if f.OS == "darwin" {
				suffix = ".zip"
			} else {
				suffix = ".tar.gz"
			}
		}
		if f.OS == "windows" {
			suffix = ".exe"
		}
		expected := prefix + m.Version + "-" + f.OS + "-" + f.Arch + suffix
		if (f.Kind != "cli" && f.Kind != "desktop") || (f.OS != "windows" && f.OS != "darwin" && f.OS != "linux") || (f.Arch != "arm64" && f.Arch != "amd64") ||
			f.Filename != expected || seen[f.Filename] || f.Bytes <= 0 || f.Bytes > MaxSize || !minimumFormat.MatchString(f.Minimum) || !digestFormat.MatchString(f.SHA256) {
			return Package{}, invalid
		}
		seen[f.Filename] = true
		if f.Kind == "cli" && f.OS == b.OS && f.Arch == b.Arch {
			selected = f
		}
	}
	if selected.Filename == "" {
		return Package{}, invalid
	}
	return Package{m.Version, selected, data}, nil
}

func (b Build) Fetch(ctx context.Context, root string, transport http.RoundTripper) (Package, string, error) {
	if !b.valid() || b.PublicKey == "" {
		return Package{}, "", invalid
	}
	client := http.Client{Transport: transport, Timeout: 2 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	get := func(name string) (io.ReadCloser, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, b.Origin+"/downloads/"+name, nil)
		if err != nil {
			return nil, err
		}
		res, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		if res.StatusCode != http.StatusOK {
			res.Body.Close()
			return nil, errors.New("release download unavailable")
		}
		return res.Body, nil
	}
	body, err := get("manifest.json")
	if err != nil {
		return Package{}, "", err
	}
	raw, err := io.ReadAll(io.LimitReader(body, 65537))
	body.Close()
	if err != nil {
		return Package{}, "", err
	}
	pkg, err := b.verify(raw, time.Now(), false)
	if err != nil {
		return Package{}, "", err
	}
	body, err = get(pkg.File.Filename)
	if err != nil {
		return Package{}, "", err
	}
	defer body.Close()
	path, err := pkg.stage(root, body)
	return pkg, path, err
}

func (p Package) path(root string) string {
	return filepath.Join(root, "versions", p.File.Filename)
}
func (p Package) checked(path string) error {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() != p.File.Bytes {
		return invalid
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	if n, err := io.Copy(h, io.LimitReader(f, p.File.Bytes+1)); err != nil || n != p.File.Bytes || fmt.Sprintf("%x", h.Sum(nil)) != p.File.SHA256 {
		return invalid
	}
	return nil
}
func (p Package) stage(root string, body io.Reader) (string, error) {
	dest := p.path(root)
	if _, err := os.Lstat(dest); !os.IsNotExist(err) {
		return dest, p.checked(dest)
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
		return "", err
	}
	temp, err := os.CreateTemp(filepath.Dir(dest), ".download-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(temp.Name())
	if _, err = io.Copy(temp, io.LimitReader(body, p.File.Bytes+1)); err == nil {
		err = temp.Sync()
	}
	closeErr := temp.Close()
	if err != nil || closeErr != nil || p.checked(temp.Name()) != nil {
		return "", invalid
	}
	if err = os.Chmod(temp.Name(), 0700); err != nil {
		return "", err
	}
	if err = os.Link(temp.Name(), dest); err != nil {
		return "", err
	}
	return dest, nil
}

func (b Build) Active(root, fallback string) (string, string, error) {
	data, err := os.ReadFile(filepath.Join(root, "installed.json"))
	if os.IsNotExist(err) || b.PublicKey == "" {
		return fallback, b.Version, nil
	}
	if err != nil {
		return "", "", err
	}
	p, err := b.verify(data, time.Time{}, true)
	if err != nil {
		return "", "", err
	}
	if compare(p.Version, b.Version) < 0 {
		return fallback, b.Version, nil
	}
	path := p.path(root)
	return path, p.Version, p.checked(path)
}

// Activate changes the launch pointer only after a successful preflight.
// The previous executable stays in place for rollback.
func (p Package) Activate(root string, commit func() error) error {
	if len(p.envelope) == 0 || p.checked(p.path(root)) != nil {
		return invalid
	}
	marker := filepath.Join(root, "installed.json")
	previous, err := os.ReadFile(marker)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if err = writeMarker(root, p.envelope); err != nil {
		return err
	}
	if err = commit(); err == nil || errors.Is(err, ErrActivationUnknown) {
		return err
	}
	var restore error
	if previous == nil {
		restore = os.Remove(marker)
	} else {
		restore = writeMarker(root, previous)
	}
	return errors.Join(err, restore)
}
func writeMarker(root string, data []byte) error {
	f, err := os.CreateTemp(root, ".installed-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), filepath.Join(root, "installed.json"))
}
func (b Build) Remove(root string) error {
	path := filepath.Join(root, "installed.json")
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	pkg, err := b.verify(data, time.Time{}, true)
	if err != nil {
		return err
	}
	file := pkg.path(root)
	if _, err = os.Lstat(file); !os.IsNotExist(err) {
		if err = pkg.checked(file); err != nil {
			return err
		}
		if err = os.Remove(file); err != nil {
			return err
		}
	}
	return os.Remove(path)
}
