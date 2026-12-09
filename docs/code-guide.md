# Code guide

## General

- No runtime dependencies. Use `node:` built-ins in tooling; don't add a `package.json` for a few lines.
- ES modules (`.mjs`) for Node scripts; 2-space indent; double quotes; semicolons.
- Comments explain *why*, one line where possible. Mark known limits as `// shortcut: <limit>, <when to upgrade>`.
- Keep `server.mjs` a single file unless it clearly outgrows it.

## Client bundle

- `site/app/app.js` is minified; do not hand-edit it for anything beyond a hotfix. Read and diff `src/app.js`.
- If you change a file in `src/`, also update the served copy in `site/` in the same change and say so in the
  changeset. (There is no build step yet; see [architecture](architecture.md#source-vs-served-files).)
- Never edit `capture/`; it is a reference snapshot.

## Assets

- Audio: Ogg Vorbis under `site/audio/<category>/<group>/`, kebab/snake names as existing files. Register every
  new file in `site/audio/manifest.json` (id, file, category, loop, duration, gain, bytes, `v`).
- Art: PNG under `site/ref/<area>/<group>/`, pixel art, rendered with `image-rendering: pixelated`.

## Server

- Validate paths at the static-file boundary (keep the `site/` prefix check).
- Proxy bodies and frames verbatim; never log request bodies, cookies or tokens.
- New env vars: document them in [infra.md](infra.md).

## Changes and commits

- Every user-visible change adds a file in `.changes/unreleased/` (see [.changes/README.md](../.changes/README.md)).
- Commit messages: imperative, short subject (`fix: relay ws close codes`), body explains why.
- Docs live in `docs/`; update them in the same change that makes them wrong.
