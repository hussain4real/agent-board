//go:build !unix

package main

func withFileLock(_ string, fn func() error) error {
	return fn()
}
