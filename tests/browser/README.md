# Workspace browser checks

These scripts use the local production build and synthetic Inertia pages in a fresh browser context. They intercept app requests, including writes and external integrations. No account, worker or database is needed.

Use the existing Playwright CLI and a Chromium browser. Build the frontend, then serve `public/` on loopback. For example, with PHP available locally, run these commands from the repository root.

```sh
npm run build
php -S 127.0.0.1:18923 -t public
```

Use a second terminal in the same directory. The manifest provides a local origin even on a static server.

```sh
playwright-cli -s=board-ui open http://127.0.0.1:18923/build/manifest.json --browser=chrome
playwright-cli -s=board-ui run-code --filename tests/browser/mobile-composer.js
playwright-cli -s=board-ui run-code --filename tests/browser/workspace.js
playwright-cli -s=board-ui run-code --filename tests/browser/bridge-presence.js
playwright-cli -s=board-ui close
```

Check that each script prints a **Passed** result. The CLI can display a browser error even if its process exits successfully. Stop the static server when finished.

- `mobile-composer.js` checks swipe versus tap, draft resizing and the one-message GitHub flag.
- `bridge-presence.js` checks per-agent heartbeat freshness, polling, mobile layout and one-time token visibility.
- `workspace.js` checks keyboard and touch navigation, focus return, screen sizes, software keyboard simulation, accessible labels and targets, command and mention completion, validation and transport failures, queue permissions, token handling, routing, GitHub policy and guest flows. It also exercises selection beyond page one, drafts across message jumps, changes to a delegation target during a live refresh, and single-setting GitHub updates. In Firefox and WebKit it uses the drawer’s close button in place of Chromium’s touch-swipe simulation.

For a release review, also exercise the [workspace acceptance checks](../../docs/workspace/spec.md) on a disposable local database. These fixture scripts cannot prove database persistence, server permissions, live SSE delivery or external integration behavior.
