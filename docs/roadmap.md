# Backend roadmap

The client ships the whole game's data and UI; the backend has to supply the rules. Each milestone ends with the
smoke checks passing (`tools/smoke-combat.mjs`, `tools/smoke-play.mjs`) and its rules covered by Go tests.

| Milestone | Scope | Status |
|-----------|-------|--------|
| **M0** | Accounts, sessions, characters in Postgres; `/ws` world in Eldoria: movement with the client's step and collision, other players, zone chat; saved position. | Done |
| **M1** | Monsters from the client's spawn tables (wander, aggro, chase, leash, wind-up attacks, respawn), basic attack with walk-into-range, damage and crits, player death and revive, EXP, levels with the client's stat table. | Done |
| **M2** | Items: inventory, equipment (stats from gear), gold, loot drops, potions, shop. Starter kit: class weapon worn, 3 health potions. Later: upgrades, dismantle, sets bonuses, Divine items, sigils, souls, the market. | Done |
| **M3** | All zones: portals and zone changes, towns, NPCs and dialogue, quests and the tutorial chain. Done: portals between all 58 zones (level gates), waykeeper attunement and travel, recall, safe towns, quests (all 547 from the client: talk, visit, kill, loot objectives; rewards, reputation, class trials raising the stage). | Done |
| **M4** | Skill book (learn, talents, reset); casting skills (cost, cooldowns, cast times, rank and evolution scaling, areas, cones, chains, splash, heals, taunt); status effects; barriers and mana shield; movement skills and knockback; runes and fusions (buy at the rune merchant, slots, casting, rune XP and levels); mana regen and rage; auto-hunt (client-side, level 3). Ascension paths (stat bonus per milestone), ultimates (charge gauge), mastery and awakening. Auras, proc runes (attack and signature skill), and the client's status table (might, enfeeble, fortify, sunder, expose, focus, ferocity, swiftness, quicken, clarity, mana flow, thorns). Combos with finishers and their procs, skill loadouts. Dodge and evasion, lifesteal, venom, elemental weakness, cleanse (skills and the purity aura). | Done |
| **M5** | Parties (invite, accept, leave, kick, promote, finder, party chat, loot modes; shared kill EXP and quest kills within 640 px; ally heals, ally and party statuses and auras reach members). Trade between two nearby players (both confirm, 5% fee on gold). Friends (requests, presence, where) and mail (gold and item attachments, postage) in Postgres. Guilds (found, finder, apply or invite, ranks, kick, transfer, disband, message of the day, guild chat), kept in Postgres. The auction house at every town banker (list, buy, cancel, search, collect, history, fair price, 20% tax paid by the seller, claims at the banker). Still to come: guild bank, buildings, tiers and shop; dungeons, world bosses, PvP. | In progress |

## Current limits

- Damage formula is the backend's own (`atk × mul × ±10% × 100/(100+def)`, crits from `crit`/`critDmg`); the
  real game's formula is unknown. Monster wind-up events and status effects are not sent.
- Attacking walks straight toward the target with wall sliding, no pathfinding.
- Skills deal damage, heal, apply the common statuses, shield, move the caster and push or pull; fear makes
  monsters flee and a push into a wall stuns; silence does nothing yet (monsters have no skills to block);
  bosses are never displaced; lingering fields (including awakened aftershocks and afterimages)
  hit once when placed; dodge applies to monster blows only; parties are in memory only (they end on restart), and merging parties is not available. Damage over time is
  `dot × the caster's higher attack` per second per stack (the backend's own). Mana regen and rage decay rates are the backend's own.
- Quest objectives that need later systems never progress yet: `clear` (dungeons), and `boss` only counts
  when you land the kill. The hidden cache reward is
  the backend's own. Faction shops are closed.
- Life (professions, cooking, workshop, forge): only `prof`, `energy` and `food` are stored (column `life`); the rest of the
  client's life object (home, garden, season, cosmetics, activity) is sent as defaults and not implemented. The client's `life fish` op is not implemented (no fishing nodes either), so fishing never levels and fish, which every dish needs, cannot be obtained yet; dish and forge numbers come from `game.json`. Forge order
  of random rolls (rarity, then picks, then values) and flat food buffs applied after gear and the ascension path are the
  backend's own. A profession at level 50 stops gaining XP.
- Party EXP split (`+10%` per extra member, split evenly) is the backend's own; `contribution` loot goes to the killer.
- Recall's 3 s cast is timed by the client only.
- Mail is atomic per letter, but a claim whose transaction fails after the recipient logged off is only
  logged (their logout save already holds the attachments). A trade whose transaction fails stays done in
  memory and is saved one player at a time afterwards.
- Market: only the listing, buying, cancelling, claims, expiry, history and price guide work. Not implemented: the bank
  (deposit, withdraw and its log), the weekly gift limits (`xfer`: rare-item caps, holds, over-fair warnings), the
  festival, prize pool and treasury (the tax panel shows the real tax totals and zeros), and the listing fee
  (rates are `feePct: 0`). Sigil stages and soul levels are not part of the backend's items, so sigils price as
  stage 1 and are never "rare". `price_asc` and `price_desc` sort by a listing's total price, not per unit. A
  failed collect after the player left is only logged (their logout save already holds the delivery), as for mail;
  a re-login within the few milliseconds of an unfinished market write can see the pre-write bag.
- Every monster in a zone is visible to every player in it (no interest management).
