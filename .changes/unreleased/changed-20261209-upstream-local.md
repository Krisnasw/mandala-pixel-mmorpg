---
kind: Changed
---
The local server now proxies to a local dev backend (`http://localhost:8081`) by default instead of production. `scripts/dev-backend.mjs` runs it without Docker: sign-in, character creation and a minimal game world (Eldoria town with walking, collision, other players and chat). Set `UPSTREAM=https://playmythlore.com` to run against production.
