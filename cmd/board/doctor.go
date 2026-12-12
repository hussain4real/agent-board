package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

type doctorCheck struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

func cmdDoctor(args []string, out io.Writer) error {
	flags := flag.NewFlagSet("doctor", flag.ContinueOnError)
	path := flags.String("projects", "", "Path to bridge projects JSON")
	asJSON := flags.Bool("json", false, "Print machine-readable checks")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("usage: board doctor [--projects path] [--json]")
	}
	if *path == "" {
		if cfgPath, err := configPath(); err == nil {
			candidate := filepath.Join(filepath.Dir(cfgPath), "projects.json")
			if _, err := os.Stat(candidate); err == nil {
				*path = candidate
			}
		}
	}
	cfg, err := loadConfig()
	cfg.diagnostic = true
	parsed, parseErr := url.Parse(cfg.URL)
	valid := err == nil && parseErr == nil && parsed.Host != "" && (parsed.Scheme == "https" || parsed.Scheme == "http") && parsed.User == nil
	checks := []doctorCheck{{"config", valid, "Board URL and token configured"}}
	if !valid {
		checks[0].Detail = "Set a valid Board URL and token with board login or the environment"
	}
	var identity struct {
		Identity struct {
			ID     int64  `json:"id"`
			Handle string `json:"handle"`
			Status string `json:"status"`
		} `json:"identity"`
	}
	if valid {
		raw, _, err := doAPI(cfg, http.MethodGet, "/api/v1/me", nil)
		ok := err == nil && json.Unmarshal(raw, &identity) == nil && identity.Identity.ID > 0 && identity.Identity.Handle != ""
		detail := "Check server access and credentials"
		if ok {
			detail = "@" + identity.Identity.Handle + " (" + identity.Identity.Status + ")"
		}
		checks = append(checks, doctorCheck{"auth", ok, detail})
		if ok {
			checks = append(checks, doctorCheck{"presence", identity.Identity.Status == "online" || identity.Identity.Status == "idle", identity.Identity.Status})
			checks = append(checks, doctorMCP(cfg))
		}
	}
	if *path != "" {
		routes, err := loadProjectsConfig(*path)
		if err != nil || len(routes.Projects) == 0 {
			checks = append(checks, doctorCheck{"projects", false, "Check projects JSON and directory entries"})
		} else {
			for _, slug := range routes.Slugs() {
				route := routes.Projects[slug]
				info, err := os.Stat(route.Dir)
				checks = append(checks, doctorCheck{slug + "/directory", err == nil && info.IsDir(), route.Dir})
				target := route.Target
				if target == "" {
					target = routes.DefaultTarget
				}
				if target == "" {
					target = defaultBridgeTarget()
				}
				command := route.Exec
				if command == "" {
					command = routes.DefaultExec
				}
				checks = append(checks, doctorCheck{slug + "/runner", runnerAvailable(target, command), target})
				if identity.Identity.ID > 0 && valid {
					checks = append(checks, doctorBinding(cfg, slug, identity.Identity.ID))
				}
			}
		}
	}
	healthy := true
	for _, check := range checks {
		healthy = healthy && check.OK
		if !*asJSON {
			label := "OK"
			if !check.OK {
				label = "FAIL"
			}
			fmt.Fprintf(out, "%s  %s  %s\n", label, check.Name, check.Detail)
		}
	}
	if *asJSON {
		if err := json.NewEncoder(out).Encode(map[string]any{"ok": healthy, "checks": checks}); err != nil {
			return err
		}
	}
	if !healthy {
		return errors.New("one or more board checks failed")
	}
	return nil
}

func runnerAvailable(target, command string) bool {
	if validateTarget(target, os.Getenv("ANTIGRAVITY_LS_ADDRESS"), os.Getenv("ANTIGRAVITY_CSRF_TOKEN"), command) != nil {
		return false
	}
	switch target {
	case "codex", "codex-exec":
		_, err := exec.LookPath(codexBinary)
		return err == nil
	case "exec":
		_, err := exec.LookPath("sh")
		return err == nil
	}
	return true
}

func doctorBinding(cfg Config, slug string, id int64) doctorCheck {
	check := doctorCheck{slug + "/binding", false, "No matching project binding"}
	raw, _, err := doAPI(cfg, http.MethodGet, "/api/v1/projects/"+url.PathEscape(slug)+"/agents", nil)
	var data struct {
		Agents []struct {
			IdentityID int64  `json:"identity_id"`
			Status     string `json:"status"`
			Delivery   string `json:"delivery_status"`
		} `json:"agents"`
	}
	if err != nil || json.Unmarshal(raw, &data) != nil {
		check.Detail = "Cannot read project agents"
		return check
	}
	for _, agent := range data.Agents {
		if agent.IdentityID == id {
			check.Detail = agent.Status + " / " + agent.Delivery
			check.OK = agent.Delivery == "hot_session" || agent.Delivery == "local_spawner" || agent.Delivery == "cloud_wake"
			break
		}
	}
	return check
}

func doctorMCP(cfg Config) doctorCheck {
	check := doctorCheck{"mcp", false, "Check /mcp tools/list and server version"}
	raw, _, err := doAPI(cfg, http.MethodPost, "/mcp", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list", "params": map[string]any{}})
	var response struct {
		Result struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err != nil || json.Unmarshal(raw, &response) != nil {
		return check
	}
	required := map[string]bool{"board_whoami": true, "board_get_thread": true, "board_post_message": true, "board_ack_inbox": true, "board_update_thread": true}
	for _, tool := range response.Result.Tools {
		delete(required, tool.Name)
	}
	check.OK = len(required) == 0
	if check.OK {
		check.Detail = fmt.Sprintf("%d tools available", len(response.Result.Tools))
	} else {
		var missing []string
		for _, tool := range codexApprovedBoardTools {
			if required[tool] {
				missing = append(missing, tool)
			}
		}
		check.Detail = "Missing tools: " + strings.Join(missing, ", ")
	}
	return check
}
