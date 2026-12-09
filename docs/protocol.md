# Protocol

What the client expects from the backend, as implemented by `apps/backend`. Field names come from the client
bundle (`apps/client/src/app.js`); search for the quoted message type to see how the client uses it.

## HTTP (`/api/*`, JSON)

Auth is `Authorization: Bearer <token>`; `401` makes the client sign out. Errors are `{ "error": "message" }`.

| Method and path | Body | Reply |
|-----------------|------|-------|
| `GET /api/config` | | `{}` (a `google` client id would enable Google sign-in) |
| `POST /api/register` | `{username, password}` | `{token}`; `409` if taken |
| `POST /api/login` | `{username, password}` | `{token}`; `401` on bad credentials |
| `POST /api/logout` | | `{}`; the token stops working |
| `GET /api/account` | | `{hasPassword, google, googleEnabled}` |
| `GET /api/settings` / `PUT /api/settings` | `{game}` | `{gameSaved, game}` / `{}` |
| `GET /api/characters` | | `{characters: [Character], max, prologue}` |
| `POST /api/characters` | `{name, job, appearance}` | `{character}`; `job` must be a client class id |
| `POST /api/characters/delete` | `{id}` | `{}` |
| `POST /api/characters/afk/stop` | `{id}` | `{afk: null}` |
| `POST /api/clienterr` | anything | `{}` |

`Character` = `{id, uuid, name, job, stage, level, appearance, afk}`. Class ids: `knight`, `mage`, `ranger`,
`assassin`, `cleric`, `berserker`. Not implemented yet: `/api/password`, `/api/auth/google*` (reply `404`).

## Realtime (`/ws`, one JSON object per text frame)

### Client → server

| `t` | Fields | Meaning |
|-----|--------|---------|
| `join` | `token, characterId, v` | First message. Invalid → `kick`. |
| `in` | `s, x, y, r` | One 50 ms movement tick: `x`,`y` ∈ {-1,0,1}, `r: 1` = run speed, `s` = sequence (acked in `snap.a`). Moving cancels an attack. |
| `tgt` | `id` | Select a target (0 clears and stops attacking). |
| `act` | `k: 0` | Basic attack. With no live target the server picks the nearest monster within `range + 70`; the player walks into range and keeps swinging until the target dies. |
| `respawn` | | Revive at the zone spawn while dead. |
| `ping` | `c` | Replied with `{t: "pong", c}`. |
| `chat` | `text, ch` | Zone chat (`ch` is currently always treated as zone). |

Other types the client sends (`use`, `auto`, `pvp`, `party`, `trade`, `quest`, …) are ignored until implemented.

### Server → client

| `t` | Fields | Meaning |
|-----|--------|---------|
| `welcome` | `zone, channel, x, y, hp, res, self, stats, exp, next, gold, build, inv, eq, disc, auto` | Enter a zone. `stats` is the client's stat block (`maxHp, maxRes, atk, def, crit, critDmg, moveMul, atkIntervalMs, range, …`). |
| `snap` | see below | Every 50 ms. |
| `stats` | `level, stats, exp, next` | After a level-up. |
| `chat` | `ch, from, id, text` | A chat line. |
| `pong` | `c` | Reply to `ping`. |
| `kick` | `reason` | The client shows the reason and stops reconnecting. Sent before the server closes. |

`snap` fields (all optional except `k`, `a`, `x`, `y`, `me`):

| Field | Shape | Meaning |
|-------|-------|---------|
| `k` | int | Server tick (`ms / 50`), used for interpolation. |
| `a` | int | Last applied `in.s`; the client replays newer inputs on top of `x`,`y`. |
| `x`, `y` | number | Authoritative own position. |
| `me` | `{st, dead, hp, res, exp, tgt, atk, xp?}` | Own state. `dead` = ms until auto-revive (0 alive), `atk` = 1 while attacking, `xp` = EXP gained since the last snap (shown as a float). |
| `add` | `[Entity]` | Entities that became visible. Players: `{id, name, job, level, stage, ap, x, y, d, hp, mhp, st}`; monsters also `mt` (monster id). |
| `rm` | `[id]` | Entities no longer visible. |
| `mv` | `[[id, x, y, dir, moving]]` | Movement of others. `dir`: 0 down, 1 left, 2 right, 3 up. |
| `hp` | `[[id, hp, mhp, st]]` | HP changes. `hp <= 0` plays the death animation. |
| `ev` | `[[id, kind, ...]]` | Events: `[id, 0, targetId]` attack swing, `[id, 3, level]` level-up. |
| `dm` | `[[target, amount, flags, source]]` | Damage numbers. `flags`: 1 crit, 2 miss, 4 heal. |

Monster ids start at `2^30`, so they never collide with character ids.
