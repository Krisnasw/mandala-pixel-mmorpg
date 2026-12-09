# Infrastructure

## Local server (`server.mjs`)

Zero-dependency Node HTTP server.

| Env var | Default | Meaning |
|---------|---------|---------|
| `PORT` | `8080` | Local listen port. |
| `UPSTREAM` | `https://playmythlore.com` | Backend base URL for `/api/*` and `/ws`. `http:` and `https:` both work. |

Request routing:

1. `/api/*` → proxied to `UPSTREAM` with `Host` rewritten and `accept-encoding` dropped (identity body, piped as-is).
2. WebSocket upgrade on `/ws` → upstream upgrade with `Origin` set to the upstream origin and extensions stripped;
   after `101`, both sockets are piped raw. Any other upgrade path is rejected.
3. Everything else → static file from `site/` (`/` → `index.html`), `cache-control: no-cache`.
   Paths escaping `site/` return 403; missing files 404.

## Environments

| Environment | Client | Backend |
|-------------|--------|---------|
| Local | `node server.mjs` | `UPSTREAM` (production by default) |
| Local + local backend | `UPSTREAM=http://localhost:<port> node server.mjs` | your backend |
| Production | https://playmythlore.com | same origin |

> Default `UPSTREAM` is production: actions you take locally (create/delete characters, settings) are real.

## Deployment

Not defined in this repo yet. The served artifact is the static `site/` tree; any static host works if `/api/*`
and `/ws` are routed to the backend on the same origin (the client uses absolute same-origin paths).
`site/robots.txt` disallows all crawling.

## Caching

- Local server sends `no-cache` for every file.
- In production the service worker caches `/ref/*` art per build; audio files carry a `v` hash in
  `audio/manifest.json` for cache busting.
