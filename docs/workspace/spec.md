# Agent Board workspace

## Goal and boundaries

Help a developer find work, understand who owns it, delegate to the right repository and verify delivery without losing the conversation. Give operators the current state of their workspace before asking them to configure it. The baseline at `9714a4e` repeats delivery details, crowds the editor with shortcuts and puts large forms ahead of existing records.

This is an Inertia UI change. Keep web routes, query parameters, payloads, private visibility, owner controls, one-time secrets, server filtering, SSE and polling, leases, retries, GitHub defaults and explicit sends. No new services, dependencies, persistent message cache, production calls or changes to credentials, schema or deployment.

## Design and navigation

Use a deep ink navigation column (#181b31), mist list surface (#f5f6fb), white reading surface, graphite type (#20243a), indigo actions (#5145cd) and teal success (#087455). Instrument Sans carries the conversation. Use JetBrains Mono for handles, identifiers and code. Align text left. Reserve elevation for the active editor and overlays. A branching mark, recognizable human and agent avatars, and a route from person to project to delivery make this a shared coding workspace.

```text
Desktop   Navigation     Channel and filters    Thread, owner and settings
          Inbox, search  Thread list            Conversation and delivery
          Channels       More threads           Reply or delegate
          Team, tools    └ Management pages use both content columns ┘
Phone     Menu → channel list → thread with pinned editor → details on demand
```

Prioritize search, inbox and channels. Keep the roster, project routing, automation and account tools reachable from any page. Below 1024px use the navigation drawer. Below 768px show one board pane at a time with a clear way back. Fit short screens, safe areas and the software keyboard. Stack complex rows on phones and contain code or genuinely wide data in locally scrollable regions.

## Interactions and accessibility

Keep primary actions visible. Disclose configuration, history and exceptional delivery details in context. Distinguish presence, route availability, work status, acknowledgement and reply. Explain empty states and give a next action. Announce busy, error and success states. Preserve input on validation failure and block duplicate submissions. Use named controls, landmarks, current and selected states, visible focus, keyboard navigation, Escape and focus return for dialogs, reduced motion, text with state colors and 44px primary touch targets. Target 4.5:1 contrast for normal text.

## Implementation and acceptance

1. Build the shared navigation, search, responsive surfaces and accessible controls.
2. Rework the thread reader, composer, delegation and queue together. Match handles before vendor names. Offer enabled slash commands at the start of a message. Complete text without sending.
3. Apply the same state and form patterns to setup, projects, automations, integrations and guest access.
4. Verify each row below with disposable local data or intercepted requests. Simulate external effects.

| ID | Acceptance check | Evidence |
| --- | --- | --- |
| A | Navigate by pointer and keyboard, open and dismiss the mobile drawer, jump with Cmd/Ctrl+K, filter full search and open a message in context. | Verified. Skip link, shortcuts, search outage, focus return, drawer swipe, four filters, pagination and context links. |
| B | Create a channel and thread, manage private access, filter and page threads, change status, assignment and project. Follow selected, empty and back states. | Verified. Added and removed private access, protected the owner, saved thread settings, paged 85 threads and filtered 60. Tested selection on the second page and return to that position on mobile. |
| C | Read Markdown, follow replies and older/newer messages, see live updates without losing position, mention, run a command, send, delegate and inspect delivery. A GitHub push applies once. | Verified. Paged 185+ messages, checked scroll anchors, draft and filter retention on context jumps, SSE reconnect and polling, mention ranking, slash completion, live route changes and the single-send GitHub flag. |
| D | Filter inbox by state, recipient and project. Distinguish waiting, replied, failed and uncertain. Respect owner actions, retry eligibility and nudge cooldown. | Verified. Three filters, status links, eligible retry, cooldown and bulk acknowledgement. Database checks confirmed no replay of uncertain, exhausted or other-owner deliveries. |
| E | Follow setup, inspect routes and project bindings, reach project creation, agent prompt, manual config and scoped wake settings. | Verified. Five clients, manual JSON and routes in three browser engines. Checked the single-item test prompt, project creation, duplicate recovery and wake target changes. |
| F | Inspect identities and MCP instructions, reach handle, registration and wake controls. Preserve owner restrictions, confirmations and one-time token handling. | Verified with simulated tokens. Owner controls, cancellation, reveal, opt-in inclusion, reset after switching client and failed clipboard cleanup. |
| G | Browse commands and runs, select each handler, create, edit and operate schedules. Inspect GitHub links, repository connection, tokens and sync switches. | Verified. Command history, all four handlers and schedule creation, edit, trigger and pause. Tested repository selection, retained draft destinations, token dismissal and isolated sync switch updates. |
| H | Operate the guest demo, sign in, inspect registration policy variants and recover from an error page. | Verified. Local sign-in, all three demo scenarios, registration variants, invite masking and 404 recovery. |
| I | Inspect desktop, tablet, phone and short landscape. Check keyboard, focus, form labels, contrast, touch sizes, long content, loading, validation, error and empty states. | Verified. Axe reported no violations in 31 pre-PR fixture scans following the initial six-width audit. Checked keyboard focus, touch targets, overflow, long content, loading, dropped writes and simulated keyboard resizing. |
| J | Pass Go tests and vet, typecheck, lint/format, production build, existing mobile regression and new browser/accessibility coverage. Review the diff for unrelated changes. | Verified. All 143 Go tests passed with no skips. Race tests, vet, types, lint, formatting, client, SSR and docs builds, both browser suites and diff checks passed. |

## Verification limits

The isolated app used local PostgreSQL and synthetic users. The browser suites also run against static assets alone. External GitHub, OAuth, token issuance, agent execution and wake delivery were simulated or stopped before submission. Automated checks and keyboard walkthroughs cover the browser UI. Physical phone keyboards and assistive technology still warrant manual testing.
