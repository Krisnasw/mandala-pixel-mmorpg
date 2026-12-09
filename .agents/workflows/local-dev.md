# Workflow: run and verify locally

1. `node --check server.mjs && node scripts/check-site.mjs`
2. Start: `PORT=8080 node server.mjs` (add `UPSTREAM=...` for a non-production backend).
3. Smoke checks:
   - `curl -sI http://127.0.0.1:8080/` → `200`, `text/html`
   - `curl -sI http://127.0.0.1:8080/app/app.js` → `200`
   - `curl -s http://127.0.0.1:8080/api/config` → JSON from upstream
   - `curl -sI http://127.0.0.1:8080/../server.mjs` → not `200`
4. In a browser, open the URL and check the console for 404s (see known gaps in `docs/architecture.md`).
5. Stop the server when done.
