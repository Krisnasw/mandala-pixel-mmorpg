# Mandala - Realm of Conquest

Browser client and Go backend for **Mandala - Realm of Conquest**, a fantasy MMORPG (seven class stages, runes, world bosses,
dungeons, guilds, pets).

## Quick start

Requirements: Go 1.25+, Node.js 20+ (developed on Go 1.27 and Node 26), and chromium for the headless checks.
No Docker: the backend keeps its data in a private Postgres cluster that `apps/backend/scripts/devdb.sh` runs
from the system's Postgres binaries (port 5440, data in `apps/backend/.pgdata`).

```sh
apps/backend/scripts/devdb.sh start                # local Postgres on 127.0.0.1:5440 (once per boot)
go -C apps/backend run ./cmd/server               # backend on :8081, migrates the database on start
node apps/client/server.mjs                       # client on http://127.0.0.1:8080, proxies to :8081
```

Open http://127.0.0.1:8080, register, create a character and press Play.

```sh
UPSTREAM=https://playmythlore.com node apps/client/server.mjs   # client against production (real accounts)
PORT=3000 UPSTREAM=http://localhost:9100 node apps/client/server.mjs
```

## Repository layout

| Path | What it is |
|------|------------|
| `apps/client/` | The browser client and its dev server. |
| `apps/client/site/` | What is served: `index.html`, `app/app.js` (bundle), workers, `audio/`, `ref/` (sprites), PWA manifest. |
| `apps/client/src/` | Readable (beautified) copies of `app.js`, `heroworker.js`, `clock.js`. |
| `apps/client/server.mjs` | Dev server: static files from `site/`, `/api/*` proxy and `/ws` relay to `UPSTREAM`. |
| `apps/client/scripts/check-site.mjs` | Fails if `site/` misses a file the client references or a worker drifts from `src/`. |
| `apps/backend/` | Go backend: HTTP API, realtime world (`/ws`), Postgres storage; layered handler → usecase → repository. |
| `apps/backend/data/game.json` | Game data exported from the client bundle (zones, monsters, spawns, class stats, EXP curve). |
| `tools/` | `extract-data.mjs` (regenerates `game.json`), `smoke-play.mjs` and `smoke-combat.mjs` (end-to-end checks). |
| `capture/` | Reference snapshot of a production build (bundle, sourcemap, service worker, screenshots). Read-only. |
| `docs/` | Architecture, protocol, infrastructure, roadmap and code guide. |
| `.changes/unreleased/` | One file per user-facing change; collected into `CHANGELOG.md` at release. |
| `AGENTS.md`, `.agents/` | Instructions and workflows for AI coding agents (tool-agnostic). |
| `CLAUDE.md`, `.claude/` | Claude Code entry point, slash commands and subagents. |

## Documentation

- [Architecture](docs/architecture.md): client, backend packages, data flow.
- [Protocol](docs/protocol.md): HTTP endpoints and the `/ws` message format.
- [Infrastructure](docs/infra.md): dev servers, env vars, environments, deployment.
- [Roadmap](docs/roadmap.md): what the backend does today and what comes next.
- [Code guide](docs/code-guide.md): conventions for editing this repo.
- [Changelog process](.changes/README.md)

## Known gaps

See [docs/architecture.md#known-gaps](docs/architecture.md#known-gaps) and [docs/roadmap.md](docs/roadmap.md).
