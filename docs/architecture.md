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
| `ref/ui/icons/` | Painted 64×64 feature icons, one per name in the client's icon set (`artIcons` in `app.js`); arrows, close, check and other control glyphs stay one-colour SVG. |
| `ref/ui/charsel/` | Character-select backdrop `bg.webp` (temple courtyard at dusk; the hero stands on the centre dais). |
| `ref/ui/login/` | Sign-in art: static backdrop `bg.webp`, `emblem.png` crest, full `logo.png` (crest + wordmark). |
| `favicon.ico`, `og-image.png` | Tab icon (16/32/48) and 1200×630 social preview, built from the emblem and backdrop. |

## Backend (`apps/backend/`, Go)

```
cmd/server/main.go               reads config, runs wiring under a SIGINT/SIGTERM context
cmd/server/config                Config from env + Validate (a bad setting stops the binary at start)
cmd/server/wiring                composition root: pool, migrations, repository -> usecase -> handler, world loop
cmd/server/handler               transport: /api/* handlers, /ws upgrade, join handshake, per-connection send queue
cmd/migrate                      applies pending migrations and exits
internal/domain/{movement,combat,progression,item,profession,pvp}
                                 pure rules: client step/collision ports, damage roll, EXP and levels, items
                                 (rolls, loot, gear stats, bag); item is checked against client test vectors;
                                 pvp is the client's open-PvP rules (who may attack whom, honour, bounty streak)
internal/usecase/{auth,character,mail,trade}
                                 one file per operation; declares its own ports; returns views, never rows
internal/world                   the realtime game: players, monsters, AI, 20 Hz snapshots (uses domain rules)
internal/gamedata                static catalog loaded from data/game.json (zones, monsters, spawns, stats, EXP)
internal/database/{migrations,dbmigrate,entities}
                                 SQL migrations (embedded), the migrator, one struct per table (db tags only)
internal/repositories/postgres/{account,game}
                                 SQL per schema; maps driver errors to internal/pkg/fault; never begins a transaction
internal/platform/{sqldb,persistence}
                                 pgx pool/transaction handle; Provider.Transact, the only place a transaction begins
internal/wire                    shared constructors: bind repositories to a usecase
internal/pkg/{fault,password}    error vocabulary (NotFound, Conflict, Unauthorized, Invalid); bcrypt adapter
data/game.json                   exported from the client bundle by tools/extract-data.mjs, embedded at build time
```

- **Layering.** handler -> usecase -> repository ports, one direction. A handler decodes, calls one usecase
  method and maps its view to the client's JSON; errors become HTTP statuses only in `writeError`. A usecase
  declares the interfaces it needs (`ports.go`) and is tested with in-memory fakes; the postgres repositories
  fill them. Only a usecase decides what is atomic, through `persistence.Provider.Transact` (register creates
  the account and its first session in one transaction). `internal/domain` imports no I/O package and is
  tested with plain case tables. The world takes its collaborators (`Deps`: data, progress store, social
  store, the mail, trade and market usecases, clock, randomness, logger) so its tests need no database.

- **One game loop.** `World.Run` ticks every 50 ms (the client's `fixedStep`). Each tick updates players
  (regen, attack swings, walking into range) and monsters (wander, aggro, chase, leash, wind-up and hit, death,
  respawn), then sends each player one `snap` holding only what is within view range (`internal/world/snapshot.go`: a per-zone grid rebuilt each tick, add at 2350 px, remove past 2650 px; sized for a 3840x2160 screen at camera zoom -2). A dungeon run is a private copy of its zone (`internal/world/dungeon.go`), ticked like any other until it closes. `internal/world/pvp.go` holds the open-PvP flow (attacks on players,
  kills, honour, bounty, Depths entry); a Depths map is an ordinary zone with `depth` set in `game.json`. Connection goroutines apply inputs under the same mutex.
- **Same rules as the client.** The client predicts its own movement with `f3`/`h3` and collision `A2` on a
  grid its map generator builds from a seed. The server runs a Go port of those functions on the identical grid
  (exported, not regenerated), so predictions match and corrections are rare.
- **Data comes from the client.** Class stats per level (the client's `up()`), the EXP curve (`AC()`), monster
  definitions (`fe`), spawn tables (`qr`) and zones (`te` + generated tiles) are read from the running bundle,
  not copied by hand: the runtime values differ from the source (tuning is applied at load).
- **Persistence.** Level, EXP, gold, position, PvP kills, deaths and honour (columns `pvp_kills`, `pvp_deaths`, `honor`), bag and equipment are saved on leave, level-up, every 30 s and
  on shutdown. Bag and equipment are JSON documents on the character row (read and written whole), as are ascension and life (profession levels, energy, food). Each
  character's writes run one at a time in the order they were queued (`World.persistChar`), so an older snapshot
  never overwrites a newer one. Sending a letter and claiming one commit the letter and that character's
  snapshot in one transaction (the `mail` usecase), so a crash cannot lose or double attachments; a letter
  that fails to send is returned (into the bag, or as a "Returned mail" letter from the Post Office). A
  finished trade saves both players in one transaction (the `trade` usecase), queued in both players' write
  queues at once (`World.persistPair`). Each market action (list, buy, cancel, collect, expiry) saves its
  listing, claim and sale rows with the bags and gold it touched in one transaction (the `market` usecase);
  a sale is queued in both the buyer's and the seller's write queues.

## Source vs served files

- `apps/client/src/` is the source; `apps/client/site/` is what the browser runs. Edit `src/app.js` (readable)
  and run the build: `node apps/client/scripts/build.mjs` (esbuild) minifies it into `site/app/app.js` and copies
  `heroworker.js`/`clock.js` across. Never hand-edit the minified `site/app/app.js`.
- The build needs esbuild (a dev-only dependency): `npm --prefix apps/client install` once, then build.
- `capture/` is a reference snapshot of a production build (incl. `app.js.map`, `app.deob.js`, `sw.js`). Treat it as read-only.

## Known gaps

- `site/` has no `sw.js` on purpose: it would pin `/ref/*` art in a cache that never refreshes while you edit art.
  The client's `register()` failure is caught, so `/sw.js` 404s harmlessly locally.
- `heroworker.js` and `clock.js` are already in shipped form in `src/`; the build copies them to `site/`.
  `apps/client/scripts/check-site.mjs` fails if a referenced file is missing or a worker drifts from `src/`.
- `ref/ui/icons/*.png` are AI-generated too; a new icon name needs a PNG there and its name added to `artIcons`.
- `bg.webp` and `emblem.png` are AI-generated (Gemini 2.5 Flash Image); the wordmark is Noto Serif Display Black (OFL)
  rendered with ImageMagick. `icon-*.png`, `favicon.ico` and `og-image.png` are derived from them.
- `og:image` is a relative URL; some crawlers need an absolute one once the production domain is fixed.
- The backend implements only part of the game; see [roadmap.md](roadmap.md).
