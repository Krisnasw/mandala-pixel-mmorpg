---
kind: Changed
---
The game is now called Mandala - Realm of Conquest (title, install name "Mandala", every in-game mention in
English and Indonesian). Browser storage keys moved from `aetherion.*` to `mandala.*`, so everyone signs in once
again and local settings reset. The local database and its user are now `mandala` (`DATABASE_URL` default and
`scripts/devdb.sh`). Edited in both `apps/client/src/app.js` and the served `site/app/app.js`.
