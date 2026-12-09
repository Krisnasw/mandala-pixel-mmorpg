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
| `chat` | `text, ch` | `ch: "party"` goes to your party; anything else is zone chat. |
| `inv` | `op` + per op: `buyrune {el}` (at a rune merchant: the first rune is free, later ones cost their price; some need a level, light and dark are not sold), `equip {uid}`, `unequip {slot}`, `use {uid}` (potion, or a dish: eats it), `tinker {make, n}` (workshop, anywhere), `sell {uid, qty}`, `sellall {uids}`, `buy {base, qty}`, `sort {by}`, `destroy {uid}` | Bag and equipment. Buying and selling need a merchant within range; the merchant sells potions; bound items (once equipped) cannot be sold. A refusal is a `no`; a change resends `inv` (and `stats` when gear changed). `tinker`: `make` is `tool` (100 Gear Scrap), `tech` (10 Gear Tools), `arm_core` (10 Armament Shards + 2 Gear Tools) or `arm_relic` (10 Armament Cores + 2 Gear Tech); `n` is 1–99 and is capped by what the bag holds (the client's `Fde`, `Rde`). Eating a `dish_<food>_<tier>` consumes one, sets `life.food[food] = {t: tier, until: now + 30 min}` and resends `life` and `stats`; a dish of the same kind replaces the running one; the buff drops out of `stats` when it ends. Other ops (upgrade, dismantle, sigils...) are refused until their milestone. |

| `obj` | `op: "tp", to` \| `op: "recall"` \| `op: "gather", id` \| `op: "open", id` | Travel. `tp`: standing by this zone's waykeeper, to an attuned zone's waykeeper, costs `level[0] × 5` gold, arrives just below it. `recall`: to this region's town (Eldoria from dungeons). Both refused in combat (5 s after a hit) and for zones above your level. `gather`: materials from a gathering node you stand by, then `nodes`, `inv` and `life`: the node's profession needs the tier's level (`5 × (tier − 1)`, tier 1 needs none), the gather spends `2 × tier` energy (200 a UTC day), yields 1 (mining adds `floor(level/15)`) times a haul roll (x2, x3 or x4 with chances that grow with the profession level), and earns `10 × tier² + 20` profession XP; the node regrows after 20 s. `open`: a hidden cache, once per character (added to `disc`), pays gold and an upgrade stone. |
| `life` | `op` + per op | Life skills. `cook {food, tier}`: `food` is `steak`, `soup`, `pie`, `juice` or `drink`, `tier` 1–10; takes 5 herbalism and 5 fishing materials of that tier and gives `dish_<food>_<tier>` (a `loot` message follows). `forge {base, ilvl, stats, proofs}`: `ilvl` is a forge step (10–200 in tens; the step's gold and ores are paid), `base` equipment of your class that is not unique, `stats` 1–5 distinct gear stats in pick order, `proofs` 0–200 in tens (consumes that many `proof_fearless`). The rarity rolls from the smithing level (odds at level 1: 35/25/20/15/5 for Common, Rare, Epic, Legendary, Mythic) plus 1% to Epic and up per 10 proofs; each requested stat holds with 50%, otherwise its slot rolls another stat; the item joins the bag, a `sys` with cue `upgrade_ok` and a `loot` follow, and smithing earns XP. Both work anywhere. `fish` (no params): in a field zone with a water tile within 2 tiles of you, gives the fishing material of the zone's tier (one tier per 20 levels of the zone's minimum level, up to 10) times the haul roll, spends `2 × tier` energy, earns `10 × tier² + 20` fishing XP, and needs the fishing level of that tier (`5 × (tier − 1)`); casts are 4 s apart; a `loot`, `inv` and `life` follow. A refusal is `no` with `a: "life"`. |
| `learn` | `id` (string) | Learn the next rank of a skill or evolution, or pick a talent (`talent.<slot>.<choice>`). Checked with the client's own rule (level, stage, prerequisites, skill points per tier); refusal is `no` with the client's message, success resends `build`. |
| `respec` | | Refund every skill point (talents kept); free, out of combat only. |
| `asc` | `op, id` | `op: "path"` chooses or changes the ascension path (level 70 and the third class stage; paths of your class only). Its stat bonus scales with each milestone reached (70, 100, 130, 160, 190). `op: "mastery", stat` spends a mastery point (one per level past 70; at most 10 per stat per milestone; +0.5% atk/matk/maxHp/def/mdef/healPower, +0.2 crit, +1% critDmg per point). `op: "mreset"` refunds them for 5000 gold per point. `op: "awaken", id` awakens an active class skill at max rank, of a class stage reached, for 10 essences of that stage and `round(250 × level × (1 + level/100))` gold; the awakened form (the client's IR) is what `use` casts from then on. `op: "save", slot, name` stores the current skills and rune slots in loadout slot 0–2; `op: "load", slot` (out of combat) refunds the build and learns the saved one back rank by rank under the normal learn rules. |
| `aura` | `id` | Turn a class aura on (`id: ""` turns it off); it needs its level and class stage. Kept in the build as `skills["aura.on"]` (list index + 1). Every second its party statuses refresh on you (no parties yet) and its enemy statuses on monsters within 192 px. |
| `dng` | `op, id, diff, yes` | Dungeons. `enter` (`id` a dungeon, `diff` normal/hard/nightmare/armageddon; within 96 px of its gate, at its minimum level; Armageddon only where offered and from level 50). Solo goes straight in. In a party only the leader opens it: everyone within 400 px of the leader gets a ready check and the run starts when all agree (`ready` with `yes`); a member arriving later joins the party's run with `enter`. `leave` (or the `@exit` portal) goes back to where you entered. |
| `eco` | `op, ...` | The market. `search` (`text`, `cat`, `minRar`, `sort`: price_asc, price_desc, newest, ending; `page` of 30; `mine`), `list` (`uid`, `qty`, `price` for the whole stack 1-100,000,000, `hours` 12/24/48; up to 20 listings; not bound items), `buy` (`id`, `price` as seen; refused if it changed), `cancel` (`id`, your own), `collect` (waiting gold and items), `history`, `fair` (`uid`). `list`, `buy`, `cancel` and `collect` take `q`, the search to answer with. A sale pays the seller the price minus 20% tax, into their claims; ended listings return to claims. The economy panel is not available yet. Bank (per character): `deposit` (`uid`, `qty` optional: the whole stack), `withdraw` (`uid`, `qty`), `depgold` (`gold`), `wdgold` (`gold`), `banklog`; `market` (sent when the panel opens) just answers with the bank. 60 slots, 1,000,000,000 gold; bag and bank are saved together; no banker proximity check yet. |
| `guild` | `op, ...` | `dir` (finder), `create` (`name`, `tag`, `emblem {shape, color, bg}`, `desc`, `recruit`, `minLevel`; level 5 and 1000 gold), `apply`/`cancel` (`id` a guild; at most 3 open applications; an `auto` guild lets you straight in), `accept`/`decline` (an invite), `invite` (`name`), `review` (`id`, `accept`), `recruit` (`mode`, `minLevel`, `desc`), `motd` (`text`), `kick` (`id`, a lower rank), `rank` (`id`, `rank` 1-3; leader), `transfer` (`id`; leader), `leave` (not the leader while others remain), `disband` (`confirm` = the guild's name). Ranks: 0 leader, 1 officer, 2 member, 3 recruit; officers and up invite, kick, review and set the message. Economy: `deposit` (`gold`; any rank, gold is banked for good), `build` (`b` a building: barracks, treasury, weaponry, kitchen, fortress; officers and up; costs the tier's gold from the bank and one building point), `tier` (leader; every building at the tier's cap, then the bank pays), `checkin` and `donate` (once a UTC day each: +5 and +10 Guild Points, a donation spends 10000 gold that is not banked), `gbuy` (`line`, `qty`; weekly limits per shop line, paid in Guild Points). Deposits and donations save with the character's gold in one transaction (the guildbank usecase). |
| `friends` | `op, id, name` | `list`, `add` (`name`; asking someone who already asked you accepts), `accept`/`decline`/`remove` (`id`; remove also cancels a sent request), `where` (`id`, an online friend). Up to 100 entries. |
| `mail` | `op, id, to, subject, body, items, gold` | `list`, `read`/`claim`/`delete` (`id`; a letter with unclaimed attachments is not deleted), `send` (`to` a character name, `subject` 1-40, `body` up to 300, `items` up to 5 bag uids sent as whole stacks, not bound; `gold` up to 10,000,000). The sender pays postage (30 + 20 per item) and the gold; the recipient gets the gold minus the 5% fee. If the letter can't be stored, the items, gold and postage come back (into the bag, or as a letter from `Post Office` when the bag is full or the sender left). |
| `trade` | `op, id, uid, qty, gold` | `invite` (`id`, within 320 px in your zone), `accept`, `decline`, `offer` (`uid`, `qty`; not bound items), `remove` (`uid`), `gold`, `confirm`, `unconfirm`, `cancel`. Any change clears both confirmations; when both confirm, everything moves at once or nothing does. Gold given pays the client's 5% gift fee. |
| `party` | `op, id, name, mode` | `invite` (by `id`, or `name` from chat), `accept`, `decline`, `leave`, `kick`/`promote` (`id`, leader only), `loot` (`mode`: personal, roundrobin, contribution; leader only), `nearby` (party finder). Up to 5 members; parties live in memory and end when nobody is online. `merge` is refused for now. |
| `rune` | `slot, el` | Put an owned rune element in a rune slot (`el: null` clears it). Mages have three slots, other classes two. |
| `use` | `a, tid` or `a, ax, ay` | Cast a skill (`a` = ability id) at a monster (`tid`) or an aimed point. Needs the skill learned (or granted), the resource, its cooldown and the 500 ms global cooldown over; enemy skills need a target in range (the nearest one is picked when `tid` is 0). Damage = `mul × (1 + 0.12 × (rank − 1)) × atk` (`matk` for magic) with the learned evolutions applied, over the skill's area, cone, chain or splash. Skills with a cast time start with event kind 1 and land when it ends. The skill's statuses land on the enemies it hit (or within `near`) and on the caster. Movement skills move the caster first (blink and leap back along your facing or away from the target, step behind it, charge to it), stopping at walls; push and pull move the monsters hit. Barriers absorb damage up to `barrier × (1 + growth × (rank mul − 1)) × matk` (or max HP); a mana shield pays half of each hit from mana. Runes (mage and cleric only) cast the same way when their element is slotted and its level (+ gear's `runeLevel`) reaches the rune's `unlock`; fusions need level 50 and both elements slotted at rune level 5, and scale with the weaker rune; they cost `cost × runeCost`, scale `+2%` per rune level and give the element 10 rune XP per cast (the client's curve, max level 50). Proc runes can't be cast: for knights, rangers, assassins and berserkers each slotted element fires its own runes by itself, one that may follow a basic attack and one that always follows the signature skill (rune level, cooldown and cost apply); fusion procs may follow a combo finisher when both runes are slotted, as for a fusion cast. |
| `quest` | `op` + `accept {id}`, `abandon {id}`, `turnin {id}`, `talk {npc}` | Quests. Accept and turn-in need the quest giver within reach; accept uses the client's own check (level, class, prerequisites, reputation, max 15 active, 10 dailies a day). `talk` credits "talk" objectives for an NPC you stand by. Turn-in pays EXP, gold, items (refused if the bag can't hold them) and reputation; "always" quests pay reputation only. Class trials raise the class stage. `shop` is refused for now. |
| `auto` | `on, cfg?` | Auto hunting runs in the client (unlocked at level 3). The server keeps the last valid `cfg` (an object with `attack`, `skillList` and `bar`, at most 8 KB) and returns it in later welcomes this session; it is not saved across logins yet. |

| `pvp` | `op, mode?, by?, base?` | `pmode` (`mode`: `peaceful`, `prepared` or `predator`; anything else is ignored; the client resends it on every welcome, the server keeps it in memory only; prepared until then). `rank` (`by`: `rating`, `kills`, `duels_won`, `arena_kills` or `bg_won`; else rating) answers with `pvprank`: the top 50 by that column as last saved, and the player's own live record. `duel` (`id` a player within 300 px; one challenge per 5 s) sends them `dinv`; they answer `accept` or `decline` within 15 s; `forfeit` gives up. `buy` (`base`: upgrade_stone 30, gl_helm/gl_amulet/gl_ring/gl_cloak 400, conquerors_medal 1500 honour) spends honour (`honor - honor_spent`) on one item for the bag, then answers `inv` and `pvprank`; refused with `no` for an unknown item, too little honour or a full bag. `arena` (`mode`-less; beside Arena Master Corvane in Eldoria) enters the shared free-for-all arena (`d_arena`): everyone but your party is a target, no tags, no death cost, a kill pays 6 honour, 25 gold and rating (nothing again for the same victim within 10 minutes), a fallen fighter returns after 5 s with 3 s of protection. `leave` leaves the arena or a running match (a rated fight left is lost). `queue` (`mode`: `ranked` 1v1, `ranked2` 2v2 or `bg` Shrine Clash; a party joins together, 2 for `ranked2`, up to 3 for `bg`) puts you in a line, `unqueue` leaves it; a found match is answered with `maccept` or `mdecline` within 20 s. Every other op is refused with a `no` "Not available yet". |
| `rank` | `op, cat?, f?, id?` | The general leaderboards. `view` (`cat` a board id, `f` its filter) answers `rank`; `card` (`id` a character) answers `rankcard`; `gcard` (`id` a guild) answers `rankguild`. Unknown boards are ignored. Player boards read the saved characters: `level` (filter `all` or a class), `stage` (a class), `pvp` (rating), `honor` (`all`), `wealth` (gold), `life` (a profession). Guild boards `glevel` and `gmembers` come from the guilds in memory, ordered by members. Every other board answers with no rows. |
| `depth` | `op: "enter"` | Confirms the Depths portal the last `depthask` named. Ignored with nothing pending, when the player left the portal, or died. The level gate is checked again. |

Other types the client sends (`comp`, …) are ignored until implemented.

**Open PvP.** In a Depths map (`zones[id].depth`) players attack players with `tgt` + `act` (a player id is below `2^30`) and with `use` (`tid` a player, or any area that covers one). The server decides with the client's own rules (`oz`, `lz`): not yourself, party or guild members, nobody in town, nobody inside the sanctuary (the circle around the entrance) unless tagged, peaceful mode never attacks, prepared mode only attacks hostile players, predator attacks anyone. A refusal is a `no` with the client's wording. Damage to a player is x0.6; statuses a player puts on another player have half the power (for statuses that have a power, and damage over time) and half the duration. A hit on a player who was not hostile makes the attacker `hostile` (status, 20 s) and tags both for 10 s (a tagged player loses the sanctuary's protection, and cannot leave through a portal, waykeeper or recall). Recall is refused in the Depths ("You cannot recall in open PvP ground").

### Server → client

| `t` | Fields | Meaning |
|-----|--------|---------|
| `welcome` | `zone, channel, x, y, hp, res, arena, self, stats, exp, next, gold, build, inv, eq, disc, auto, bank` | Enter a zone; sent again on the same socket on every zone change (portal, `tp`, `recall`). `auto` is the full auto-hunt config (the client's defaults from `game.json`, or the last `cfg` sent): the client fills in nothing, so a missing `attack` stops the hunter from swinging. `stats` is the client's stat block (`maxHp, maxRes, atk, def, crit, critDmg, moveMul, atkIntervalMs, range, …`). |
| `snap` | see below | Every 50 ms. |
| `stats` | `level, stats, exp, next` | After a level-up or a gear change. |
| `inv` | `inv, eq, gold, ap, pcd, mcd` | The whole bag (`[Item]`), equipment (`{slot: Item}`), gold, appearance (follows the equipped weapon) and potion cooldowns left in ms. |
| `loot` | `gold, items` | What a kill gave (auto-collected into the bag); also the stacks a player who killed another in the Depths takes from the victim's bag (`gold` 0). |
| `build` | `build` | Learned skills after `learn`/`respec` (`{skills: {id: rank}, runes}`). |
| `disc` | `list` | Attuned waypoints (`wp:<zone>`), sent when you first stand by a waykeeper. |
| `life` | `life` | The client's whole life object (its `gp` is the character's Guild Points: balance, week and day counters, shop purchases, Guild Banner expiry). The server owns `prof` (`{mining, herbalism, fishing, smithing: {lv, xp}}`, level 1–50), `energy` (`{n, day}`, day = UTC day number) and `food` (`{kind: {t, until}}`); every other sub-object (home, season, cosmetics...) is the client's default, unsaved. Sent on join and after every change. |
| `asc` | `asc, ult` | Ascension (`{path, mastery, extra, loadouts, awake}`) and the ultimate gauge. Sent on join and after a path change. |
| `party` | `party` | `{leader, loot, members: [{id, name, level, job, stage, hp, mhp, on, zone, fx}]}`, or `null` after leaving. Sent to every member on each change. |
| `dng` | `run` | The run tracker, sent on every change and once a second: `{id, diff, stage, stages, stageName, left, elapsed (s), state: active/cleared, final, locked, seal, closeIn (s, once cleared), boss, bossLevel}`, or `null` after leaving. |
| `dinv` | `from, id, ms` | A duel challenge from `from` (character `id`), open for `ms`. |
| `duel` | `with, id, starts, ends` or `id, result` | A duel begins at `starts` (epoch ms, after a 3 s countdown) and ends by `ends` (2 min). Duellists may hit each other anywhere, without tags or hostility. A blow that would kill leaves the loser at 1 HP and ends it, as a win for the other (a forfeit or leaving after the countdown counts as a loss too; the winner takes the Elo `RatingDelta` from the loser); so do a forfeit, leaving the game, dying to something else, or drifting 700 px apart. `result` is the closing line. |
| `wbosses` | `list` | World bosses, on join and every 5 s: `[{type, zone, alive, hp (0-1), pvp}]` (`pvp` for the Depths' bosses). Whoever dealt at least 1% of a boss's health gets a reward when it falls, 3 a day (counted in `life.rw.wb`, reset at UTC midnight). |
| `dready` | `id, diff, from, ms, ok, wait` | A party's ready check (`ok` and `wait` are character ids); `id: null` ends it. |
| `bank` | `bank: {items, gold}` | The character's bank, after every bank op and when the panel opens (also in `welcome`). |
| `banklog` | `rows` | Last 50 bank moves, newest first: `{op, at (ms), detail: {base, qty} or {gold}}`. |
| `ah` | `list, total, page, claims, rates` | A market page: `[{id, item, price, seller, mine, expires}]`, `claims {gold, items}` waiting for you, `rates {feePct: 0, taxPct: 20}`. |
| `ahhist` | `rows` | Your last 50 sales and purchases: `[{item, qty, price, sold, at}]` (`price` after tax for sales). |
| `ahfair` | `uid, avg, n` | Average price per item over the last 20 sales of that item (`avg` null without sales). |
| `guild` | `guild, rank` | `{id, name, tag, emblem, desc, recruit, minLevel, motd, members: [{id, name, level, rank, online}], apps, capacity, level, ...}` and your rank, or `null` after leaving. Also `exp`, `next` (EXP to the next level, 0 at the tier's cap), `points` (building points left), `tier`, `bank`, `buildings {barracks, treasury, weaponry, kitchen, fortress}` and `log [{text, at}]` (newest first, 50 kept); `goals` stays empty. Capacity comes from the level (20, 25, ... ). Guild EXP comes from kills the members take part in (flat per kind). |
| `ginv` | `guild, tag, from, ms` | A guild invite. |
| `gdir` | `rows, applied` | Every guild (`{id, name, tag, emblem, desc, recruit, minLevel, members, capacity, level}`) and the ids you applied to. |
| `friends` | `list` | `[{id, name, level, job, state, online, zone, party}]`; `state` is `friend`, `in` (they asked) or `out` (you asked). Sent on join and after every change. |
| `presence` | `on, off` | Character ids of friends or guildmates who came online or went offline. |
| `fwhere` | `zone, x, y` | Where an online friend stands. |
| `mail` | `unread, list` | The newest 50 letters: `[{id, from, subject, body, at, gold, items, read, claimed}]` (`at` in ms). Sent on join and after every change. |
| `trade` | `trade` | `{with: {id, name}, mine: {items, gold, ok}, theirs: {items, gold, ok}}`, or `null` when it ends. |
| `tinv` | `from, id, ms` | A trade request, open for `ms`. |
| `pinv` | `from, id, ms` | A party invite, open for `ms`. |
| `pnear` | `list` | The party finder: players within 640 px (`{id, name, level, job, stage, dist, party}`, `party` = its size). |
| `combo` | `i, name` | Combo progress from level 70: your class's three skills in order, each within 2 s of the last. `i: 3` is the finisher, which strikes every monster around the target for the combo's multiplier and may fire fusion procs. |
| `ult` | `v` | The ultimate gauge (0–100) when its whole number changes: +1.5 per hit you land, +2 per hit taken, +3 per kill, once a path is chosen. Casting the path's ultimate (`use`) needs a full gauge, empties it, and scales `+20%` per milestone after the first. |
| `quests` | `q, prog, rep` | The quest log (`{active: {id: {p, at}}, done: {id: {n, day}}, hist, fs}`), progress per active quest (`{id: [n, …]}`) and reputation (`{faction: points}`). Sent on join and after every change. |
| `nodes` | `cd` | `[[nodeId, ms]]`: gathered nodes and when they regrow. |
| `sys` | `cue, text` | A system line in chat with a sound cue (`quest` accepted, `questdone`, `cache`, `upgrade_ok` after a forge). |
| `no` | `why` | A refused action; the client shows `why`. |
| `chat` | `ch, from, id, text` | A chat line. |
| `depthask` | `zone, level` | The player stepped on a portal into a Depths map and may enter (`level` is the minimum). The client answers with `depth enter` or stays out. A player below the level gets a `no` ("The Depths open at level N") instead. |
| `bounty` | `marks` | `[{id, name, n, x, y}]`: who has a bounty in this Depths map, their kill streak `n` and position (pixels). Sent on arrival, when a bounty starts or ends, and every 5 s while one stands; an empty list clears. |
| `pvprank` | `rows, me` | `rows` the top 50 of the asked tab (`{id, name, job, stage, level, rating, kills, honor, duels_won, arena_kills, bg_won}`); `me` is `{rating, kills, deaths, honor, honor_spent, duels_won, duels_lost, arena_kills, bg_won, bg_lost}` with the real kills, deaths and honour and zeros (`rating` 1000) for what is not built. |
| `rank` | `v` | `{cat, f, rows, me, total, ends}`: up to 100 rows `{r, id, name, job, stage, v, v2, badges}` (guild rows carry `tag` instead of `job`), the asker's own row `me` (or `null`), the number of ranked entries and `ends` (0: no reset). |
| `rankcard` | `card` | `{name, job, stage, level, uuid, path, guild, tag, online, power, badges}`; `power` is 0 and `badges` empty for now. |
| `rankguild` | `g, held, badges` | `{id, name, tag, emblem, desc, recruit, minLevel, level, members, capacity, gpWeek}`; `held` 0, `badges` empty. |
| `mq` | `mode, n?, waited?` | The line you are in: `mode` (`ranked`, `ranked2`, `bg`), `n` players waiting, `waited` ms so far; an empty `mode` clears it. |
| `mfound` | `mode, ms, ok` | A match was found: answer within `ms` (`ok` once you accepted); an empty `mode` withdraws the offer. A player who does not answer or declines leaves the line, the others go back in with their old place. |
| `match` | `v` | The match bar: `{mode, side, teams: [{ids, names, score, kills, deaths}, {…}], shrine (team holding it, -1 free), starts, ends (ms from now), result?: won/lost/draw}`; `null` once everyone is sent home 6 s after the end. Matches are private copies of the arena: rated duel (5 s countdown, 3 min, one fall decides, the fallen stay down), rated 2v2 (the same, a team is beaten when both fall), Shrine Clash (10 s countdown, 6 min, 3v3: a kill is 2 points, a team alone at the centre shrine scores 1 per 5 s, 40 wins, respawn at the base after 5 s). Win: rating by the usual delta and 20 honour (loss 5 honour); Shrine Clash 60 honour and 200 gold (loss 20 honour). |
| `pong` | `c` | Reply to `ping`. |
| `kick` | `reason` | The client shows the reason and stops reconnecting. Sent before the server closes. |

`snap` fields (all optional except `k`, `a`, `x`, `y`, `me`):

| Field | Shape | Meaning |
|-------|-------|---------|
| `k` | int | Server tick (`ms / 50`), used for interpolation. |
| `a` | int | Last applied `in.s`; the client replays newer inputs on top of `x`,`y`. |
| `x`, `y` | number | Authoritative own position. |
| `me` | `{st, dead, hp, res, exp, tgt, atk, xp?}` | Own state. `st` = `[[statusIndex, msLeft]]` (index in the client's status list). `dead` = ms until auto-revive (0 alive), `atk` = 1 while attacking, `xp` = EXP gained since the last snap (shown as a float). |
| `add` | `[Entity]` | Entities that became visible. Players: `{id, name, job, level, stage, ap, x, y, d, hp, mhp, st}`; monsters also `mt` (monster id). |
| `rm` | `[id]` | Entities no longer visible. |
| `mv` | `[[id, x, y, dir, moving]]` | Movement of others. `dir`: 0 down, 1 left, 2 right, 3 up. |
| `hp` | `[[id, hp, mhp, st]]` | HP or status changes. `st` (also in `add`) is the status bitmask: a number while every index is below 32, else an array of 32-bit words. `hp <= 0` plays the death animation. |
| `ev` | `[[id, kind, ...]]` | Events: `[id, 0, targetId]` attack swing, `[id, 1, ability, castMs, stage]` cast start, `[id, 3, level]` level-up, `[id, 4, ability, x, y, targetId, key, ...chainIds]` skill effect (`ability` = index in the client's ability list). |
| `dm` | `[[target, amount, flags, source]]` | Damage numbers. `flags`: 1 crit, 2 miss (a monster blow you dodged: your `dodge` stat plus evasion, at most 40%), 4 heal, 32 absorbed by a shield (the amount is what got through). |

Monster ids start at `2^30`, so they never collide with character ids. `dm` entries on a player have the attacking player's id as `source` in open PvP.

### Item

`{uid, base, rar, ilvl, aff, up, qty, set?, bd?}`: `base` is a catalog id (`game.json` `items.list`), `rar`
0-6 (Common..Divine), `aff` the rolled `[[stat, value]]` bonuses, `up` the upgrade level, `set` the set name
(rare and above), `bd: 1` bound. Rolls, loot, gear stats, equip checks and prices are the client's own rules,
ported to `internal/domain/item` and checked against vectors the client computed (`tools/extract-data.mjs`).
