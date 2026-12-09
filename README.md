# MYTH LORE — web client

Browser client for **MYTH LORE**, a fantasy MMORPG (seven class stages, runes, world bosses, dungeons, guilds, pets),
plus a zero-dependency local dev server that serves the client and proxies the game backend.

## Quick start

Requirements: Node.js 20+ (developed on 26). No `npm install`; the server uses only `node:` built-ins.

```sh
node server.mjs                                   # http://127.0.0.1:8080, backend = https://playmythlore.com
PORT=3000 UPSTREAM=http://localhost:9000 node server.mjs   # custom port / backend
```

Open the printed URL. Accounts, characters and the world come from the `UPSTREAM` backend.

## Repository layout

| Path | What it is |
|------|------------|
| `server.mjs` | Local server: static files from `site/`, `/api/*` HTTP proxy, `/ws` WebSocket relay. |
| `site/` | The client that is served: `index.html`, `app/app.js` (bundle), `audio/`, `ref/` (sprites), PWA manifest. |
| `src/` | Readable (beautified) copies of `app.js`, `heroworker.js`, `clock.js`. |
| `capture/` | Reference snapshot of a production build (bundle, sourcemap, service worker, screenshots). Read-only. |
| `scripts/check-site.mjs` | Fails if `site/` misses a file the client references or a worker drifts from `src/`. |
| `docs/` | Architecture, infrastructure and code guide. |
| `.changes/unreleased/` | One file per user-facing change; collected into `CHANGELOG.md` at release. |
| `AGENTS.md`, `.agents/` | Instructions and workflows for AI coding agents (tool-agnostic). |
| `CLAUDE.md`, `.claude/` | Claude Code entry point, slash commands and subagents. |

## Documentation

- [Architecture](docs/architecture.md) — client modules, workers, network protocol, assets.
- [Infrastructure](docs/infra.md) — local server, proxying, environments, deployment.
- [Code guide](docs/code-guide.md) — conventions for editing this repo.
- [Changelog process](.changes/README.md)

## Known gaps

See [docs/architecture.md#known-gaps](docs/architecture.md#known-gaps).
