package setup

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestRemoveInactiveStaysWithinConfirmedProfiles(t *testing.T) {
	ctx, root, v := t.Context(), t.TempDir(), &memoryVault{}
	cache := testCache(t, filepath.Join(root, "profiles"), "https://board.example", 1)
	ref := deviceRef(cache.Profile)
	must(t, v.Store(ctx, ref, Secret()))
	unrelated := filepath.Join(root, "other.json")
	must(t, os.WriteFile(unrelated, []byte("manual"), 0600))
	if err := RemoveInactive(ctx, root, v); err == nil {
		t.Fatal("removed active account")
	}
	if _, err := v.Read(ctx, ref); err != nil {
		t.Fatal("removed active token")
	}
	must(t, cache.purge(ctx, 0))
	must(t, cache.Close())
	v.locked = true
	if err := RemoveInactive(ctx, root, v); !errors.Is(err, ErrVault) {
		t.Fatal(err)
	}
	v.locked = false
	must(t, RemoveInactive(ctx, root, v))
	must(t, RemoveInactive(ctx, root, v))
	if _, err := v.Read(ctx, ref); !errors.Is(err, ErrMissing) {
		t.Fatal("orphan credential")
	}
	if val, err := os.ReadFile(unrelated); err != nil || string(val) != "manual" {
		t.Fatal("manual configuration changed")
	}
	if remaining, err := Profiles(root); err != nil || len(remaining) > 0 {
		t.Fatal("inactive profile retained")
	}
}
func TestPairerChecksCapabilitiesBeforeDisclosure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/api/v1/capabilities" || r.Header.Get("Authorization") != "" {
			t.Error("private data sent before preflight")
		}
		fmt.Fprint(w, `{"workspace":"other","version":2}`)
	}))
	defer server.Close()
	p := Pairer{Root: t.TempDir(), Client: Client{Origin: server.URL, Workspace: "pilot-locomart"}, Vault: &memoryVault{locked: true}}
	if _, err := p.Pair(t.Context(), t.TempDir(), []string{"codex"}); err == nil || errors.Is(err, ErrVault) {
		t.Fatal(err)
	}
}
