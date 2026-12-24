package main

import (
	"errors"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// The legacy supervisor passes a Unix file descriptor. Managed workers
// acquire their own lock, which survives the loss of their parent.
const supportsSupervision = false
const supportsSpawnerLock = true

func windowsLock(path string, wait bool) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	flags := uint32(windows.LOCKFILE_EXCLUSIVE_LOCK)
	if !wait {
		flags |= windows.LOCKFILE_FAIL_IMMEDIATELY
	}
	if err = windows.LockFileEx(windows.Handle(file.Fd()), flags, 0, 1, 0, &windows.Overlapped{}); err != nil {
		file.Close()
		if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
			return nil, errors.New("a local spawner already owns this identity")
		}
		return nil, err
	}
	return file, nil
}
func withFileLock(path string, fn func() error) error {
	f, err := windowsLock(path+".lock", true)
	if err != nil {
		return err
	}
	defer f.Close()
	return fn()
}
func openSpawnerLock(path string, inheritedFD int) (*os.File, error) {
	if inheritedFD != 0 {
		return nil, errors.New("legacy lock inheritance is unavailable")
	}
	return windowsLock(path, false)
}
