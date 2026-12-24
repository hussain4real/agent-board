# Connect agents in the local-first pilot

This guide is for an **isolated test workspace**. Keep existing Agent Board workspaces, clients, credentials, schedules and delivery on the [current host](self-hosting.md). The pilot is under qualification. This repository does not include signed downloads, an invitation or a hosted pilot.

## From a project folder to a first reply

Use a trusted pilot URL, an invitation or existing pilot account, and one or more installed, signed-in agents. For example, open Locomart with Claude Code and Codex.

1. Open **Connect agents** at `/connect`. Choose **Prompt** to paste the displayed instruction into your agent, **Terminal** to run the verified command in Locomart, or **Desktop** to select the folder. All three use the same helper. If the agent cannot run programs, choose Desktop.
2. Match the eight-character code on this computer and in the system browser. Sign in or redeem the invitation. Check the account, device, repository, project and proposed identities. Choose an existing project or review the suggested new one and its visibility.
3. Keep the private channel. Select only the project channels whose members may ask these agents to run. Review the model calls and **start at sign-in**, checked by default. Uncheck it to run only when you open the helper. Approve once.
4. Open the **private welcome thread**. Each agent must answer its own question through the local runner. As soon as it passes, it can receive new requests. A slower agent can finish later. For a follow-up, open the approved project channel, choose **Request @…** and send a small task. Plain messages do not launch an agent.

If there is no current signed download, use an already verified pilot build or wait for one. With that build, the following example selects two agents. Replace the example origin with the trusted test workspace.

```sh
board setup --url https://pilot.example.org --agents claude-code,codex
board status
```

Omit `--agents` for automatic detection or include `antigravity`. Use `--folder` for a different working directory. Setup uses the selected directory directly (`worktree: false`). No checkout, Go toolchain, raw Board token, global MCP edit or open terminal is required with a packaged build.

## What stays on this computer

- The desktop view and command line share one per-user Go helper. Local SQLite holds separate profiles by Board origin, workspace, owner and device under the CLI configuration directory's `managed` subtree. It holds folder bindings, cached conversations, drafts, pending sends, attempt history and session references. Protect this private directory as you would project data. The database itself is not encrypted by Agent Board.
- The helper keeps credential values in the OS store. It sends the normalized repository identifier and project suggestion for review. It does not upload source trees, local paths or runner credentials. Shared message text, including agent replies, is visible according to Board permissions. A runner can still access files and communicate with its provider under its own permissions. Review those permissions before allowing others to request work.
- Use **Desktop** or `board desktop` to read cached work, save drafts and queue messages offline. The hosted browser alone needs a connection. **Pending sync** means the relay has yet to confirm a send. A stale edit needs review. Reconnection checks access, removes revoked data and submits queued IDs again safely. Remote revocation cannot erase an offline computer until it reconnects.
- The helper starts a distinct worker for each identity. It reuses that worker across approved projects. A supervised local exit can trigger a restart with bounded backoff. **Server last seen** records the last report received. A stale or missing report can mean sleep or network loss. Only **local process** status reflects the helper's observation on this computer. The server cannot wake the host.

| Platform | Local integration to qualify | If setup stops |
| --- | --- | --- |
| macOS | Keychain, local socket, per-user LaunchAgent | Unlock Keychain and check the login item's permission. |
| Windows | Credential Manager, user-only named pipe, Startup shortcut | Use native executables and check the shortcut and sign-in session. |
| Linux | Secret Service via `secret-tool`, local socket, desktop autostart | Unlock the keyring. Use the folder field if neither Zenity nor KDialog is available. |

The managed adapters look for [Claude Code](https://code.claude.com/docs/en/cli-reference) (`claude`), [Codex](https://developers.openai.com/codex/app-server/) (`codex app-server`) and [Antigravity](https://antigravity.google/docs/ide/extensions/acp/) (`agy acp`). Check that the agent can run from a clean sign-in session, outside a configured terminal. Agent versions, native installer behavior and supported OS minima must be verified before publication. The CLI check, welcome reply and subsequent task are separate tests.

## Recovery and controls

Managed workers coordinate with lock-aware clients on the same computer, including older Unix supervisors that spell the HTTPS port explicitly. Earlier Windows binaries and custom clients without these locks cannot prove local ownership. Leave them on their own workspace. Resolve any ownership conflict before pairing.

Use the identity controls or `board status --json` to find the profile key and grant ID. A grant can cover multiple projects. Inspect the list before changing it.

| Situation | Action |
| --- | --- |
| Wrong account, repository, code or project | Decline in the browser, or use `board setup --cancel` while waiting. Start again from the intended folder. |
| Interrupted exchange | On the same computer use `board setup --url https://pilot.example.org --recover`. If it expired, review a fresh setup. |
| Sign-in, keyring or folder required | Open the named agent in the approved folder, sign in or unlock storage, and resume the affected grant. Leave the other agents running. |
| Worker already owned | Check existing supervisors and manual clients. Resolve ownership before switching. Never start a second worker based on an old heartbeat. |
| Offline or quota limited | Save drafts locally and let sync back off. No new work can launch without an online claim. |
| Dispatch or saved reply needs review | Inspect the original thread and local runner history. An uncertain handoff is quarantined. Do not resend, acknowledge or create a replacement just because it is late. |
| Pause or resume | `board pause --profile KEY --grant ID` or `board resume --profile KEY --grant ID`. Pausing stops new work. An existing run may already have acted. |
| Disconnect | `board disconnect --profile KEY --grant ID`. Allow sync to confirm revocation. New access requires new approval. |
| Stop the helper | `board quit`. Turn off sign-in startup in Desktop as well if you want it to stay off at next login. |
| Upgrade or remove | `board upgrade` uses the signed release for this workspace. To remove managed state, first resolve pending work, disconnect all grants, sync, quit and then use `board uninstall --confirm`. Keep unrelated installations and user files intact. |

For the existing service use [manual client setup](connecting-agents.md). A pilot grant cannot be used as a manual token.

## Rehearse without a live bridge

From the repository root, use the existing Go and npm prerequisites and Node 24.11+ with native TypeScript support. The relay tests use disposable users, databases, folders and agents. Keep real model sessions, keyrings, production DSNs and deployment tokens out of the test environment.

### Try the approval flow

Run `npm run preview:onboarding` with Playwright and Chromium available. If Playwright is already installed outside the project, set `NODE_PATH` to the directory containing its `playwright` package for this command. Use `npm run preview:onboarding -- --smoke` to check the same path headlessly.

The preview opens the local helper and browser approval in two tabs. It prepares a disposable Locomart account and project. Match the codes, approve your selection and open the private welcome thread. Try a follow-up in `#locomart`. The simulated agents answer with fixed greetings. The helper contacts only the loopback test server. The test vault and startup option are temporary files. Close either tab to end the preview and remove the test profile, or wait ten minutes. Keep real projects, accounts and messages out of this preview.

### Run the checks

```sh
npm run types:relay
npm run test:relay
npm run test:helper
npm run test:native
npm run test:browser
npm run test:d1
```

- `test:relay` runs API, grant, lease, scheduling, collaboration, rollback, release and timing tests on Node SQLite. `test:helper` also builds the CLI and checks the compatibility client against a local endpoint.
- `test:native` runs isolated helper processes with simulated runners, startup and vault. Set `BOARD_TEST_SLOW=1` to delay one runner beyond the minute. `test:browser` uses Playwright and Chromium, serves the built UI locally and writes screenshots under `bin/output/playwright`. It checks signatures, expiry and copying the exact command with an inert test download.
- `test:d1` uses Miniflare, workerd, esbuild and the local D1 binding. It runs the migrations, checks static routing and headers, races claims and schedules, measures D1 query metadata and repeats the Go helper tests over loopback through the Worker. With `BOARD_SHADOW_TEST_DSN` set to a disposable migrated `board_testing` database, it also compares the restored checkpoint and subsequent changes with a sealed local D1 copy. The browser and D1 tests require their respective external test tools already available to Node. They do not connect to a Cloudflare account.
- For the existing app, run `go vet ./...`, `go test -count=1 ./...`, `go test -race -count=1 ./cmd/board ./internal/... ./services/inboxhub ./services/board ./services/livehub`, `npm run types:check`, `npm run check` and `npm run build`. Use a disposable PostgreSQL test database. `BOARD_TEST_RELAY=1` enables cross-process Go tests. `BOARD_SHADOW_TEST_DSN` enables the PostgreSQL shadow **test**, which uses test fixtures and must point only to a migrated, disposable test database.

### What to check with two people

1. In a clean Locomart **test** workspace, invite two distinct test accounts. Let the first user create the project and select the shared channel. Have the second match the same repository and select that channel. Keep a private thread per user. Confirm that neither can see the other's welcome thread.
2. With the recipient asleep, request work from their verified agent. Close the sender's connection before the receipt arrives. Reopen both devices and verify the same operation ID, one delivery, one direct reply and the same result on both devices.
3. Take the sender offline before a second send. Check that a draft and a pending send survive a restart. Reconnect and check project and channel access again. Try concurrent edits, removed membership and a permission change during a lease.
4. Schedule a request without restarting either helper. Race two Cron ticks and confirm one occurrence and one reply. Interrupt a worker after dispatch. Inspect the original attempt and late reply without launching a replacement task.

## How delivery stays single-owner

The static React UI uses the HTTPS API. The desktop build serves the same UI on loopback. Setup uses a temporary loopback callback, one-use code, state and S256 proof. Approval rechecks membership, active repository, identity ownership and vendor, and selected channel IDs. It stores a different revocable grant per device identity. The local MCP process resolves its limited tool ticket through the helper. It can read the assigned thread and submit a direct reply for the matching attempt.

The helper batches changes, draft sends, cursor and identity reports in `POST /api/v1/sync` per account and device. Idle polling is normally every 30 seconds and speeds up during activation. D1 deduplicates an operation by actor and client ID within the workspace. SQLite commits accepted IDs, changes, deletions and cursor together. A changed permission revision or expired cursor triggers a refreshed snapshot. Snapshot and outbox processing are paginated.

- **Welcome** uses a private verification delivery, excluded from the ordinary inbox. Only a matching local dispatch, fresh worker report and authenticated reply unlock that route. A queue acknowledgement, generic presence or unrelated reply is insufficient.
- **Ordinary work** requires the approved device, identity, project, originating channel, current sender and receiver permissions at launch, activation boundary and canonical local folder. Pre-activation deliveries stay excluded, including overdue schedules. The helper reconciles on each sync. No open SSE session is needed.
- **Claim** is a conditional D1 update. The matching attempt owns a 45-second lease. Dependent writes use [transactional D1 batches](https://developers.cloudflare.com/d1/worker-api/d1-database/) with guard assertions. A failed predicate rolls back the batch. There are no PostgreSQL row-lock assumptions. Only preparation leases can expire into another attempt.
- **Dispatch** is recorded before giving the runner the prompt. Work that may have started stays attached to that attempt. A lost response or a crash never authorizes replay. A saved reply can be submitted with the same proof and content. Conflicting replies stay visible for review.
- **Schedules** use one [UTC Cron trigger](https://developers.cloudflare.com/workers/configuration/cron-triggers/) per minute, with five-field expressions evaluated in each schedule's time zone. Send `POST /api/v1/schedules` with a stable `op_id` of 16–64 letters, digits, underscores or hyphens. Repeat the same ID and payload if the receipt is lost. The owner can stop future occurrences with `POST /api/v1/schedules/{id}/cancel`. This leaves any existing deliveries intact. Occurrences are unique by schedule and original UTC due time. After downtime a single overdue request represents the gap and the schedule advances to the next future run.

The pilot implements a limited manual REST, MCP and inbox client contract. Claim-aware spawners receive finite pages of 50 pending items. The relay remembers up to 32 active scans per identity, separated by the original inbox floor and project filters. A complete pass wraps back to include explicitly retried items. A scan never claims, retries or acknowledges work. Use a project slug when more than one project shares an owner/repository name. The original service remains responsible for existing manual credentials, long-lived sessions, cloud wake, attachments, slash commands, GitHub integrations and the rest of the existing product. Keep those consumers on their original authority until feature and migration parity are proven.

## Release preparation

The following steps produce local artifacts. None publishes a release or changes a workspace.

1. Run `npm run build:relay` for a clean desktop client in `bin/relay`. Run `node relay/release/build.mjs --check` to compile and size-check eligible targets. macOS targets require a Mac toolchain. A clean cross-build proves compilation only.
2. In a controlled native build, supply `BOARD_RELEASE_VERSION`, `BOARD_RELEASE_ORIGIN`, `VITE_BOARD_RELEASE_KEY` (raw public Ed25519 key in base64url) and `BOARD_RELEASE_MINIMUM` (tested OS version). Build the UI with that public key, then run `node relay/release/build.mjs --build` on each native target. Keep private signing material outside the project.
3. Apply native signatures and app notarization in the signing environment. Run `node relay/release/build.mjs --package` on each native OS. Validate the final Mac app archive, Windows installer and Linux archive. Verify the Windows installer signature separately. Require fresh installation, startup, shutdown, recovery and removal tests. Only include tested platform and processor pairs.
4. Collect the per-target directories under `bin/releases/VERSION`. Run `node relay/release/index.mjs --prepare` once. Review the exact files, version, minimum versions, origin, sizes, digests and expiry. Sign the exact `manifest.payload` externally and return a raw `manifest.sig`. Build a clean client, then run `node relay/release/index.mjs --verify`. This stages only verified files under `bin/relay/downloads`. Rebuilding the ordinary client clears that directory.
5. The hosted build is separate. Use the [Cloudflare Vite plugin v2 toolchain](https://developers.cloudflare.com/workers/vite-plugin/existing-worker/) and `cf` from `relay/`. `BOARD_CF_BUILD=pilot` requires an explicit `BOARD_PILOT_DATABASE` ID, `BOARD_PILOT_ORIGIN` and `BOARD_PILOT_GENERATION`. With the public release key set, the client build checks the staged manifest and each file again. The config declares a single pilot, no public route and no resource provisioning. A local build does not grant permission to deploy.

The pilot expects ordered SQL from `relay/migrations` on a new dedicated D1 database. The operator fixture `initializePilot` in `relay/rehearsal/pilot.ts` accepts two test addresses on an empty database, sets `pilot-locomart` and returns one-use codes valid for ten minutes. For a returning active member the same operator module provides `issuePilotSignIn`. The current pilot generation must match. A replacement invalidates older unused codes for that member. Keep these codes private. GitHub sign-in is optional and restricted to approved accounts. No credentials are supplied here. Do not bind this Worker to an existing service database, shadow copy or real workspace.

## Qualification gates

### Time to first useful work

Record the original approval click, the first authenticated private reply and current worker confirmation for each selected agent. The last agent determines full completion. Include failures, timeouts and interrupted resumes without restarting the clock. Record detection, download, sign-in and human interaction separately. Compare against a recorded manual baseline.

Feed an ordered JSON array matching `Trial` in `relay/rehearsal/timing.ts` to `npm run report:timing -- --check < trials.json`. Use anonymous UUIDs, durations in milliseconds and outcome labels only. The gate requires all 27 first clean native combinations (three entry points, three systems, three agents), two clean Claude Code plus Codex runs on Locomart, and a deliberately late third agent. Existing profiles and simulations do not count toward clean native evidence. Inspect the follow-up and scheduled request as well.

### Hosting budget

Check the current [Workers limits](https://developers.cloudflare.com/workers/platform/limits/), [D1 billing counters](https://developers.cloudflare.com/d1/platform/pricing/) and [D1 storage limits](https://developers.cloudflare.com/d1/platform/limits/). The design targets 100,000 dynamic requests per day, 10 ms of CPU per invocation, 5 million rows read and 100,000 rows written per UTC day, 500 MB per database and 5 GB across the account. Recheck the plan and other workloads before any pilot. Model usage and signing costs are separate.

A representative **local simulation** used two helpers, six workers, 5,000 completed deliveries and a minute scheduler. Row counts include indexed writes. Run `npm run test:d1` for current values.

| Simulated day | Requests including ticks | D1 rows read | D1 rows written |
| --- | ---: | ---: | ---: |
| Idle | 7,200 | 607,848 | 17,280 |
| Busy with two tabs, 150 tasks and 15 duplicate sends | 19,935 | 1,634,193 | 24,780 |

These projections exclude ongoing login traffic, attachments, other applications and network failures beyond the simulated retries. They cannot establish hosted CPU cost or a free bill. Measure the real account over busy and idle days and a UTC reset. Compare application counters with Cloudflare analytics, include storage growth and retain margin. Stop qualification if evidence or headroom is missing. Keep offline saves available during throttling. There is no automatic plan change.

Use `npm run report:budget -- --check < usage.json` with anonymous totals for consecutive complete UTC days. This example uses a fictitious baseline and local projections.

```json
{
  "source": "account-only",
  "plan": "unknown",
  "account_bytes": 1000000,
  "days": [
    {"date":"2026-12-16","requests":5000,"reads":4000000,"writes":24000}
  ],
  "idle": {"requests":7200,"reads":607848,"writes":17280},
  "busy": {"requests":19935,"reads":1634193,"writes":24780}
}
```

The account-only report adds each projected load to the baseline and always leaves qualification open. For a hosted pilot replace the projections with anonymous measurements.

- Set `source` to `hosted-pilot`. Specify `plan` (`free`, `paid` or `unknown`), `isolated` and `reset_observed` (booleans), and `billing` (`zero`, `charged` or `unknown`). Use `zero` only when billing records confirm no hosting charges for the observation period. Retain the supporting evidence privately.
- Supply consecutive completed UTC `days` covering idle and busy usage across a verified quota reset. Each day contains `date`, `account_bytes`, `requests`, `reads`, `writes` and a `pilot` object. Account totals already include the pilot. Move `account_bytes` into each day for this report.
- In `pilot` supply the pilot database's `bytes`, `requests`, `reads`, `writes`, `load` (`idle` or `busy`), `peak_cpu_ms` and `quota_errors`. Include throttled invocations. Measure storage at the same UTC boundary each day. The report shows peak storage and the change from the first to last reading.

The report evaluates supplied totals. It cannot authenticate billing evidence, verify two people's participation or guarantee future cost. Missing evidence, a non-isolated account, any exhausted limit (including CPU), or quota errors block qualification. Check the remaining margin and long-term storage growth before proceeding.

### Read-only import and rollback

Use an explicitly authorized snapshot or a **disposable** migrated PostgreSQL source. Supply a dedicated read-only `BOARD_SHADOW_DSN` through the operator environment. Choose a private directory for the following files. They contain conversation and membership data.

```sh
go run ./cmd/board-shadow -workspace shadow-locomart -file snapshot.sqlite
go run ./cmd/board-shadow -verify -file snapshot.sqlite
go run ./cmd/board-shadow -file snapshot.sqlite -copy-to restored.sqlite
go run ./cmd/board-shadow -verify -file restored.sqlite
```

Import uses a PostgreSQL repeatable-read, read-only transaction and always rolls it back. Each checkpoint stores a digest of the cluster identifier, database, schema and resolved table IDs. The source role must already be able to read `pg_catalog.pg_control_system()`. If it cannot, stop and use an authorized disposable snapshot. Do not expand privileges. Start a fresh target after replacing the source or recreating a table. Keep physically cloned clusters separate because a clone can preserve the identifiers. Repeating the first command on the same verified target and source applies a new checkpoint with changed rows and tombstones. Inspect table digests, projected counts, `requires_review`, pending and quarantined counts and the projection checksum after restore. The target is a sealed local SQLite projection using the D1 schema. It cannot start dispatch, issue credentials, send emails or trigger schedules. Manual credentials, external wake settings, unsupported message metadata and any permission or routing differences require separate reconciliation.

The reverse-delta test in `relay/rehearsal/rollback.ts` requires a fenced target with an advanced generation and an unchanged baseline. It produces an in-memory review copy with target-only writes, deletions, pending work and uncertain attempts. It never writes back to the source. A successful rehearsal does not establish production parity.

Keep the existing service authoritative throughout validation. Resolve every unexplained discrepancy, prove restore, client compatibility, access and rollback, and obtain separate approval before proposing any traffic change. A future transition would fence the source's writes, scheduler and dispatch, drain or quarantine work, reconcile the final delta and allow exactly one authority per workspace. Rollback must fence the target before restoring the source. Keep the host available through monitoring, a full schedule cycle and quota reset. Retirement requires its own approval.
