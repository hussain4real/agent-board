//go:build unix

package main

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

func withFileLock(path string, fn func() error) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()

	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	defer func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	}()
	return fn()
}

// Keep the same open file description across restarts. If the parent dies,
// the child still excludes a replacement until it too has exited.
func openSpawnerLock(path string, inheritedFD int) (*os.File, error) {
	var f *os.File
	if inheritedFD != 0 {
		syscall.CloseOnExec(inheritedFD)
		f = os.NewFile(uintptr(inheritedFD), "bridge-lock")
		if f == nil {
			return nil, errors.New("missing supervisor lock")
		}
		got, err := f.Stat()
		want, pathErr := os.Stat(path)
		if err != nil || pathErr != nil || !os.SameFile(got, want) {
			f.Close()
			return nil, errors.New("supervisor lock does not match bridge identity")
		}
	} else {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return nil, err
		}
		var err error
		f, err = os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
		if err != nil {
			return nil, err
		}
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errors.New("a local spawner already owns this identity")
		}
		return nil, err
	}
	return f, nil
}

const supportsSupervision = true

const supportsSpawnerLock = supportsSupervision
