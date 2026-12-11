# AGENTS.md

Instructions for AI coding agents working in this repo. Tool-specific files (`CLAUDE.md`, `.claude/`) build on this one.

## Project

Mandala - Realm of Conquest browser MMORPG. `apps/client/` is the client (served by `apps/client/server.mjs`, which proxies `/api/*`
and `/ws` to `UPSTREAM`); `apps/backend/` is the Go backend (HTTP API, realtime world, Postgres). Read before changing code:

- [docs/architecture.md](docs/architecture.md)
- [docs/protocol.md](docs/protocol.md)
- [docs/infra.md](docs/infra.md)
- [docs/code-guide.md](docs/code-guide.md)
- [docs/roadmap.md](docs/roadmap.md)

## Commands

```sh
apps/backend/scripts/devdb.sh start          # local Postgres on :5440 (no Docker; data in apps/backend/.pgdata)
go -C apps/backend run ./cmd/server          # backend on :8081 (migrates DATABASE_URL on start)
go -C apps/backend test ./...                # backend tests (add -race; TEST_DATABASE_URL=postgres://mandala@127.0.0.1:5440/postgres?sslmode=disable for repository tests)
go -C apps/backend vet ./...
npm --prefix apps/client install             # once: install esbuild (dev-only) for the client build
node apps/client/scripts/build.mjs           # build src/app.js -> minified site/app/app.js (esbuild)
node apps/client/server.mjs                  # client on :8080 against UPSTREAM (default localhost:8081)
node apps/client/scripts/check-site.mjs      # every file the client references exists in site/
node tools/smoke-combat.mjs                  # e2e bot: walk to a monster, kill it, EXP saved (needs both servers)
node tools/smoke-play.mjs                    # e2e in headless chromium: create, play, walk, chat
node tools/smoke-travel.mjs                  # e2e bot: walk through a portal into Starfields, zone saved (local DB only)
node tools/extract-data.mjs                  # regenerate apps/backend/data/game.json from the client bundle
```

In this environment `go` may be shadowed by a broken gvm shell function; call `/usr/bin/go` and use `go -C <dir>`
instead of `cd` (the gvm `cd` hook can abort the command).

## Rules

- `apps/client/src/` is the source; `apps/client/site/` is served (generated); `capture/` is read-only reference.
  Edit `src/`, then run `node apps/client/scripts/build.mjs`; never hand-edit the minified `site/app/app.js`.
- `app.js` files are 4-9 MB: search with `grep`/`rg`, read by line range; never load whole.
- Game data the client already defines (maps, monsters, spawns, stats, EXP) comes from `game.json` via
  `tools/extract-data.mjs`. Never hand-copy it into Go.
- Default `UPSTREAM` is the local backend. With `UPSTREAM` set to production, don't create/delete characters or
  change account data without the user's say-so.
- Never commit secrets, cookies, captured auth tokens, `*.db` files or `.pgdata/`.
- Every user-visible change adds a changeset: [.agents/workflows/changeset.md](.agents/workflows/changeset.md).
- Update `docs/` in the same change that makes them outdated.

## Workflows

| Workflow | File |
|----------|------|
| Run and verify locally | [.agents/workflows/local-dev.md](.agents/workflows/local-dev.md) |
| Add a changeset | [.agents/workflows/changeset.md](.agents/workflows/changeset.md) |
| Cut a release | [.agents/workflows/release.md](.agents/workflows/release.md) |
