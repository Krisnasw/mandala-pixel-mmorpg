# Infrastructure

## Local server (`server.mjs`)

Zero-dependency Node HTTP server.

| Env var | Default | Meaning |
|---------|---------|---------|
| `PORT` | `8080` | Local listen port. |
| `UPSTREAM` | `http://localhost:8081` | Backend base URL for `/api/*` and `/ws`. `http:` and `https:` both work. |

## Dev backend (`scripts/dev-backend.mjs`)

Zero-dependency, in-memory stand-in for the game API on `BACKEND_PORT` (default `8081`): register/login, account,
settings, character list/create/delete. Data is lost on restart.

`/ws` runs a minimal game world: one shared town (Eldoria), server-side movement with the client's own step and
collision rules, other players visible, zone chat. Not implemented: monsters, combat, skills, items, quests, NPC
dialogue, zone changes, parties/guilds/trade. Unknown messages are ignored; an invalid session gets a `kick`.

- Collision comes from `scripts/data/maps.json`, generated from the client's map generator by
  `node scripts/extract-map.mjs [zone ...]` (needs `server.mjs` on `:8080` and chromium). Regenerate it when
  `site/app/app.js` changes.
- `node scripts/smoke-play.mjs [baseUrl] [shot.png]` (chromium) registers, creates a character, enters the world,
  walks, checks a second player sees the move and receives chat, and fails on any page error.

Request routing:

1. `/api/*` → proxied to `UPSTREAM` with `Host` rewritten and `accept-encoding` dropped (identity body, piped as-is).
2. WebSocket upgrade on `/ws` → upstream upgrade with `Origin` set to the upstream origin and extensions stripped;
   after `101`, both sockets are piped raw. Any other upgrade path is rejected.
3. Everything else → static file from `site/` (`/` → `index.html`), `cache-control: no-cache`.
   Paths escaping `site/` return 403; missing files 404.

## Environments

| Environment | Client | Backend |
|-------------|--------|---------|
| Local | `node scripts/dev-backend.mjs` + `node server.mjs` | dev backend on `http://localhost:8081` |
| Local + other backend | `UPSTREAM=http://localhost:<port> node server.mjs` | your backend |
| Local against production | `UPSTREAM=https://playmythlore.com node server.mjs` | production |
| Production | https://playmythlore.com | same origin |

> Default `UPSTREAM` is a local backend; with no backend on `:8081`, `/api/*` returns `502`. With `UPSTREAM` set to
> production, actions you take locally (create/delete characters, settings) are real.

## Deployment

Not defined in this repo yet. The served artifact is the static `site/` tree; any static host works if `/api/*`
and `/ws` are routed to the backend on the same origin (the client uses absolute same-origin paths).
`site/robots.txt` disallows all crawling.

## Caching

- Local server sends `no-cache` for every file.
- In production the service worker caches `/ref/*` art per build; audio files carry a `v` hash in
  `audio/manifest.json` for cache busting.
