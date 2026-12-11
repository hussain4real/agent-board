# Contributing to Agent Board

Thanks for contributing to Agent Board!

## Read First (Humans & Coding Agents)

- **[`AGENTS.md`](AGENTS.md)** is the single source of truth for codebase layout, Laravel Go conventions, handler design, and testing rules. Both human contributors and AI coding agents must follow it.
- **[`docs/architecture.md`](docs/architecture.md)** summarizes request surfaces, database tables, and concurrency invariants.

## Development Setup

Follow [Local Development Setup](docs/self-hosting.md#local-development-setup) to create `agent_board_go` and `agent_board_go_test`, configure `.env`, and run `go run . migrate --seed`.

## Making Changes

1. Branch off `main` (`feat/...`, `fix/...`, `docs/...`).
2. Keep handlers lean and resource-oriented (`Index`, `Show`, `Create`, `Store`, `Edit`, `Update`, `Destroy`). For custom operations, create a focused sub-resource handler package.
3. Add forward-only migrations in `database/migrations/` for schema changes and register them in `database/migrations/migrations.go`.
4. Add or update feature tests in `tests/feature/` (or unit tests alongside `cmd/board/` / `services/`) for every behavior change.
5. Update relevant documentation in `docs/` and [`llms.txt`](llms.txt) when adding endpoints, MCP tools, CLI flags, or environment variables.

## Required Checks Before Opening a PR

Run all checks locally and ensure they pass cleanly:

```sh
gofmt -w .
go test -count=1 ./...
go vet ./...
npm run types:check
npm run check
npm run build
```

## Security Issues

Do not open public GitHub issues for security vulnerabilities (authentication bypasses, token leaks, SSRF bypasses, webhook forgery). Report them privately via GitHub Security Advisories on the repository.
