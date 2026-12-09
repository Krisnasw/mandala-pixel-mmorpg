# Backend roadmap

The client ships the whole game's data and UI; the backend has to supply the rules. Each milestone ends with the
smoke checks passing (`tools/smoke-combat.mjs`, `tools/smoke-play.mjs`) and its rules covered by Go tests.

| Milestone | Scope | Status |
|-----------|-------|--------|
| **M0** | Accounts, sessions, characters in Postgres; `/ws` world in Eldoria: movement with the client's step and collision, other players, zone chat; saved position. | Done |
| **M1** | Monsters from the client's spawn tables (wander, aggro, chase, leash, wind-up attacks, respawn), basic attack with walk-into-range, damage and crits, player death and revive, EXP, levels with the client's stat table. | Done |
| **M2** | Items: inventory, equipment (stats from gear), gold, loot drops, potions, shop. Starter kit: class weapon worn, 3 health potions. Later: upgrades, dismantle, sets bonuses, Divine items, sigils, souls, the market. | Done |
| **M3** | All zones: portals and zone changes, towns, NPCs and dialogue, quests and the tutorial chain. | Next |
| **M4** | Skills and resource use, runes, buffs/statuses, auto-hunt. | |
| **M5** | Social: parties, guilds, trade, market, mail, friends; dungeons, world bosses, PvP. | |

## Current limits (M1)

- One zone (Eldoria). Portals and the other 57 exported zones are not wired yet.
- Damage formula is the backend's own (`atk × mul × ±10% × 100/(100+def)`, crits from `crit`/`critDmg`); the
  real game's formula is unknown. Monster wind-up events and status effects are not sent.
- Attacking walks straight toward the target with wall sliding, no pathfinding.
- No items, gold, skills, quests or NPC interaction; the client shows those panels empty.
- Every monster is visible to every player in the zone (no interest management); fine for one zone.
