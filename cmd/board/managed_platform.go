package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

func openSystem(target string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("/usr/bin/open", target)
	case "windows":
		cmd = exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", target)
	default:
		cmd = exec.Command("xdg-open", target)
	}
	if err := cmd.Start(); err != nil {
		return errors.New("open the system browser to continue")
	}
	go cmd.Wait()
	return nil
}
func chooseFolder(ctx context.Context) (string, error) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.CommandContext(ctx, "/usr/bin/osascript", "-e", `POSIX path of (choose folder with prompt "Select your Agent Board project")`)
	case "windows":
		cmd = exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-STA", "-NonInteractive", "-Command",
			`Add-Type -AssemblyName System.Windows.Forms
        $d = New-Object System.Windows.Forms.FolderBrowserDialog
        if ($d.ShowDialog() -eq 'OK') { [Console]::OutputEncoding = [Text.Encoding]::UTF8; [Console]::Write($d.SelectedPath) }`)
	default:
		if _, err := exec.LookPath("zenity"); err == nil {
			cmd = exec.CommandContext(ctx, "zenity", "--file-selection", "--directory", "--title=Choose a project")
		} else {
			cmd = exec.CommandContext(ctx, "kdialog", "--getexistingdirectory")
		}
	}
	result, err := cmd.Output()
	if err != nil || strings.TrimSpace(string(result)) == "" {
		return "", errors.New("enter your project folder path or select a folder")
	}
	return strings.TrimSpace(string(result)), nil
}

func startupEntry(goos, home, config, exe string) (string, string, error) {
	if !filepath.IsAbs(exe) || strings.ContainsAny(exe, "\r\n") {
		return "", "", errors.New("invalid helper location")
	}
	switch goos {
	case "darwin":
		var safe strings.Builder
		if err := xml.EscapeText(&safe, []byte(exe)); err != nil {
			return "", "", err
		}
		return filepath.Join(home, "Library", "LaunchAgents", "com.agentboard.helper.plist"), fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
<key>Label</key><string>com.agentboard.helper</string>
<key>ProgramArguments</key><array><string>%s</string><string>local-helper</string><string>--startup</string></array>
<key>RunAtLoad</key><true/>
</dict></plist>
`, safe.String()), nil
	case "windows":
		return filepath.Join(config, "Microsoft", "Windows", "Start Menu", "Programs", "Startup", "Agent Board.lnk"), "", nil
	case "linux":
		escaped := strings.NewReplacer("\\", `\\\\`, `"`, `\\"`, "$", `\\$`, "%", "%%", string(rune(96)), `\\`+string(rune(96))).Replace(exe)
		return filepath.Join(config, "autostart", "agent-board.desktop"), fmt.Sprintf("[Desktop Entry]\nType=Application\nName=Agent Board\nExec=\"%s\" local-helper --startup\nTerminal=false\n", escaped), nil
	}
	return "", "", errors.New("unsupported sign-in environment")
}
func configureStartup(exe, root string, on bool) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	config, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	path, contents, err := startupEntry(runtime.GOOS, home, config, exe)
	if err != nil {
		return err
	}
	return updateStartup(path, root, on, func(path string) error {
		if runtime.GOOS == "windows" {
			cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
				`$ErrorActionPreference = 'Stop'
            $link = (New-Object -ComObject WScript.Shell).CreateShortcut($env:BOARD_SHORTCUT)
            $link.TargetPath = $env:BOARD_EXECUTABLE
            $link.Arguments = 'local-helper --startup'
            $link.WindowStyle = 7
            $link.Save()`)
			cmd.Env = append(os.Environ(), "BOARD_SHORTCUT="+path, "BOARD_EXECUTABLE="+exe)
			return cmd.Run()
		}
		return os.WriteFile(path, []byte(contents), 0600)
	})
}

type startupOwner struct {
	Path     string
	Current  string
	Previous string
}

func ownedFileHash(path string) (string, error) {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() > 1024*1024 {
		return "", errors.New("unexpected sign-in item")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", sha256.Sum256(raw)), nil
}

// Never follow a symlink or replace/remove an item edited outside this helper.
// Keep both fingerprints while switching versions so an interruption is recoverable.
func updateStartup(path, root string, on bool, write func(string) error) error {
	marker := filepath.Join(root, "startup-owner")
	var prior startupOwner
	hash, err := ownedFileHash(path)
	if err != nil {
		return err
	}
	if m, err := ownedFileHash(marker); err != nil {
		return err
	} else if m != "" {
		data, err := os.ReadFile(marker)
		if err != nil || json.Unmarshal(data, &prior) != nil || prior.Path != path {
			return errors.New("sign-in ownership unavailable")
		}
	}
	if hash != "" && hash != prior.Current && hash != prior.Previous {
		return errors.New("sign-in item changed outside Agent Board")
	}
	if !on {
		if hash != "" {
			if err = os.Remove(path); err != nil {
				return err
			}
		}
		if prior.Path != "" {
			return os.Remove(marker)
		}
		return nil
	}
	if err = os.MkdirAll(root, 0700); err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(filepath.Dir(path), ".agent-board-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	file := filepath.Join(stage, filepath.Base(path))
	if err = write(file); err != nil {
		return err
	}
	next, err := ownedFileHash(file)
	if err != nil || next == "" {
		return errors.New("could not prepare sign-in item")
	}
	save := func(previous string) error {
		data, err := json.Marshal(startupOwner{path, next, previous})
		if err != nil {
			return err
		}
		f, err := os.CreateTemp(root, ".owner-")
		if err != nil {
			return err
		}
		defer os.Remove(f.Name())
		if _, err = f.Write(data); err == nil {
			err = f.Sync()
		}
		closeErr := f.Close()
		if err != nil {
			return err
		}
		if closeErr != nil {
			return closeErr
		}
		return os.Rename(f.Name(), marker)
	}
	if next == hash {
		return save("")
	}
	if err = save(hash); err != nil {
		return err
	}
	if current, err := ownedFileHash(path); err != nil || hash != current {
		return errors.New("sign-in item changed")
	}
	if hash == "" {
		err = os.Link(file, path)
	} else {
		err = os.Rename(file, path)
	}
	if err != nil {
		return err
	}
	return save("")
}
