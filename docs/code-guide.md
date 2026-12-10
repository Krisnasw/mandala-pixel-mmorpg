# Code guide

## General

- Comments explain *why*, one line where possible. Mark known limits as `// shortcut: <limit>, <when to upgrade>`.
- Game data the client already defines comes from `apps/backend/data/game.json` (`tools/extract-data.mjs`); don't
  hand-copy numbers from the bundle into Go.
- Rules the client predicts (movement step, collision) must match the client exactly; port them, keep the client
  function name in a comment (e.g. "mirrors the client's A2").

## Node (client dev server, tools)

- No runtime dependencies. Use `node:` built-ins; don't add a `package.json` for a few lines.
- ES modules (`.mjs`); 2-space indent; double quotes; semicolons.
- Resolve paths from `import.meta.url`, not the cwd.
- Keep `apps/client/server.mjs` a single file unless it clearly outgrows it.

## Go (backend)

- Module `apps/backend`; `cmd/server` wires things, `internal/<pkg>` holds the logic. `gofmt`, `go vet` clean.
- Dependencies only where the standard library has no answer (Postgres driver pgx, WebSocket, bcrypt, uuid). No cgo.
- The world is single-writer: every state change happens under `World.mu`; never block (I/O, DB) while holding it.
  Persist with a copy of the data, outside the lock.
- Validate every client message at the boundary (`cmd/server/handler`, usecase `validate`); the world trusts
  only typed `Input`.
- Layers ([architecture](architecture.md#backend-appsbackend-go)): handler → usecase → repository, one way.
  Handlers hold no rules and call one usecase method. A usecase has one file per operation, declares its ports
  in `ports.go`, returns views (never `entities`), and is the only place that opens a transaction
  (`persistence.Provider.Transact`). `internal/domain` is pure: no I/O, no clock, no logging.
- Repositories: SQL for one schema, schema-qualified, `$n` args, scanned by column name; map driver errors to
  `internal/pkg/fault` sentinels; never begin a transaction, never call another repository.
- Schema changes are a new file in `internal/database/migrations/`; never edit a shipped one.
- Inject time and randomness (`now func() time.Time`, `Rand`) so rules are testable.
- Never log tokens, passwords or request bodies. Tokens are stored hashed.
- Tests next to the code (`*_test.go`): domain and usecases with case tables and fakes; repositories against
  Postgres via `TEST_DATABASE_URL` (skipped when unset). New rules (combat, EXP, collision) get a test.

## Client bundle

- `apps/client/site/app/app.js` is minified; do not hand-edit it for anything beyond a hotfix. Read and diff
  `apps/client/src/app.js`.
- If you change a file in `src/`, also update the served copy in `site/` in the same change and say so in the
  changeset. (There is no build step yet; see [architecture](architecture.md#source-vs-served-files).)
- After replacing `app.js` with a new build, rerun `tools/extract-data.mjs` and the smoke checks.
- Never edit `capture/`; it is a reference snapshot.

## Assets

- Audio: Ogg Vorbis under `apps/client/site/audio/<category>/<group>/`, kebab/snake names as existing files.
  Register every new file in `site/audio/manifest.json` (id, file, category, loop, duration, gain, bytes, `v`).
- Art: PNG under `apps/client/site/ref/<area>/<group>/`, pixel art, rendered with `image-rendering: pixelated`.
  Exception: full-screen painted backdrops (`ref/ui/*/bg.webp`) are WebP at quality ~82, about 10x smaller than PNG.

## Dev server

- Validate paths at the static-file boundary (keep the `site/` prefix check).
- Proxy bodies and frames verbatim; never log request bodies, cookies or tokens.
- New env vars: document them in [infra.md](infra.md).

## Changes and commits

- Every user-visible change adds a file in `.changes/unreleased/` (see [.changes/README.md](../.changes/README.md)).
- Commit messages: imperative, short subject (`fix: relay ws close codes`), body explains why.
- Docs live in `docs/`; update them in the same change that makes them wrong.
