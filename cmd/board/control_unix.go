//go:build unix

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"app/internal/setup"
)

func isolate(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }
func controlEndpoint(root string, create bool) (string, error) {
	path := filepath.Join(root, "helper.sock")
	if len(path) >= 104 {
		// Keep a stable endpoint even if a GUI login uses a different TMPDIR.
		dir := filepath.Join("/tmp", fmt.Sprintf("agent-board-%d-%s", os.Geteuid(), setup.Challenge(root)))
		if create {
			if err := os.Mkdir(dir, 0700); err != nil && !os.IsExist(err) {
				return "", err
			}
		}
		path = filepath.Join(dir, "helper.sock")
	}
	stat, err := os.Lstat(filepath.Dir(path))
	if err != nil {
		return "", err
	}
	sys, ok := stat.Sys().(*syscall.Stat_t)
	if !ok || !stat.IsDir() || stat.Mode().Perm()&0077 != 0 || uint32(os.Geteuid()) != sys.Uid {
		return "", errors.New("the local helper needs a private, user-owned directory")
	}
	return path, nil
}
func connectControl(root string) (io.ReadWriteCloser, error) {
	path, err := controlEndpoint(root, false)
	if err != nil {
		return nil, err
	}
	return net.DialTimeout("unix", path, time.Second)
}
func serveControl(ctx context.Context, root string, handle func(io.ReadWriteCloser)) error {
	path, err := controlEndpoint(root, true)
	if err != nil {
		return err
	}
	if filepath.Dir(path) != root {
		defer os.Remove(filepath.Dir(path))
	}
	if stat, err := os.Lstat(path); err == nil && stat.Mode()&os.ModeSocket != 0 {
		_ = os.Remove(path)
	}
	listener, err := net.Listen("unix", path)
	if err != nil {
		return err
	}
	defer listener.Close()
	if err = os.Chmod(path, 0600); err != nil {
		return err
	}
	stop := context.AfterFunc(ctx, func() { listener.Close() })
	defer stop()
	for {
		conn, err := listener.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		_ = conn.SetDeadline(time.Now().Add(2 * time.Minute))
		go handle(conn)
	}
}
