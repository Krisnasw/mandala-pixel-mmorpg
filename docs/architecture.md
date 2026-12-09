# Architecture

## Overview

```
Browser ──HTTP──▶ apps/client/server.mjs ──static──▶ apps/client/site/
   │                     │
   │  /api/*             └──proxy──▶ UPSTREAM (default http://localhost:8081 = apps/backend)
   └──/ws (WebSocket) ───raw relay──▶ UPSTREAM/ws
```

The client is a single-page app shipped as one bundled script. All game state lives on the backend; the client
renders, predicts its own movement, plays audio, and sends player input over the WebSocket. Message formats:
[protocol.md](protocol.md).

## Client (`apps/client/site/`)

| File | Role |
|------|------|
| `index.html` | Shell page: meta/PWA tags, all CSS (UI skin), `#root`, loads `/app/app.js`. |
| `app/app.js` | Main bundle (esbuild-style IIFE). UI screens, renderer, input, audio, networking, and the game data (zones, map generator, monsters, classes). |
| `heroworker.js` | Web Worker spawned as `new Worker("/heroworker.js")`; builds hero sprite frames. Without it heroes don't render. |
| `clock.js` | Web Worker that posts a tick every 50 ms so the game (and auto-hunting) keeps running in hidden tabs. |
| `manifest.webmanifest`, `icon-*.png` | Installable PWA metadata. |
| `audio/manifest.json` | Audio index: id, file, category, loop, duration, gain, bytes, cache version `v`. |
| `audio/{music,ambience,sfx}/…` | Ogg Vorbis assets, grouped by category then zone/entity. |
| `assets/manifest.json` | Sprite-sheet index (currently empty: `sheets: [], assets: []`). |
| `ref/{characters,world,fx2}/…` | Reference PNG art, preloaded per zone. |

## Backend (`apps/backend/`, Go)

```
cmd/server        wiring: env, SQLite, world loop, HTTP server, graceful shutdown
internal/api      HTTP handlers (/api/*), /ws upgrade, join handshake, per-connection send queue
internal/world    the realtime game: players, monsters, AI, combat, EXP, 20 Hz snapshots
internal/game     static game data (loaded from data/game.json) + rules shared with the client (step, collision)
internal/store    SQLite: users, sessions, characters
data/game.json    exported from the client bundle by tools/extract-data.mjs, embedded at build time
```

- **One game loop.** `World.Run` ticks every 50 ms (the client's `fixedStep`). Each tick updates players
  (regen, attack swings, walking into range) and monsters (wander, aggro, chase, leash, wind-up and hit, death,
  respawn), then sends each player one `snap`. Connection goroutines apply inputs under the same mutex.
- **Same rules as the client.** The client predicts its own movement with `f3`/`h3` and collision `A2` on a
  grid its map generator builds from a seed. The server runs a Go port of those functions on the identical grid
  (exported, not regenerated), so predictions match and corrections are rare.
- **Data comes from the client.** Class stats per level (the client's `up()`), the EXP curve (`AC()`), monster
  definitions (`fe`), spawn tables (`qr`) and zones (`te` + generated tiles) are read from the running bundle,
  not copied by hand: the runtime values differ from the source (tuning is applied at load).
- **Persistence.** Level, EXP and position are saved on leave, level-up, every 30 s and on shutdown.

## Source vs served files

- `apps/client/site/app/app.js` is what the browser runs. `apps/client/src/app.js` is a beautified copy for
  reading and diffing.
- There is no build step in this repo yet: an edit in `src/` does **not** reach `site/` automatically.
- `capture/` is a reference snapshot of a production build (incl. `app.js.map`, `app.deob.js`, `sw.js`). Treat it as read-only.

## Known gaps

- `site/` has no `sw.js` on purpose: it would pin `/ref/*` art in a cache that never refreshes while you edit art.
  The client's `register()` failure is caught, so `/sw.js` 404s harmlessly locally.
- `heroworker.js` and `clock.js` are plain copies of `src/`. `apps/client/scripts/check-site.mjs` fails if a
  referenced file is missing or a worker drifts from `src/`.
- `icon-512.png` and `icon-maskable.png` are generated from `icon-192.png` (not production art).
- The backend implements only part of the game; see [roadmap.md](roadmap.md).
