# Backend roadmap

The client ships the whole game's data and UI; the backend has to supply the rules. Each milestone ends with the
smoke checks passing (`tools/smoke-combat.mjs`, `tools/smoke-play.mjs`) and its rules covered by Go tests.

| Milestone | Scope | Status |
|-----------|-------|--------|
| **M0** | Accounts, sessions, characters in Postgres; `/ws` world in Eldoria: movement with the client's step and collision, other players, zone chat; saved position. | Done |
| **M1** | Monsters from the client's spawn tables (wander, aggro, chase, leash, wind-up attacks, respawn), basic attack with walk-into-range, damage and crits, player death and revive, EXP, levels with the client's stat table. | Done |
| **M2** | Items: inventory, equipment (stats from gear), gold, loot drops, potions, shop. Starter kit: class weapon worn, 3 health potions. Gear upgrades (+10, stones, chance), Rune Scrolls, dismantle into Gear Scrap, daily stones, potion upgrades and their boss/Depths drops are done. Set bonuses, Divine items, sigils and souls came in M6; the market in M5. | Done |
| **M3** | All zones: portals and zone changes, towns, NPCs and dialogue, quests and the tutorial chain. Done: portals between all 58 zones (level gates), waykeeper attunement and travel, recall, safe towns, quests (all 547 from the client: talk, visit, kill, loot objectives; rewards, reputation, class trials raising the stage). | Done |
| **M4** | Skill book (learn, talents, reset); casting skills (cost, cooldowns, cast times, rank and evolution scaling, areas, cones, chains, splash, heals, taunt); status effects; barriers and mana shield; movement skills and knockback; runes and fusions (buy at the rune merchant, slots, casting, rune XP and levels); mana regen and rage; auto-hunt (client-side, level 3). Ascension paths (stat bonus per milestone), ultimates (charge gauge), mastery and awakening. Auras, proc runes (attack and signature skill), and the client's status table (might, enfeeble, fortify, sunder, expose, focus, ferocity, swiftness, quicken, clarity, mana flow, thorns). Combos with finishers and their procs, skill loadouts. Dodge and evasion, lifesteal, venom, elemental weakness, cleanse (skills and the purity aura). | Done |
| **M5** | Parties (invite, accept, leave, kick, promote, finder, party chat, loot modes; shared kill EXP and quest kills within 640 px; ally heals, ally and party statuses and auras reach members). Trade between two nearby players (both confirm, 5% fee on gold). Friends (requests, presence, where) and mail (gold and item attachments, postage) in Postgres. Guilds (found, finder, apply or invite, ranks, kick, transfer, disband, message of the day, guild chat), kept in Postgres. Market (list, search, buy, cancel, claims, history, average prices; 20% tax), kept in Postgres. Open PvP in the Depths (modes, attacks and skills on players, honour, kill streak and bounty, entry prompt, tougher monsters; saved kills, deaths and honour). Dungeons (16 from the client: private runs per player or party, halls in order, a sealed boss room, four difficulties, party ready check, quest clear credit). World bosses (14 from the client, fixed spots, hourly respawn, a reward for 1% of the damage, 3 a day). Duels and PvP rankings (rating, kills, duels won, arena kills, Shrine Clash wins). The arena and matches (free-for-all arena, matchmaking lines, rated duel, rated 2v2 and the Shrine Clash). General leaderboards (level, stage, rating, honour, wealth, profession level, guild size; character and guild cards; the other boards are empty until their features exist). Personal bank (60 slots, 1,000,000,000 gold, history; kept with the character, bag and bank saved together). Honour shop. Guild economy (bank, five buildings, tiers, levels from kills, check-in, donation, Guild Points shop, Guild Banner; saved with the character's gold). Guild weekly goals and daily missions moved to M8, sieges to M9. | Done |
| **M6** | Items: upgrades (+10, the client's chances and costs), rune scrolls, dismantling into Gear Scrap, the daily stone gift, potion upgrades; armaments (nine slots to +20, set bonuses); gear set bonuses (class and Divine sets); Divine class sets on rarity-6 items; sigils (six shapes, symbol set bonuses, skill ranks, crafting at level 50+); souls (five slots, levels with Soul Essence, merging); boss drops of scrolls, stones, armament materials and sigils. Left for later: soul sub-stats beyond cooldown reduction and the soul class sets. | Done |
| **M7** | Companions: pets and mounts (summon, dismiss, mount, feed, rename, regrade, release, expeditions), world boss pets; the game shop and the Pet Gacha (Red Diamonds, free daily draw; drawn pets join the companion list, whistles go to the bag when it is full). Left: Red Diamond sources (the Depths crystals), Divine pet drops, faction reins and whistles, pet skills. | Done |
| **M8** | Life and daily play. Done: home (place, pick up, rest), garden (plant, harvest), the season pass, cosmetics and dyes, blessings and auras, the journal (login streak, daily, weekly and monthly missions with chests, achievements and titles, the codex), daily dungeon entries (3 a day, a free first clear), the omen of the day, guild weekly goals and daily missions, faction shops, class mentors, AFK. Done too: the Server Event tabs, activity points, the wardrobe and the prologue (the Emberwatch story, replay). Mission kinds for pets, expeditions, trials, runes, rerolls and reputation are counted, and the four omens work (Blood Moon's night EXP, Restless Dead, Ember Sky, Wanderer's Day). Clock-driven world events (invasion, meteor shower, treasure goblin; the `event` mission counts a won one) are done. Not built because the client defines no rule for them: the Blood Moon's night camps and the `gold` counter (see Current limits). | Done |
| **M9** | Endgame. Done: raids (groups, the weekly raid boss, Divine drops), the Endless Rift (200 weekly floors alone or with a party of 5, skipping to a checkpoint, soul drops, a weekly ladder), the Daily Rift (15 waves a day, daily modifiers, a board and mailed top-three rewards), season ladders and guild sieges, the Party Finder (dungeon queue, world boss and activity listings, nearby players, merging parties), boss adds (summoning attacks) and the boss enrage timer. Limits under Current limits. | Done |
| **M10** | Scale and operations: interest management (each player sees only what is near), parties and dungeon runs that survive a restart, moderation, announcement preferences, debug and goodbye messages. Done: moderation (roles, ban, mute, kick, freeze, restore, audit log), announcement preference, the staff debug overlay and the goodbye message, interest management (a spatial grid per zone, 1600 px range) and parties and plain dungeon runs that survive a restart (`internal/world/persist.go`, `game.world_state`). Raid and rift runs and the running world event survive too; ready checks, invites and finder queues still end on a restart. | Done |

## Current limits

- Blood Moon night camps are not spawned and the journal `gold` counter stays at 0: the client defines `NIGHT_CAMPS` but never spawns them, and nothing reads `gold`.

- Season ladders and sieges: a ladder row has no ascension path; ties go to the lower character id; only the month just ended is paid (a longer outage skips older months); the `rift` and `raid` ladders wait for those features (`ladderScore`). A siege's running scores are in memory (a restart mid-siege drops them, the holder stays); the market tax treasury and prize for siege wins, the territory ranking board, faction holds and the siege mission counter are not built.
- Damage formula is the backend's own (`atk × mul × ±10% × 100/(100+def)`, crits from `crit`/`critDmg`); the
  real game's formula is unknown. Monster wind-up events and status effects are not sent.
- Attacking walks straight toward the target with wall sliding, no pathfinding.
- Skills deal damage, heal, apply the common statuses, shield, move the caster and push or pull; fear makes
  monsters flee and a push into a wall stuns; silence does nothing yet (monsters have no skills to block);
  bosses are never displaced; lingering fields (including awakened aftershocks and afterimages)
  hit once when placed; dodge applies to monster blows only; parties and plain dungeon runs are saved (a restart keeps them; see below). Damage over time is
  `dot × the caster's higher attack` per second per stack (the backend's own). Mana regen and rage decay rates are the backend's own.
- Sigils: worn sigils are saved in column `sigils` with the bag; Armageddon dungeon bosses give each player a 35%
  chance of one (tier by the boss's level, symbol, shape and skills random); world bosses give none yet; a raid win gives the same 35% chance (tier by the raid's level). The
  backend does not compute class passive skills at all, so a sigil on a passive changes nothing server-side.
- Quest `boss` objectives only count when you land the kill. The hidden cache reward is
  the backend's own.
- Faction shops: a lorekeeper sells the faction's wares for gold, each tier once (`quests.fs`); the tiers come from the
  client's `_q` and the shelves from `game.json` (`fshop`). Reaching a reputation tier gives the client's `REP_GIFT` items
  at turn-in (a full bag refuses the turn-in). Reputation comes only from quests.
- Moderation (migration 0035): roles, ban, mute and freeze are flags on the account. A ban takes effect at the next login and
  kicks the sockets now; `freeze` only blocks `eco`, `trade` and `mail` (guild deposits are not frozen); a moderator cannot act on
  staff; `restore` works for characters deleted after this migration (the row is archived on delete). The client has no text for
  these commands, so answers are plain English `sys` lines. Only Mythic and Divine gear drops are announced, and `annpref` is not
  saved across logins (the client resends it). The debug overlay has no route points.
- Mentors: bonds and Mentor Points are in the database (migration 0028). A mentor is level 100+, an apprentice 69 or
  less (graduating at 70), two apprentices per mentor, a 24 h wait after ending a bond early; +10% EXP from kills for an
  apprentice in a party with their mentor on one map. The point amounts (1 per 10th level, 5 on graduating) are the
  backend's own. The Sage Mentor title is recorded in `mentor_stats`, not yet among the journal's titles. A full bag refuses a purchase (no mail fallback).
- Auto AFK: nobody hunts while you are away. The time is settled at the next login: one kill per 10 s from the zone's own
  spawn table with the normal EXP and drops, up to 4 h per UTC day (both the backend's own), ended early by a full bag.
  No `Stop` from the character screen (it is always `afk: null`), no "another character is away" or "too many away" refusals.
- Game shop and Pet Gacha: draws, the free daily draw, odds (the backend's own except Divine 0.05%) and history are saved (column `shop`); drawn pets join the companion list. Red Diamonds come from gathering the red crystals of the Depths (5 each, 50 a day, a crystal regrows per player after 3 minutes); no guild holds a Depths yet, so the holder bonuses never apply. No real-money purchase exists.
- Souls: worn souls and slot levels are saved (column `souls`); main stats and Cooldown Reduction apply, the other sub-stats (pen, effHit, tenacity, bossDmg, block, healRecv, area, acc, critRes) and the class set effects do not yet. Endless Rift floors drop souls (every tenth floor, once a week per floor).
- Restart-surviving parties and runs (M10): `syncState` (once a second, and on every character save and shutdown) writes changed parties, dungeon, raid and rift runs and the world event (with its schedule) to `game.world_state`. A party keeps its members (offline ones listed by name), leader and loot mode; one nobody has been online in for 30 minutes (`partyGraceMs`) is disbanded, also at load. A run is saved at stage level (stage, boss fight begun, state, start and clear times, members' return points, no-reward flags): when a member logs in, the zone copy is rebuilt and the CURRENT stage spawns fresh (monsters already killed in a half-cleared stage come back) and the member is placed back inside. A run last seen more than 10 minutes ago (`runResumeMs`), or a cleared one past its close time, counts as closed: members who were away go to their return point on their next login (kept 7 days). A raid saves its boss of the week, wave and win flag; a rift its floor or wave, break and fight timers, modifiers and settled flag (a Daily Rift attempt already settled when its owner left is not resumed); run timers (raid limit, floor limit, break) exclude the downtime. The world event (`wevent` row 1) keeps kind, zone, goal, progress, end, per-player damage and the next start time; on start-up the remaining mobs (goal minus progress) spawn at fresh tiles, and an event whose end passed while down is dropped as lost. Limits: raid groups, ready checks, invites, merge asks and finder queues are lost on restart; a crash loses at most a second of party changes.
- Endless Rift and Daily Rift: a Daily Rift attempt is spent at entry, a party cannot join a climb already begun, a floor's monsters use their own stats (a guardian is scaled by the floor's strength and the party), and the Daily Rift's monsters, its two modifiers a day and its boss waves are the backend's own picks (the client only has the constants). Rift monsters give no EXP, gold or drops. The `rank` boards `endless` and `drift` still answer empty; the ladders are `rifttop` and `driftinfo`. The saga goal for the rift and the `riftTopDone` announcement are not sent.
- Life (professions, cooking, workshop, forge): `prof`, `energy`, `food` and the parts below are stored (column `life`); the rest of the
- Life (professions, cooking, workshop, forge): `prof`, `energy`, `food` and the parts below are stored (column `life`); the rest of the
  client's life object is sent as defaults and not implemented. Done in M8: dyes, boss outfit, aura glows, the Blessing of Eldoria and sub-stat reroll (`life` ops `dye`, `undye`, `buydye`, `wear`, `aura`, `buyaura`, `bless`, `reroll`); activity points (`life.act.n`) are earned from daily quests, boss and dungeon rewards, login, gathering and crafts. Fishing (`life fish`) works anywhere near water in field zones and always catches the zone-tier fish (no rarer catches or fishing spots yet); dish and forge numbers come from `game.json`. Forge order
- Home, garden and season pass (M8): homes are private per-owner copies of `h_home` (only online owners can be visited), furniture, garden, bed rest, the steward's shop and the 30-level season pass are done, and the `se` Server Event tabs (Privilege, Level Empowerment, Fiesta, Sigil) and the wardrobe.
  of random rolls (rarity, then picks, then values) and flat food buffs applied after gear and the ascension path are the
  backend's own. A profession at level 50 stops gaining XP.
- Gear (M6): armaments (`inv arm`, from level 30), gear set bonuses and Divine sets are done. Nightmare and Armageddon
  dungeon bosses and world bosses drop armament materials. Divine items (rarity 6, a class set of 3/6/9 pieces) are
  rolled by `item.Rules.RollDivine` and raids give them (`DIVINE_RAID_CHANCE`); Divine pets
  (`DIVINE_PET_IDS`; their whistles work as companions) have no source. The unique-item passives (`runesurge`, `swift`, `riftstep`) are not applied.
- Raids (M9): groups and the weekly boss (RAIDS, Thursday 00:00 UTC) are the client's (`game.json` `raid`); a raid is a run of `d_raid` (`internal/world/raid.go` on the dungeon run) with two guard waves and the boss, groups live in memory, one rewarded win per UTC day (`life.rw.rd`). Wave guards, the raid's level for loot and Divine pieces (the larger of the boss's and the zone's), the room layout and the 15 min time limit (no enrage mechanic, no boss adds) are the backend's own; flying mounts, Divine pets, the raid ladders and the Herald's spot are not done.
- Companions: pet and mount stats, grades, tiers, feeding and the world boss pet table are the client's (`game.json` `comp`). The
  client shows expedition slots, lengths and quality but no amounts: the finds (about 1.5 materials an hour times the pet's quality,
  6% of that for a rare find, 10 pet EXP an hour) are the backend's own. A summoned pet gets 15% of its owner's kill EXP
  (`PET_EXP_SHARE`); its EXP bar only refreshes on a level-up or the next op. Pet skills (`PET_SKILLS`) are cast on the tick (`petskill.go`; their strength is the backend's own, the client gives none). Elite whistles, Eldoria's quartermaster (first pet and mount, once), ground reins from dungeon bosses and fliers' reins from world bosses are given; no faction shelf sells pets or reins; Divine pets come from the Pet Gacha. `act.n` (activity points, which a grade reroll costs) is earned as described under M8.
- Party EXP split (`+10%` per extra member, split evenly) is the backend's own; `contribution` loot goes to the killer.
- Recall's 3 s cast is timed by the client only.
- Mail is atomic per letter, but a claim whose transaction fails after the recipient logged off is only
  logged (their logout save already holds the attachments). A trade whose transaction fails stays done in
  memory and is saved one player at a time afterwards.
- World map zone colours and tiers are a hand edit of the client bundle (no build step): tier = one per 25 levels from a
  region's lowest level (T1-T8), blue = T1, yellow = other regions, black = the Depths. These are the project's own
  choices; the colours only describe the current PvP rules (open PvP in the Depths only).
- Every monster in a zone is visible to every player in it (no interest management).
- Open PvP (the Depths) follows the client's rules (`oz`, `lz`, `iz`, PVP_DAMAGE, honour per kill, repeat window, weak victim,
  bounty streak, tag, status nerf). Duels (anywhere, by challenge), the arena (beside the Arena Master in Eldoria) and matches (rated duel, rated 2v2, Shrine Clash) follow the client's values; the arena's 5 s respawn and 3 s shield, the shrine's 1 point per 5 s and the fighters' starting spots are the backend's own, and lines and matches live in memory. Outside the Depths, the arena and matches, players can only fight in duels.
  The honour shop works: it spends honour kept in `honor_spent` (the lifetime `honor` and its ranking are never lowered), items are rolled at the buyer's level.
  These are the backend's own choices:
  - Dying to a player in the Depths drops bag items (`pvpDeathPenalty`): each bag stack, whole, with chance 1/3
    (`pvpDropChance`), never worn gear, gold, EXP or bound items (trade and mail refuse those too). This is the project's own
    rule; the real game's is unknown. The client has no ground items, so the stacks go straight into the killer's bag (or the
    party's loot pick, `looter`); a stack that does not fit whole stays with the victim. The receiver gets a `loot` message,
    the victim a `sys` line listing what they lost, both get `inv`, and both bags are saved in one transaction (the trade
    path). The client's "Dying to a player costs nothing" text was changed to say so (EN and ID, `src/` and `site/`).
  - Streak and bounty live in memory: they end on death, on leaving the Depths and on logout. Every kill counts toward the
    streak, even a weak or repeated victim. Ending a bounty pays 30 honour on top of the kill's, whatever the victim's level
    or the repeat window. Rating is not tracked: `pvprank` reports 1000. The `pvprank` list is empty.
  - Honour, kills and deaths count only for open PvP; logging out in a fight is not punished; the repeat window is in memory.
  - The 3 s sanctuary leave shield and the 30 s sanctuary shield (`SANCTUARY_LEAVE_SHIELD_MS`, `SANCTUARY_SHIELD_EVERY_MS`) are
    unused by the client, so they are not implemented; `shieldUntil` of `oz` is ported but never set.
  - Players use the same damage roll as monsters (the victim's `def` for physical and magic alike), x0.6. Dodge, thorns, venom,
    procs and auras do not apply to players; lifesteal and the ultimate gauge do. A chain skill does not jump from a player;
    movement skills do not charge to a player; pushes and pulls never move a player; a player cannot be taunted.
  - Auras' enemy statuses do not reach players. Damage over time on a player ticks each second per stack (like monsters)
    and stops while the rules forbid the caster to hurt it (sanctuary, town, mode change).
  - Leaving a Depths map, teleporting or recalling is refused for 10 s after a PvP hit, with the client's own "You cannot
    leave while you are fighting another player".
  - Monsters of a Depths map are built from the host region's with the client's DEPTH_MONSTER (hp x1.6, atk x1.35, level +3,
    EXP x1.1, gold x1.1, drop chances x1.1); the Depths' own spawn tables, elites and boss come from `game.json` unchanged.
  - The Depths' level gate is its host region's minimum level (the client's `Ene`); `depthask.level` is that level.
