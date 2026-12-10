# Infrastructure

Nothing needs Docker. Three processes: a local Postgres cluster, the Go backend and the Node dev server for the client.

## Backend (`apps/backend`, Go)

Postgres, without Docker: `scripts/devdb.sh` runs a private cluster from the system's Postgres binaries
(`initdb`, `pg_ctl`) in `apps/backend/.pgdata` on `127.0.0.1:5440` with trust auth. It never touches another
Postgres on the machine.

```sh
apps/backend/scripts/devdb.sh start        # once per boot; also: stop | status | reset | psql
go -C apps/backend run ./cmd/server        # applies pending migrations, then serves :8081
go -C apps/backend run ./cmd/migrate       # migrations only
go -C apps/backend build -o mandala-server ./cmd/server   # single static binary (pure-Go pgx, no cgo)
```

| Env var | Default | Meaning |
|---------|---------|---------|
| `ADDR` | `:8081` | Listen address for the HTTP API and `/ws`. |
| `DATABASE_URL` | `postgres://mandala@127.0.0.1:5440/mandala?sslmode=disable` | Postgres connection URL (also read by `cmd/migrate`). |
| `MIGRATE` | `1` | `0` skips applying migrations at start (run `cmd/migrate` from the deploy instead). |
| `BCRYPT_COST` | `10` | bcrypt cost for new password hashes (4-14). |
| `MYTHLORE_ADMINS` | unset | Comma-separated account names made admin each start (they can then use `/ban` and the rest in chat). Without it: `UPDATE account.accounts SET role = 'admin' WHERE lower(username) = 'name';` (roles: `player`, `mod`, `admin`; a moderator is `'mod'`). |
| `TEST_DATABASE_URL` | unset | For `go test`: a role allowed to `CREATE DATABASE`; the repository tests make and drop a throwaway database. Skipped when unset. |
| `PGPORT` | `5440` | `scripts/devdb.sh` only: port of the local cluster. |

- Schema: `account.accounts` (bcrypt hash, settings JSON), `account.sessions` (SHA-256 of the token, never the
  token), `game.characters` (level, EXP, gold, appearance, last zone and position, inventory and equipment as JSON). Migrations are SQL files in
  `internal/database/migrations/`, applied in order under an advisory lock and recorded in
  `public.schema_migrations`. A shipped migration is never edited; a change is a new file.
- Characters are saved on disconnect, on level-up, every 30 s while online and on shutdown (SIGINT/SIGTERM).
  Reset everything with `scripts/devdb.sh reset`.
- Game data is compiled in from `apps/backend/data/game.json` (`//go:embed`); rebuild after regenerating it.
- Sign-in limits per client IP (`cmd/server/handler/limit.go`, in memory, reset on restart): `/api/login` 20 per
  10 minutes, `/api/register` 5 per hour; past that `429` with `retry-after`. The client IP is the peer address, or,
  when the peer is this machine (the dev server, cloudflared), `cf-connecting-ip` then the last `x-forwarded-for` hop.
  A loopback client (local play, smoke tests) is never limited. Only Cloudflare or the dev server should reach the
  backend in production: a direct caller on this machine could set `cf-connecting-ip`.
- `/ws` refuses (`403`) a browser whose `Origin` host differs from `Host`; no `Origin` (bots, smoke tests) is allowed.
  Behind a proxy, keep `Host` as the public name (cloudflared does by default) or check the origin there, as the dev server does.

## Client dev server (`apps/client/server.mjs`)

Zero-dependency Node HTTP server. Paths resolve relative to the file, so it runs from any directory.

| Env var | Default | Meaning |
|---------|---------|---------|
| `PORT` | `8080` | Local listen port. |
| `UPSTREAM` | `http://localhost:8081` | Backend base URL for `/api/*` and `/ws`. `http:` and `https:` both work. |

Request routing:

1. `/api/*` → proxied to `UPSTREAM` with `Host` rewritten and `accept-encoding` dropped (identity body, piped as-is). `x-forwarded-for` gets the caller's address appended (the backend limits sign-in per player IP).
2. WebSocket upgrade on `/ws` → `403` when the page's `Origin` is another host; else upstream upgrade with `Origin` set to the upstream origin and extensions stripped;
   after `101`, both sockets are piped raw. Any other upgrade path is rejected.
3. Everything else → static file from `apps/client/site/` (`/` → `index.html`), `cache-control: no-cache`, except URLs with a `?v=` hash (audio), which are `public, max-age=31536000, immutable`.
   Text files (`.html`, `.js`, `.json`, `.webmanifest`, `.css`) go out brotli (quality 9) when the browser accepts
   it, else gzip (`vary: accept-encoding`); each compressed body is cached in memory per file until its mtime changes.
   Paths escaping `site/` return 403; missing files 404.

## Tools (`tools/`, need chromium for the browser ones)

| Tool | What it does |
|------|--------------|
| `extract-data.mjs` | Loads the client in headless chromium with `app.js` patched to expose its data, writes `apps/backend/data/game.json` (maps, monsters, classes, items, skills, travel) and the test vectors (the client's own answers for items, loot, towns and skill learning) `apps/backend/data/testdata/client_vectors.json`. Needs the client server on `:8080`. |
| `smoke-combat.mjs [base] [account.json]` | Bot over `/ws`: checks the starter weapon, walks to a monster (BFS on the collision grid), kills it, checks EXP, loot, and that EXP, bag and gold were saved. No browser. |
| `smoke-play.mjs [base] [shot.png]` | Headless chromium: create, play, walk, chat with a second player; with `SMOKE_ACCOUNT=account.json` also fights and opens the bag. Fails on any page error. |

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
binary plus a Postgres database (`DATABASE_URL`). `site/robots.txt` disallows all crawling.

## Caching

- The dev server sends `no-cache` for every file except `?v=`-hashed URLs, which the browser keeps.
- Production hosting should compress text files too: `app.js` is ~4 MB raw, ~1.3 MB gzip, ~1.15 MB brotli q9
  (~1.04 MB at q11, worth it when precompressed at build time).
- In production the service worker caches `/ref/*` art per build; audio files carry a `v` hash in
  `audio/manifest.json` for cache busting.
