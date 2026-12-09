# Workflow: run and verify locally

1. `node --check server.mjs && node scripts/check-site.mjs`
2. Start the backend (`node scripts/dev-backend.mjs`, in-memory on `:8081`), then `PORT=8080 node server.mjs` (backend defaults to `http://localhost:8081`; set `UPSTREAM=...` for another one).
3. Smoke checks:
   - `curl -sI http://127.0.0.1:8080/` → `200`, `text/html`
   - `curl -sI http://127.0.0.1:8080/app/app.js` → `200`
   - `curl -s http://127.0.0.1:8080/api/config` → JSON from upstream (`502` if no backend is running)
   - `curl -sI http://127.0.0.1:8080/../server.mjs` → not `200`
4. In a browser, open the URL and check the console for 404s (see known gaps in `docs/architecture.md`).
5. With chromium: `node scripts/smoke-play.mjs` must print `no page errors` and exit 0.
6. Stop the servers when done.
