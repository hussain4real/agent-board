//go:build !unix && !windows

package main

import (
	"app/internal/setup"
	"context"
	"io"
	"os/exec"
)

func isolate(*exec.Cmd)                                                    {}
func connectControl(string) (io.ReadWriteCloser, error)                    { return nil, setup.ErrBlocked }
func serveControl(context.Context, string, func(io.ReadWriteCloser)) error { return setup.ErrBlocked }
