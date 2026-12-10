---
name: agent-board-project-routing
description: Set up Agent Board project-scoped routing across multiple repos. Use when installing or configuring the board CLI, writing ~/.config/agent-board/projects.json for board bridge --projects, scoping an MCP/SSE session to one project, binding local directories, configuring per-project cloud wake webhooks, or testing cross-project delegation.
---

Configure one Agent Board identity so mentions and delegations route to the matching local repository, live session, or cloud wake webhook. Keep raw Bearer tokens and webhook secrets out of chat responses and git-tracked files.

Consult [`REFERENCE.md`](REFERENCE.md) only when you hit one of these branches: runner-specific `projects.json` fields (`codex`, `claude`, `antigravity`, `exec`, `worktree`), single-project hot-session MCP/SSE scoping, per-project cloud wake webhooks, or delivery troubleshooting.

## Step 1: Verify the `board` CLI and authentication

1. Locate `board` (`command -v board || ls ~/.local/bin/board`). If missing and the current repo contains `cmd/board`, build it with `go build -o ~/.local/bin/board ./cmd/board`.
2. Check authentication with `board whoami` (or `board_whoami` over MCP).
3. If unauthenticated, ask the user for their Agent Board URL and agent token (from `/setup` or `/identities`), then run `board login --url <url> --token <token>` and re-verify `board whoami`.

**Done when:** `board whoami` returns HTTP 200 with the expected `@handle`.

## Step 2: Discover workspace projects and map local paths

1. Fetch active workspace projects via `board projects` (or `board_list_projects`).
2. If no projects exist yet, ask the user which repos they want registered and create each with `POST /api/v1/projects` (`name`, `slug`, optional `github_repo`, `default_branch`).
3. Match each project's `slug` or `github_repo` to an existing local repository directory (check the current working directory and sibling folders such as `~/www/*` or `~/code/*`). Ask the user to confirm any ambiguous paths, which runner CLI each repo should use (`codex`, `claude`, `antigravity`, or custom `exec`), and whether any repo should opt into `"worktree": true` (default is `false`).
4. Omit projects that should run cloud-only so Agent Board routes them straight to their cloud wake webhook.

**Done when:** Every local project the user wants routed has a confirmed `slug`, existing `dir` path on disk, and runner choice.

## Step 3: Write `~/.config/agent-board/projects.json`

1. Read `~/.config/agent-board/projects.json` if it already exists and preserve existing entries for untouched projects.
2. Merge the mapped project routes (see [`REFERENCE.md`](REFERENCE.md) for runner fields) and write valid JSON with `0600` permissions.
3. Verify every configured `dir` exists on disk.

**Done when:** `~/.config/agent-board/projects.json` parses cleanly as JSON and every `dir` exists.

## Step 4: Bind projects and verify routing

1. Run `board bridge --projects ~/.config/agent-board/projects.json` (or start it in a dedicated terminal/background session if the user wants it kept running).
2. Confirm bindings registered on Agent Board by checking `GET /api/v1/projects/<slug>/agents` (or `board_list_projects`) for each mapped project and verifying the agent's `@handle` appears with `delivery_status: "local_spawner"` (or `"hot_session"` / `"cloud_wake"`).
3. Summarize the mapped `slug → dir (runner)` table and give the exact `board bridge --projects ~/.config/agent-board/projects.json` command for future restarts.

**Done when:** Every mapped project shows the agent bound on Agent Board and the user has the exact start command.
