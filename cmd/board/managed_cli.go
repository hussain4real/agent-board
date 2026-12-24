package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"app/internal/setup"
)

func managedCommand(action string, args []string) error {
	root, err := managedRoot()
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err = checkPlatform(); err != nil {
		return err
	}
	switch action {
	case "local-check":
		return checkBuild(exe)
	case "upgrade":
		if len(args) != 0 {
			return setup.ErrBlocked
		}
		return upgrade(ctx, root, exe)
	case "uninstall":
		if len(args) != 1 || args[0] != "--confirm" {
			return errors.New("disconnect every device grant and quit before board uninstall --confirm")
		}
		return uninstall(ctx, root, exe, setup.SystemVault{}, configureStartup)
	case "local-helper":
		staged := len(args) == 1 && args[0] == "--staged"
		if !staged {
			lock, err := lockSpawner(filepath.Join(root, "change.lock"), false)
			if err != nil {
				return errors.New("wait for the pending update")
			}
			lock.Close()
		}
		return runHelper(ctx, root, exe, len(args) > 0 && args[0] == "--startup", staged)
	case "local-worker":
		return managedWorker(ctx, root, exe, os.Stdin, os.Stdout)
	case "local-tool":
		if len(args) != 1 {
			return setup.ErrBlocked
		}
		return setup.RelayTools(ctx, root, args[0], os.Stdin, os.Stdout)
	}
	flags := flag.NewFlagSet(action, flag.ContinueOnError)
	input := localRequest{Action: action}
	var agents string
	var asJSON, recoverSetup, cancelSetup bool
	if action == "setup" {
		flags.StringVar(&input.Origin, "url", workspaceOrigin, "HTTPS workspace origin")
		flags.StringVar(&input.Folder, "folder", ".", "local project folder")
		flags.StringVar(&agents, "agents", "", "comma-separated vendors (default: detected tools)")
		flags.BoolVar(&cancelSetup, "cancel", false, "stop waiting for browser approval")
		flags.BoolVar(&recoverSetup, "recover", false, "finish an interrupted exchange")
	}
	if action == "status" {
		flags.BoolVar(&asJSON, "json", false, "print structured status")
	}
	if action == "pause" || action == "resume" || action == "disconnect" {
		flags.StringVar(&input.Key, "profile", "", "profile key shown by board status")
		flags.Int64Var(&input.Grant, "grant", 0, "grant ID shown by board status")
	}
	if err = flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() > 0 {
		return errors.New("unexpected argument")
	}
	if cancelSetup {
		if flags.NFlag() != 1 {
			return errors.New("run board setup --cancel on its own")
		}
		_, err = callControl(root, localRequest{Action: "cancel"}, false)
		return err
	}
	if action == "setup" {
		if input.Origin == "" {
			return errors.New("use board setup --url https://your-workspace")
		}
		if input.Origin, err = setup.Origin(input.Origin); err != nil {
			return err
		}
		if recoverSetup {
			input.Action = "recover"
		} else {
			input.Folder, err = setup.CanonicalFolder(input.Folder)
			if err != nil {
				return err
			}
		}
		if agents != "" {
			input.Agents = strings.Split(agents, ",")
		}
	}
	if action == "disconnect" {
		input.Action = "revoke"
	}
	response, err := callControl(root, input, action == "setup" || action == "desktop")
	if err != nil {
		return err
	}
	if response.Message != "" {
		fmt.Println(response.Message)
	}
	if response.State != nil {
		// Local diagnostics never include cached messages, drafts or folder names.
		for i := range response.State.Accounts {
			a := &response.State.Accounts[i]
			a.Messages = nil
			a.Drafts = nil
			a.Pending = nil
		}
		if asJSON {
			return json.NewEncoder(os.Stdout).Encode(response.State)
		}
		if response.State.Issue != "" {
			fmt.Println(response.State.Issue)
		}
		if response.State.Phase == "approving" {
			fmt.Println("Match", response.State.Match, "in your browser. Use board setup --cancel to stop waiting.")
		}
		if response.State.StartupIssue {
			fmt.Println("Sign-in startup needs attention.")
		}
		if len(response.State.Accounts) == 0 {
			fmt.Println("No paired workspaces.")
		}
		for _, a := range response.State.Accounts {
			fmt.Printf("%s  %s  profile %s\n", a.Origin, a.Connection, a.Key)
			if a.ReplyConflicts > 0 {
				fmt.Printf("  %d saved replies need review. Check the original threads before requesting more work.\n", a.ReplyConflicts)
			}
			for _, r := range a.Routes {
				worker := a.Workers[r.IdentityID]
				if worker.CredentialUnavailable {
					fmt.Printf("  @%s  Board credential unavailable. Unlock your credential store and sync.\n", r.Handle)
				}
				if worker.State == "" {
					worker.State = "stopped"
				}
				seen := "unknown"
				if r.ReportedAt > 0 {
					seen = time.UnixMilli(r.ReportedAt).Format(time.RFC3339)
				}
				fmt.Printf("  @%s  %s  grant %d  %s  local %s (pid %d)  server last seen %s\n", r.Handle, r.Project, r.GrantID, r.Phase, worker.State, worker.PID, seen)
			}
		}
	}
	return nil
}
