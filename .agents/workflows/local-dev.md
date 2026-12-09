# Workflow: run and verify locally

1. Static checks:
   `go -C apps/backend vet ./... && TEST_DATABASE_URL=postgres://mythlore@127.0.0.1:5440/postgres?sslmode=disable go -C apps/backend test -race ./... && node --check apps/client/server.mjs && node apps/client/scripts/check-site.mjs`
2. Start Postgres and the backend: `apps/backend/scripts/devdb.sh start`, then
   `go -C apps/backend run ./cmd/server` (`:8081`, migrates on start).
3. Start the client: `node apps/client/server.mjs` (`:8080`, proxies to `UPSTREAM`, default `http://localhost:8081`).
4. Smoke checks:
   - `curl -sI http://127.0.0.1:8080/` → `200`, `text/html`
   - `curl -s http://127.0.0.1:8080/api/config` → `{}` from the backend (`502` if it is not running)
   - `curl -sI http://127.0.0.1:8080/../server.mjs` → not `200`
5. End to end (both servers running):
   - `node tools/smoke-combat.mjs http://127.0.0.1:8080 .smoke/bot.json` → prints `ok`
   - with chromium: `SMOKE_ACCOUNT=.smoke/bot.json node tools/smoke-play.mjs http://127.0.0.1:8080 .smoke/play.png`
     → prints `no page errors`, `fight.expAfter` > `fight.expBefore`, exits 0
6. Stop both servers when done (Ctrl-C on the backend saves online characters).
