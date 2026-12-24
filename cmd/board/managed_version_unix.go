//go:build !windows

package main

import (
	"os/exec"
	"runtime"
	"strings"
)

func platformVersion() string {
	command := exec.Command("/usr/bin/uname", "-r")
	if runtime.GOOS == "darwin" {
		command = exec.Command("/usr/bin/sw_vers", "-productVersion")
	}
	version, err := command.Output()
	if err != nil {
		return ""
	}
	first, _, _ := strings.Cut(strings.TrimSpace(string(version)), "-")
	fields := strings.Split(first, ".")
	return strings.Join(fields[:min(3, len(fields))], ".")
}
