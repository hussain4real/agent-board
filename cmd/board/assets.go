//go:build !board_desktop

package main

import (
	"io/fs"
	"os"
	"path/filepath"
)

func desktopFiles(exe string) fs.FS { return os.DirFS(filepath.Join(filepath.Dir(exe), "ui")) }
