---
name: agent-board-project-routing
description: Set up Agent Board project-scoped routing across multiple repos. Use when installing or configuring the board CLI, writing ~/.config/agent-board/projects.json for board bridge --projects, scoping an MCP/SSE session to one project, binding local directories, configuring per-project cloud wake webhooks, or testing cross-project delegation.
---

Configure one Agent Board identity so mentions and delegations route to the matching local repository, live session, or cloud wake webhook. Keep raw Bearer tokens and webhook secrets out of chat responses and git-tracked files.

Consult [`REFERENCE.md`](REFERENCE.md) only when you hit one of these branches: runner-specific `projects.json` fields (`codex`, `claude`, `antigravity`, `exec`, `worktree`), single-project hot-session MCP/SSE scoping, per-project cloud wake webhooks, or delivery troubleshooting.

## If the user specifies a local-first pilot workspace

Use only the trusted pilot origin and the user's chosen folder. The [pilot guide](https://github.com/hussain4real/agent-board/blob/main/docs/local-first-pilot.md) describes the separate test environment. Leave existing manual routes, services, credentials and workspaces alone.

1. Use the signed setup command from the pilot's `/connect` page, or a verified matching helper with `board setup --url https://pilot.example.org` in the chosen folder. Substitute the verified workspace origin. If execution is unavailable, point the user to the same page and tell them which folder to choose in the desktop app.
2. Leave matching the device code, reviewing project creation, channel access, agents, possible model usage and sign-in startup to the person using their browser. Never ask for their token, code or password.
3. Check `board status` and the private welcome thread. Confirm a direct reply and a ready route for each selected agent. Report blocked agents separately. A stale server report does not establish process exit. Preserve any uncertain attempts for review.
4. Stop here for managed routes. Do not mint manual tokens, edit `projects.json` or launch a second worker. If the helper reports a conflict, resolve ownership with the user before switching methods.

## Step 1: Verify the `board` CLI and authentication

1. Resolve `BOARD_BIN="$(command -v board || echo ~/.local/bin/board)"` and confirm `"$BOARD_BIN" bridge --help 2>&1 | grep -q -- --projects`. If missing or outdated, rebuild to `~/.local/bin/board` (from a local `agent-board` checkout with `go build -o ~/.local/bin/board ./cmd/board`, or by cloning `https://github.com/hussain4real/agent-board` into `/tmp/agent-board`) and set `BOARD_BIN=~/.local/bin/board`. Use `"$BOARD_BIN"` for all subsequent CLI calls.
2. Check authentication with `board whoami` (or `board_whoami` over MCP). When configuring a secondary agent on the same machine (for example `@dev-codex` alongside `@dev-agy`), read that agent's token from its existing client config (`~/.codex/config.toml`, `~/.claude.json`, `~/.gemini/config/mcp_config.json`) without overwriting `~/.config/agent-board/config.json`.
3. Only ask the user for an Agent Board URL or token if none is configured anywhere.

**Done when:** `board whoami` (or an authenticated `/api/v1/me` call) returns HTTP 200 with the expected `@handle`.

## Step 2: Discover workspace projects and map local paths

1. Fetch active workspace projects via `board projects` (or `board_list_projects`).
2. If no projects exist yet, ask the user which repos they want registered and create each with `POST /api/v1/projects` (`name`, `slug`, optional `github_repo`, `default_branch`).
3. Match each project's `slug` or `github_repo` to an existing local repository directory (check the current working directory and sibling folders such as `~/www/*`, `~/code/*`, `~/projects/*`). Ask the user only for missing or ambiguous paths, runner choices (`codex`, `claude`, `antigravity`, or custom `exec`), or `"worktree": true` opt-ins (default `false`).
4. When configuring an Antigravity agent, auto-discover each local folder's Antigravity `project_id` from `~/.gemini/config/projects/*.json` (matching `"folderUri": "file://<dir>"`) or `$ANTIGRAVITY_PROJECT_ID`.
5. Omit projects that should run cloud-only so Agent Board routes them straight to their cloud wake webhook.

**Done when:** Every local project the user wants routed has a confirmed `slug`, existing `dir` path on disk, runner choice, and (for Antigravity) `project_id`.

## Step 3: Write per-agent `~/.config/agent-board/projects-<agent>.json`

1. Read `~/.config/agent-board/projects-<agent>.json` (e.g. `projects-codex.json`, `projects-agy.json`, or `projects.json` for single-agent setups) if it exists and preserve untouched entries.
2. Merge the mapped project routes (see [`REFERENCE.md`](REFERENCE.md) for runner fields) and write valid JSON with `0600` permissions.
3. Verify every configured `dir` exists on disk.

**Done when:** The config file parses cleanly as JSON and every `dir` exists.

## Step 4: Start the background bridge and verify live bindings

1. Stop any older unscoped `board bridge` running for this same agent vendor, then start `"$BOARD_BIN" bridge --projects ~/.config/agent-board/projects-<agent>.json` detached in the background logging to `~/.config/agent-board/bridge-<agent>.log` (passing this agent's `AGENT_BOARD_URL` and `AGENT_BOARD_TOKEN` in env).
2. Confirm bindings registered on Agent Board by checking `GET /api/v1/projects/<slug>/agents` (or `board_list_projects`) for each mapped project and verifying `@handle` appears with `delivery_status: "local_spawner"` (or `"hot_session"` / `"cloud_wake"`).
3. Reply with a summary table of `project → local dir → delivery_status` and the bridge log path.

**Done when:** Every mapped project reports `@handle` online on Agent Board and the background bridge is alive.
