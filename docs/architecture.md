# Architecture

## Overview

```
Browser ──HTTP──▶ server.mjs ──static──▶ site/
   │                  │
   │  /api/*          └──proxy──▶ UPSTREAM (default https://playmythlore.com)
   └──/ws (WebSocket) ──raw TCP relay──▶ UPSTREAM/ws
```

The client is a single-page app shipped as one bundled script. All game state lives on the backend; the client
renders, plays audio, and sends player input over the WebSocket.

## Client (`site/`)

| File | Role |
|------|------|
| `index.html` | Shell page: meta/PWA tags, all CSS (UI skin), `#root`, loads `/app/app.js`. |
| `app/app.js` | Main bundle (esbuild-style IIFE). UI screens, renderer, input, audio, networking. |
| `heroworker.js` | Web Worker spawned as `new Worker("/heroworker.js")`; off-main-thread hero/sprite work (palette tables). |
| `clock.js` | Web Worker that posts a tick every 50 ms so the game (and auto-hunting) keeps running in hidden tabs. |
| `sw.js` | Service worker (`/sw.js`): offline page + cache-first for `/ref/*` art. |
| `manifest.webmanifest`, `icon-*.png` | Installable PWA metadata. |
| `audio/manifest.json` | Audio index: id, file, category, loop, duration, gain, bytes, cache version `v`. |
| `audio/{music,ambience,sfx}/…` | Ogg Vorbis assets, grouped by category then zone/entity. |
| `assets/manifest.json` | Sprite-sheet index (currently empty: `sheets: [], assets: []`). |
| `ref/{characters,world,fx2}/…` | Reference PNG art, preloaded per zone and cached by the service worker. |

## Backend API (consumed by the client)

HTTP (proxied verbatim by `server.mjs`):

| Endpoint | Purpose |
|----------|---------|
| `/api/config` | Client config at boot. |
| `/api/account`, `/api/password`, `/api/logout`, `/api/settings` | Account management. |
| `/api/auth/google`, `/api/auth/google/link`, `/api/auth/google/unlink` | Google sign-in and linking. |
| `/api/characters`, `/api/characters/delete`, `/api/characters/afk/stop` | Character list, deletion, AFK control. |
| `/api/clienterr` | Client error reporting. |

Realtime: one WebSocket at `/ws` carrying framed game messages. The local server never decodes frames.

## Source vs served files

- `site/app/app.js` is what the browser runs. `src/app.js` is a beautified copy for reading and diffing.
- There is no build step in this repo yet: an edit in `src/` does **not** reach `site/` automatically.
- `capture/` is a reference snapshot of a production build (incl. `app.js.map`, `app.deob.js`, `sw.js`). Treat it as read-only.

## Known gaps

- `site/` has no `sw.js` on purpose: it would pin `/ref/*` art in a cache that never refreshes while you edit art.
  The client's `register()` failure is caught, so `/sw.js` 404s harmlessly locally.
- `heroworker.js` and `clock.js` are plain copies of `src/` (without `heroworker.js` heroes don't render).
  `node scripts/check-site.mjs` fails if a referenced file is missing or a worker drifts from `src/`.
- `icon-512.png` and `icon-maskable.png` are generated from `icon-192.png` (not production art).
