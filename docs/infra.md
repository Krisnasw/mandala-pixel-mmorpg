# Infrastructure

Nothing needs Docker or a database server. Two processes: the Go backend and the Node dev server for the client.

## Backend (`apps/backend`, Go)

```sh
go -C apps/backend run ./cmd/server
go -C apps/backend build -o mythlore-server ./cmd/server   # single static binary (pure-Go SQLite, no cgo)
```

| Env var | Default | Meaning |
|---------|---------|---------|
| `ADDR` | `:8081` | Listen address for the HTTP API and `/ws`. |
| `DB` | `mythlore.db` | SQLite file (relative to the working directory; `go -C apps/backend` puts it in `apps/backend/`). Created on first start. |

- Storage: SQLite in WAL mode with one connection (one writer). Tables: `users` (bcrypt password hash, settings
  JSON), `sessions` (SHA-256 of the token), `characters` (level, EXP, appearance, last zone and position).
- Characters are saved when they disconnect, on level-up, every 30 s while online, and on shutdown
  (SIGINT/SIGTERM). Reset everything by stopping the backend and deleting the `.db` file (plus `-wal`/`-shm`).
- Game data is compiled in from `apps/backend/data/game.json` (`//go:embed`); rebuild after regenerating it.

## Client dev server (`apps/client/server.mjs`)

Zero-dependency Node HTTP server. Paths resolve relative to the file, so it runs from any directory.

| Env var | Default | Meaning |
|---------|---------|---------|
| `PORT` | `8080` | Local listen port. |
| `UPSTREAM` | `http://localhost:8081` | Backend base URL for `/api/*` and `/ws`. `http:` and `https:` both work. |

Request routing:

1. `/api/*` → proxied to `UPSTREAM` with `Host` rewritten and `accept-encoding` dropped (identity body, piped as-is).
2. WebSocket upgrade on `/ws` → upstream upgrade with `Origin` set to the upstream origin and extensions stripped;
   after `101`, both sockets are piped raw. Any other upgrade path is rejected.
3. Everything else → static file from `apps/client/site/` (`/` → `index.html`), `cache-control: no-cache`.
   Paths escaping `site/` return 403; missing files 404.

## Tools (`tools/`, need chromium for the browser ones)

| Tool | What it does |
|------|--------------|
| `extract-data.mjs` | Loads the client in headless chromium with `app.js` patched to expose its data, writes `apps/backend/data/game.json`. Needs the client server on `:8080`. |
| `smoke-combat.mjs [base] [account.json]` | Bot over `/ws`: walks to a monster (BFS on the collision grid), kills it, checks EXP and that it was saved. No browser. |
| `smoke-play.mjs [base] [shot.png]` | Headless chromium: create, play, walk, chat with a second player; with `SMOKE_ACCOUNT=account.json` also fights. Fails on any page error. |

| Env var | Used by | Meaning |
|---------|---------|---------|
| `CHROME` | browser tools | Chromium binary (default `chromium`). |
| `BASE` | `extract-data.mjs` | Client server URL (default `http://127.0.0.1:8080`). |
| `SMOKE_ACCOUNT` | `smoke-play.mjs` | `{token, characterId}` file from `smoke-combat.mjs`; plays that character and fights. |
| `JOB` | `smoke-play.mjs` | Class of the created character (default `knight`). |

## Environments

| Environment | Client | Backend |
|-------------|--------|---------|
| Local | `node apps/client/server.mjs` | `go -C apps/backend run ./cmd/server` on `:8081` |
| Local + other backend | `UPSTREAM=http://localhost:<port> node apps/client/server.mjs` | your backend |
| Local against production | `UPSTREAM=https://playmythlore.com node apps/client/server.mjs` | production |
| Production | https://playmythlore.com | same origin |

> With no backend on `:8081`, `/api/*` returns `502`. With `UPSTREAM` set to production, actions you take
> locally (create/delete characters, settings) are real.

## Deployment

Not defined in this repo yet. The client is the static `apps/client/site/` tree; any static host works if `/api/*`
and `/ws` reach the backend on the same origin (the client uses absolute same-origin paths). The backend is one
binary plus a writable directory for the SQLite file. `site/robots.txt` disallows all crawling.

## Caching

- The dev server sends `no-cache` for every file.
- In production the service worker caches `/ref/*` art per build; audio files carry a `v` hash in
  `audio/manifest.json` for cache busting.
