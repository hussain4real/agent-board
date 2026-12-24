//go:build !unix && !windows

package main

import (
	"errors"
	"os"
)

const supportsSupervision = false

func withFileLock(_ string, fn func() error) error {
	return fn()
}

func lockSpawner(string, bool) (*os.File, error) {
	return nil, errors.New("supervision requires Unix file locks")
}

const supportsSpawnerLock = supportsSupervision
