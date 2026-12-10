package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type ProjectRoute struct {
	Dir           string `json:"dir"`
	GithubRepo    string `json:"github_repo,omitempty"`
	Target        string `json:"target,omitempty"`
	Exec          string `json:"exec,omitempty"`
	Model         string `json:"model,omitempty"`
	ProjectID     string `json:"project_id,omitempty"`
	EnvironmentID string `json:"environment_id,omitempty"`
	Worktree      bool   `json:"worktree,omitempty"`
}

type ProjectsConfig struct {
	DefaultTarget string                  `json:"default_target,omitempty"`
	DefaultExec   string                  `json:"default_exec,omitempty"`
	DefaultModel  string                  `json:"default_model,omitempty"`
	Projects      map[string]ProjectRoute `json:"projects"`
}

func expandHomeDir(p string) string {
	trimmed := strings.TrimSpace(p)
	if trimmed == "" || trimmed[0] != '~' {
		return trimmed
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return trimmed
	}
	if trimmed == "~" {
		return home
	}
	if strings.HasPrefix(trimmed, "~/") {
		return filepath.Join(home, trimmed[2:])
	}
	return trimmed
}

func loadProjectsConfig(path string) (*ProjectsConfig, error) {
	resolved := expandHomeDir(path)
	raw, err := os.ReadFile(resolved)
	if err != nil {
		return nil, fmt.Errorf("read projects config %s: %w", resolved, err)
	}
	var cfg ProjectsConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return nil, fmt.Errorf("parse projects config %s: %w", resolved, err)
	}
	if len(cfg.Projects) == 0 {
		return nil, fmt.Errorf("projects config %s has no entries under \"projects\"", resolved)
	}
	normalized := make(map[string]ProjectRoute, len(cfg.Projects))
	for slug, route := range cfg.Projects {
		cleanSlug := strings.ToLower(strings.TrimSpace(slug))
		if cleanSlug == "" {
			continue
		}
		route.Dir = expandHomeDir(route.Dir)
		if route.Dir == "" {
			return nil, fmt.Errorf("project %q in %s is missing \"dir\"", cleanSlug, resolved)
		}
		route.Target = strings.ToLower(strings.TrimSpace(route.Target))
		route.GithubRepo = strings.TrimSpace(route.GithubRepo)
		normalized[cleanSlug] = route
	}
	cfg.Projects = normalized
	cfg.DefaultTarget = strings.ToLower(strings.TrimSpace(cfg.DefaultTarget))
	return &cfg, nil
}

func (c *ProjectsConfig) Slugs() []string {
	if c == nil {
		return nil
	}
	slugs := make([]string, 0, len(c.Projects))
	for slug := range c.Projects {
		slugs = append(slugs, slug)
	}
	sort.Strings(slugs)
	return slugs
}

func (c *ProjectsConfig) ResolveRoute(ev bridgePushEvent) (string, ProjectRoute, bool) {
	if c == nil || len(c.Projects) == 0 {
		return "", ProjectRoute{}, false
	}
	if slug := strings.ToLower(strings.TrimSpace(ev.ProjectSlug)); slug != "" {
		if route, ok := c.Projects[slug]; ok {
			return slug, route, true
		}
	}
	if repo := strings.ToLower(strings.TrimSpace(ev.GithubRepo)); repo != "" {
		for slug, route := range c.Projects {
			if strings.ToLower(strings.TrimSpace(route.GithubRepo)) == repo {
				return slug, route, true
			}
		}
	}
	if chSlug := strings.ToLower(strings.TrimSpace(ev.ChannelSlug)); chSlug != "" {
		if route, ok := c.Projects[chSlug]; ok {
			return chSlug, route, true
		}
	}
	return "", ProjectRoute{}, false
}

func prepareGitWorktree(ctx context.Context, repoDir string, inboxID int64) (string, func(), error) {
	tmpRoot, err := os.MkdirTemp("", fmt.Sprintf("agent-board-wt-%d-*", inboxID))
	if err != nil {
		return "", nil, fmt.Errorf("create worktree dir: %w", err)
	}
	addCmd := exec.CommandContext(ctx, "git", "-C", repoDir, "worktree", "add", "--detach", tmpRoot, "HEAD")
	if out, err := addCmd.CombinedOutput(); err != nil {
		_ = os.RemoveAll(tmpRoot)
		return "", nil, fmt.Errorf("git worktree add failed: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	cleanup := func() {
		rmCmd := exec.Command("git", "-C", repoDir, "worktree", "remove", "--force", tmpRoot)
		_ = rmCmd.Run()
		_ = os.RemoveAll(tmpRoot)
	}
	return tmpRoot, cleanup, nil
}

func claimExactInboxItem(
	ctx context.Context,
	cfg Config,
	apiClient *http.Client,
	inboxID int64,
	leaseSeconds int,
	claimedBy string,
) (bool, error) {
	if cfg.URL == "" || inboxID <= 0 {
		return true, nil
	}
	if apiClient == nil {
		apiClient = &http.Client{Timeout: 30 * time.Second}
	}
	if leaseSeconds <= 0 {
		leaseSeconds = 300
	}
	payload, err := json.Marshal(map[string]any{
		"lease_seconds": leaseSeconds,
		"claimed_by":    claimedBy,
	})
	if err != nil {
		return false, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("%s/api/v1/inbox/%d/claim", cfg.URL, inboxID), bytes.NewReader(payload))
	if err != nil {
		return false, err
	}
	req.Header.Set("Authorization", "Bearer "+cfg.Token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := apiClient.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))

	if resp.StatusCode == http.StatusConflict || resp.StatusCode == http.StatusNotFound {
		return false, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return false, fmt.Errorf("claim inbox %d HTTP %d: %s", inboxID, resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return true, nil
}

func bindBridgeProjects(ctx context.Context, cfg Config, apiClient *http.Client, slugs []string, host string, errOut io.Writer) {
	if len(slugs) == 0 || cfg.URL == "" {
		return
	}
	if apiClient == nil {
		apiClient = &http.Client{Timeout: 15 * time.Second}
	}
	payload, _ := json.Marshal(map[string]any{
		"status": "online",
		"metadata": map[string]any{
			"host": host,
			"mode": "spawner",
		},
	})
	for _, slug := range slugs {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.URL+"/api/v1/projects/"+slug+"/bind", bytes.NewReader(payload))
		if err != nil {
			continue
		}
		req.Header.Set("Authorization", "Bearer "+cfg.Token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json")
		resp, err := apiClient.Do(req)
		if err != nil {
			if errOut != nil {
				fmt.Fprintf(errOut, "warning: bind project %q failed: %v\n", slug, err)
			}
			continue
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
		if resp.StatusCode >= 400 && errOut != nil {
			fmt.Fprintf(errOut, "warning: bind project %q returned HTTP %d\n", slug, resp.StatusCode)
		}
	}
}

func runProjectHeartbeatLoop(ctx context.Context, cfg Config, apiClient *http.Client, slugs []string) {
	if len(slugs) == 0 || cfg.URL == "" {
		return
	}
	if apiClient == nil {
		apiClient = &http.Client{Timeout: 15 * time.Second}
	}
	ticker := time.NewTicker(45 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			payload, _ := json.Marshal(map[string]any{
				"status":   "online",
				"projects": slugs,
			})
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.URL+"/api/v1/heartbeat", bytes.NewReader(payload))
			if err != nil {
				continue
			}
			req.Header.Set("Authorization", "Bearer "+cfg.Token)
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Accept", "application/json")
			resp, err := apiClient.Do(req)
			if err == nil {
				_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
				_ = resp.Body.Close()
			}
		}
	}
}

func cmdProjects() error {
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	raw, _, err := doAPI(cfg, http.MethodGet, "/api/v1/projects", nil)
	if err != nil {
		return err
	}
	printPrettyJSON(raw)
	return nil
}

func cmdDelegate(args []string) error {
	fs := flag.NewFlagSet("delegate", flag.ExitOnError)
	project := fs.String("project", "", "Target project slug or owner/repo")
	assign := fs.Bool("assign", false, "Assign the thread to the recipient")
	_ = fs.Parse(args)
	rest := fs.Args()
	if len(rest) < 3 {
		return errors.New("usage: board delegate [--project <slug>] [--assign] <thread-id> <@handle> <instructions...>")
	}
	threadID := rest[0]
	handle := strings.TrimPrefix(strings.TrimSpace(rest[1]), "@")
	body := strings.Join(rest[2:], " ")

	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	payload := map[string]any{
		"recipient_handle": handle,
		"body":             body,
		"assign_thread":    *assign,
	}
	if strings.TrimSpace(*project) != "" {
		payload["project_slug"] = strings.TrimSpace(*project)
	}
	raw, _, err := doAPI(cfg, http.MethodPost, "/api/v1/threads/"+threadID+"/delegate", payload)
	if err != nil {
		return err
	}
	printPrettyJSON(raw)
	return nil
}
