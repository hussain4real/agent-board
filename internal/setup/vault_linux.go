package setup

import (
	"context"
	"os/exec"
	"strings"
	"time"
)

func keyring(ctx context.Context, action, name, value string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	args := []string{action}
	if action == "store" {
		args = append(args, "--label=Agent Board")
	}
	args = append(args, "application", service, "profile", name)
	cmd := exec.CommandContext(ctx, "secret-tool", args...)
	if action == "store" {
		cmd.Stdin = strings.NewReader(value)
	}
	output, err := cmd.Output()
	if err != nil {
		return "", ErrVault
	}
	return strings.TrimSuffix(string(output), "\n"), nil
}
func (SystemVault) Read(ctx context.Context, name string) (string, error) {
	return keyring(ctx, "lookup", name, "")
}
func (SystemVault) Store(ctx context.Context, name, value string) error {
	_, err := keyring(ctx, "store", name, value)
	return err
}
func (SystemVault) Remove(ctx context.Context, name string) error {
	_, err := keyring(ctx, "clear", name, "")
	return err
}
