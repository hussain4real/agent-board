//go:build board_desktop

package main

import (
	"embed"
	"io/fs"
)

//go:embed ui
var desktopApp embed.FS

func desktopFiles(string) fs.FS { files, _ := fs.Sub(desktopApp, "ui"); return files }
