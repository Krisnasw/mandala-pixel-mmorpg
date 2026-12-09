---
kind: Changed
---
The local client server now talks to a local backend (`http://localhost:8081`) by default instead of production, so testing never touches real accounts. Set `UPSTREAM=https://playmythlore.com` to play against production. The repository is now split into `apps/client` and `apps/backend`.
