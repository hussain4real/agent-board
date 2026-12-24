package setup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
)

func removeFile(path string) error {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil || !info.Mode().IsRegular() {
		return errors.New("unexpected file in managed settings")
	}
	return os.Remove(path)
}

// Called with the installation and helper locks held. Uninstall never
// substitutes a local deletion for revoking a grant with the workspace.
func RemoveInactive(ctx context.Context, root string, vault Vault) error {
	if entries, err := os.ReadDir(filepath.Join(root, "pending")); len(entries) != 0 || (err != nil && !os.IsNotExist(err)) {
		return errors.New("resolve any interrupted setup before uninstalling")
	}
	profiles, err := Profiles(root)
	if err != nil {
		return err
	}
	dir := filepath.Join(root, "profiles")
	for _, p := range profiles {
		c, err := Open(dir, p)
		if err != nil {
			return err
		}
		var clear bool
		err = c.db.QueryRowContext(ctx, `SELECT disconnected=1 AND NOT EXISTS(SELECT 1 FROM routes)
            AND NOT EXISTS(SELECT 1 FROM attempts) AND NOT EXISTS(SELECT 1 FROM drafts)
            AND NOT EXISTS(SELECT 1 FROM outbox) FROM profile`).Scan(&clear)
		if clear && err == nil {
			err = c.Cleanup(ctx, vault)
		}
		c.Close()
		if err != nil {
			return err
		}
		if !clear {
			return errors.New("disconnect every grant and allow synchronization before uninstalling")
		}
	}
	for _, p := range profiles {
		if err = vault.Remove(ctx, deviceRef(p)); err != nil && !errors.Is(err, ErrMissing) {
			return err
		}
		for _, name := range []string{"board.sqlite-wal", "board.sqlite-shm", "board.sqlite"} {
			if err = removeFile(filepath.Join(dir, p.Key(), name)); err != nil {
				return err
			}
		}
	}
	return nil
}
