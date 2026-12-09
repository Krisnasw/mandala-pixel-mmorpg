# AGENTS.md

Instructions for AI coding agents working in this repo. Tool-specific files (`CLAUDE.md`, `.claude/`) build on this one.

## Project

MYTH LORE browser MMORPG. `apps/client/` is the client (served by `apps/client/server.mjs`, which proxies `/api/*`
and `/ws` to `UPSTREAM`); `apps/backend/` is the Go backend (HTTP API, realtime world, SQLite). Read before changing code:

- [docs/architecture.md](docs/architecture.md)
- [docs/protocol.md](docs/protocol.md)
- [docs/infra.md](docs/infra.md)
- [docs/code-guide.md](docs/code-guide.md)
- [docs/roadmap.md](docs/roadmap.md)

## Commands

```sh
go -C apps/backend run ./cmd/server          # backend on :8081 (SQLite in apps/backend/mythlore.db)
go -C apps/backend test ./...                # backend unit tests (add -race for the concurrency check)
go -C apps/backend vet ./...
node apps/client/server.mjs                  # client on :8080 against UPSTREAM (default localhost:8081)
node apps/client/scripts/check-site.mjs      # every file the client references exists in site/
node tools/smoke-combat.mjs                  # e2e bot: walk to a monster, kill it, EXP saved (needs both servers)
node tools/smoke-play.mjs                    # e2e in headless chromium: create, play, walk, chat
node tools/extract-data.mjs                  # regenerate apps/backend/data/game.json from the client bundle
```

In this environment `go` may be shadowed by a broken gvm shell function; call `/usr/bin/go` and use `go -C <dir>`
instead of `cd` (the gvm `cd` hook can abort the command).

## Rules

- `apps/client/site/` is served; `apps/client/src/` is the readable copy; `capture/` is read-only reference.
  Keep `src/` and `site/` in sync.
- `app.js` files are 4-9 MB: search with `grep`/`rg`, read by line range; never load whole.
- Game data the client already defines (maps, monsters, spawns, stats, EXP) comes from `game.json` via
  `tools/extract-data.mjs`. Never hand-copy it into Go.
- Default `UPSTREAM` is the local backend. With `UPSTREAM` set to production, don't create/delete characters or
  change account data without the user's say-so.
- Never commit secrets, cookies, captured auth tokens or `*.db` files.
- Every user-visible change adds a changeset: [.agents/workflows/changeset.md](.agents/workflows/changeset.md).
- Update `docs/` in the same change that makes them outdated.

## Workflows

| Workflow | File |
|----------|------|
| Run and verify locally | [.agents/workflows/local-dev.md](.agents/workflows/local-dev.md) |
| Add a changeset | [.agents/workflows/changeset.md](.agents/workflows/changeset.md) |
| Cut a release | [.agents/workflows/release.md](.agents/workflows/release.md) |
