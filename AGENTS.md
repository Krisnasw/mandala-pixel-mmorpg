# AGENTS.md

Instructions for AI coding agents working in this repo. Tool-specific files (`CLAUDE.md`, `.claude/`) build on this one.

## Project

MYTH LORE browser MMORPG client + zero-dependency local server (`server.mjs`) that serves `site/` and proxies
`/api/*` and `/ws` to `UPSTREAM`. Read before changing code:

- [docs/architecture.md](docs/architecture.md)
- [docs/infra.md](docs/infra.md)
- [docs/code-guide.md](docs/code-guide.md)

## Commands

```sh
node scripts/dev-backend.mjs          # in-memory dev backend on :8081 (login, characters, town: walk + chat)
node scripts/smoke-play.mjs           # headless e2e against :8080 (needs chromium + both servers)
node server.mjs                       # run locally on :8080 against local backend (localhost:8081)
node --check server.mjs               # syntax check
node scripts/check-site.mjs           # every file the client references exists in site/
```

There is no test suite or build step yet; run `scripts/check-site.mjs` after touching `site/` or `src/`.

## Rules

- `site/` is served; `src/` is the readable copy; `capture/` is read-only reference. Keep `src/` and `site/` in sync.
- `site/app/app.js` and `src/app.js` are ~9 MB: search with `grep`/`rg`, read by line range; never load whole.
- Default `UPSTREAM` is a local backend (`http://localhost:8081`). With `UPSTREAM` set to production, don't
  create/delete characters or change account data without the user's say-so.
- Never commit secrets, cookies or captured auth tokens.
- Every user-visible change adds a changeset: [.agents/workflows/changeset.md](.agents/workflows/changeset.md).
- Update `docs/` in the same change that makes them outdated.

## Workflows

| Workflow | File |
|----------|------|
| Run and verify locally | [.agents/workflows/local-dev.md](.agents/workflows/local-dev.md) |
| Add a changeset | [.agents/workflows/changeset.md](.agents/workflows/changeset.md) |
| Cut a release | [.agents/workflows/release.md](.agents/workflows/release.md) |
