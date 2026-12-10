package world

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/combat"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/movement"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/pvp"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/skill"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/gamedata"
)

const (
	bountyResendMs = 5_000 // shortcut: marks carry positions, so they are resent on a timer, not on every step
	hostileStatus  = "hostile"
	startRating    = 1000 // the backend's own: every rating starts here
	// pvpDropChance is the chance each bag stack drops when its owner dies to a player in the Depths.
	// shortcut: the project's own number, the real game's rule is unknown; tune it when it is known.
	pvpDropChance = 1.0 / 3
)

var (
	errNoRecallPvp = errors.New("You cannot recall in open PvP ground") // the client's own text
	errNoLeavePvp  = errors.New("You cannot leave while you are fighting another player")
	errNotThere    = errors.New("That player is not there")
)

// pvpState is the saved open-PvP record of a character.
type pvpState struct {
	Kills, Deaths, Honor int64
	HonorSpent           int64 // spent in the honour shop; Honor stays the lifetime total
	Rating               int
	DuelsWon, DuelsLost  int64
	ArenaKills           int64
	BgWon, BgLost        int64
}

// mode is the player's PvP mode (prepared until the client says otherwise, as the client's iz).
func (p *Player) mode() pvp.Mode { return pvp.CleanMode(string(p.pvpMode)) }

// hostile is the client's isHostile: the "hostile" status is on.
func (p *Player) hostile() bool { return p.fx.byID(hostileStatus) != nil }

// fighter is the player as the client's oz reads it.
func (w *World) fighter(p *Player) pvp.Fighter {
	d := w.deps.Data
	return pvp.Fighter{ID: p.char.ID, Party: p.party, Guild: w.guildOfChar[p.char.ID], TagUntil: p.tagUntil,
		InTown: d.InTown(p.zone.def.ID, p.x, p.y), InSanctuary: d.InSanctuary(p.zone.def.ID, p.x, p.y)}
}

// pvpRule is the client's rB for a zone; no duel zone is known to the backend yet, so anything outside
// the Depths is safe.
func (w *World) pvpRule(z *zone) pvp.Rule { return pvp.RuleOf(z.def.Depth != nil, false) }

// pvpBlock says why a may not attack v right now, "" when it may: the client's canAttack (oz and lz),
// plus the checks the client makes by looking (same zone, both alive).
func (w *World) pvpBlock(a, v *Player, now int64) string {
	switch {
	case a == v:
		return "You cannot attack yourself"
	case v.zone != a.zone || w.players[v.char.ID] != v:
		return errNotThere.Error()
	case !a.alive() || !v.alive():
		return errNotThere.Error()
	case w.dueling(a, v, now): // a duel goes before any zone rule (the client's oz)
		return ""
	case a.arena && v.arena: // so does the arena: only teams and the just returned are safe
		return w.arenaBlock(a, v, now)
	}
	if why := pvp.Block(w.fighter(a), w.fighter(v), w.pvpRule(a.zone), now); why != "" {
		return why
	}
	return pvp.ModeBlock(a.mode(), v.hostile())
}

// pvpDamage scales a hit against a player (the client's PVP_DAMAGE).
func pvpDamage(amount int) int {
	if amount <= 0 {
		return amount
	}
	return max(1, int(math.Round(float64(amount)*pvp.DamageMul)))
}

// strike marks a landed hit between two players: both are tagged, and a hit on a player who was not
// hostile makes the attacker hostile (predator mode is the only way to land one).
func (w *World) strike(a, v *Player, now int64) {
	a.tagUntil, v.tagUntil = now+pvp.TagMs, now+pvp.TagMs
	a.lastCombat, v.lastCombat = now, now
	if !v.hostile() {
		w.makeHostile(a, now)
	}
}

func (w *World) makeHostile(p *Player, now int64) {
	if i, d := w.deps.Data.Abilities.Status(hostileStatus); d != nil {
		p.fx.add(i, d, now+int64(d.Ms), 1, d.Pow, 0, p.char.ID, now)
		p.hpDirty = true
	}
}

// attackPlayer is a basic attack on a player: walks into range and swings like one on a monster, with
// the same roll, scaled by the PvP damage factor.
func (z *zone) attackPlayer(p, v *Player, now int64, dt float64) {
	w := z.w
	if why := w.pvpBlock(p, v, now); why != "" {
		w.refuse(p, errors.New(why))
		p.attacking = false
		return
	}
	reach := p.stats.Range + reachSlack
	if gap := math.Hypot(v.x-p.x, v.y-p.y) - playerRadius; gap > reach {
		step := movement.Round2(approachSpeed * dt * p.stats.MoveMul)
		if x, y, d, ok := movement.Toward(z.def, p.x, p.y, v.x, v.y, min(step, gap-reach+1)); ok {
			p.x, p.y, p.moved = x, y, true
			if d >= 0 {
				p.dir = d
			}
		}
		return
	}
	if now < p.nextSwing {
		return
	}
	p.nextSwing = now + int64(p.stats.AtkIntervalMs*p.fx.intervalMul())
	hit := combat.Roll(combat.Attack{Atk: p.stats.Atk * p.fx.atkMul() * v.fx.takeMul(""), Mul: 1,
		CritPct: p.stats.Crit + p.fx.sum("focus", 100), CritDmg: p.stats.CritDmg + p.fx.sum("ferocity", 1)},
		v.stats.Def*v.fx.defMul(), w.deps.Rand)
	z.event(p.char.ID, evAttack, v.char.ID)
	w.gainRage(p, w.deps.Data.Abilities.RagePerHit)
	w.hitPlayer(p, v, hit, now)
}

// hitPlayer lands a rolled hit on a player: PvP scaling, the victim's barrier, damage numbers, tags and
// hostility, lifesteal and ultimate charge for the attacker.
func (w *World) hitPlayer(a, v *Player, hit combat.Hit, now int64) {
	z := a.zone
	hit.Amount = pvpDamage(hit.Amount)
	var extra int
	hit.Amount, extra = w.absorb(v, hit.Amount)
	hit.Flags |= extra
	z.damage(v.char.ID, hit, a.char.ID)
	if w.dueling(a, v, now) || a.arena { // no tags or hostility for a duel or in the arena
		a.lastCombat, v.lastCombat = now, now
	} else {
		w.strike(a, v, now)
	}
	w.gainUlt(a, w.deps.Data.Abilities.Asc.UltPerHit)
	w.leech(a, hit.Amount)
	w.gainUlt(v, w.deps.Data.Abilities.Asc.UltPerHurt)
	w.gainRage(v, w.deps.Data.Abilities.RagePerHitTaken)
	z.hurtPlayerBy(v, hit.Amount, now, a)
}

// pvpStatus is the nerf a status gets against a player (the client's gPe with n.pvp): its power (for
// the statuses that have one, and damage over time) and its duration are halved.
func pvpStatus(def *skill.StatusDef, pow, ms, dps float64) (float64, float64, float64) {
	if def.Pow != 0 || def.Dot != 0 {
		pow *= pvp.StatusMul
		dps *= pvp.StatusMul
	}
	return pow, ms * pvp.StatusMul, dps
}

// playersNear lists the players a hit by p may reach: alive, within r of a point (their body counts),
// allowed by the PvP rules, nearest first; first, when set, goes to the front.
func (z *zone) playersNear(p *Player, x, y, r float64, first int64, now int64) []*Player {
	var out []*Player
	for _, o := range z.players {
		if o != p && math.Hypot(o.x-x, o.y-y)-playerRadius <= r && z.w.pvpBlock(p, o, now) == "" {
			out = append(out, o)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if (out[i].char.ID == first) != (out[j].char.ID == first) {
			return out[i].char.ID == first
		}
		di, dj := math.Hypot(out[i].x-x, out[i].y-y), math.Hypot(out[j].x-x, out[j].y-y)
		if di != dj {
			return di < dj
		}
		return out[i].char.ID < out[j].char.ID
	})
	return out
}

// pvpKill is the one place a death by a player is handled: the record, honour, streak and bounty of the
// killer, the victim's death count, then the death penalty hook.
func (w *World) pvpKill(killer, victim *Player, now int64) {
	z := victim.zone
	victim.pvp.Deaths++
	victim.streak = 0
	ended := victim.bounty
	victim.bounty = false

	killer.pvp.Kills++
	w.count(killer, "pvp", 1)
	honor := int64(pvp.KillHonor(killer.char.Level, victim.char.Level, killer.lastKill[victim.char.ID], now))
	killer.lastKill[victim.char.ID] = now
	if ended {
		honor += pvp.BountyHonor
	}
	killer.pvp.Honor += honor
	var started bool
	killer.streak, started = pvp.Streak(killer.streak)
	if started {
		killer.bounty = true
	}
	w.gainUlt(killer, w.deps.Data.Abilities.Asc.UltPerKill)

	w.sys(killer, "", fmt.Sprintf("You defeated %s: +%d honour.", victim.char.Name, honor))
	w.sys(victim, "", fmt.Sprintf("%s defeated you.", killer.char.Name))
	if ended {
		w.zoneSys(z, fmt.Sprintf("%s has ended the rampage of %s and claims the bounty: +%d honour.",
			killer.char.Name, victim.char.Name, pvp.BountyHonor)) // the client's bountyEnd
	}
	if started {
		w.zoneSys(z, fmt.Sprintf("%s has defeated %d players in a row. There is a bounty on them, and the map shows where they are.",
			killer.char.Name, killer.streak)) // the client's bountyStart
	}
	if ended || started {
		z.bountyAt = 0
	}
	if to := w.pvpDeathPenalty(victim, killer); to != nil {
		w.savePair(victim, to) // the dropped stacks leave one bag and enter the other in one transaction
		if to != killer {
			w.save(killer.char.ID, killer.progress())
		}
		return
	}
	w.save(killer.char.ID, killer.progress())
	w.save(victim.char.ID, victim.progress())
}

// pvpDeathPenalty is what dying to a player costs: each bag stack the victim holds (not worn gear, not
// gold, not bound items, which trade and mail refuse too) drops whole with chance pvpDropChance into the
// bag of whoever the party's loot rule picks for the killer, since the client has no ground items. A
// stack the receiver's bag cannot hold whole stays with the victim. It returns the receiver, nil when
// nothing moved. The caller saves both bags together.
func (w *World) pvpDeathPenalty(victim, killer *Player) *Player {
	r := w.deps.Data.Items
	to := w.looter(killer, w.partyNear(killer, victim.x, victim.y, partyShareRng))
	toBag := to.bag.Clone()
	var lost, got []item.Item
	var gone []string
	for _, it := range victim.bag.Inv {
		if it.Bd != 0 || w.deps.Rand.Float64() >= pvpDropChance {
			continue
		}
		trial := toBag.Clone()
		added, short := r.Add(&trial, []item.Item{it}, newUID)
		if short > 0 || len(added) == 0 {
			continue // does not fit whole: the victim keeps it
		}
		toBag = trial
		gone = append(gone, it.UID)
		lost = append(lost, it)
		got = append(got, added...)
	}
	if len(lost) == 0 {
		return nil
	}
	for _, uid := range gone {
		it, _ := victim.bag.Peek(uid)
		_, _ = victim.bag.Take(uid, it.Qty)
	}
	to.bag = toBag
	names := make([]string, len(lost))
	for i, it := range lost {
		names[i] = it.Base
		if d := r.Def(it.Base); d != nil {
			names[i] = d.Name
		}
		if it.Qty > 1 {
			names[i] += fmt.Sprintf(" \u00d7%d", it.Qty)
		}
	}
	w.sys(victim, "", "You lost: "+strings.Join(names, ", ")+".")
	w.send(to.conn, map[string]any{"t": "loot", "gold": 0, "items": got})
	w.sendInv(victim)
	w.sendInv(to)
	return to
}

func (w *World) zoneSys(z *zone, text string) {
	for _, o := range z.players {
		w.sys(o, "", text)
	}
}

// bountyMarks is the client's `bounty.marks`: who has a bounty in this zone and where ({id, name, n, x, y},
// pixels).
func (z *zone) bountyMarks() []map[string]any {
	marks := []map[string]any{}
	for _, o := range z.players {
		if o.bounty && o.alive() {
			marks = append(marks, map[string]any{"id": o.char.ID, "name": o.char.Name, "n": o.streak, "x": o.x, "y": o.y})
		}
	}
	sort.Slice(marks, func(i, j int) bool { return marks[i]["id"].(int64) < marks[j]["id"].(int64) })
	return marks
}

// sendBounty tells everyone in a Depths map where the bounties are (an empty list clears them).
func (z *zone) sendBounty() {
	if z.def.Depth == nil {
		return
	}
	msg := map[string]any{"t": "bounty", "marks": z.bountyMarks()}
	for _, o := range z.players {
		z.w.send(o.conn, msg)
	}
}

// sendBountyTo gives a player entering a Depths map the bounties standing there.
func (w *World) sendBountyTo(p *Player) {
	if p.zone.def.Depth != nil {
		w.send(p.conn, map[string]any{"t": "bounty", "marks": p.zone.bountyMarks()})
	}
}

// tickBounty resends the marks while a bounty stands, so the map follows its holder.
func (z *zone) tickBounty(now int64) {
	if z.def.Depth == nil || now < z.bountyAt {
		return
	}
	z.bountyAt = now + bountyResendMs
	z.sendBounty()
}

// pvpOp applies one "pvp" message: the mode, rankings, duels, the arena and matches. Anything else (the
// honour shop) is refused until it is built.
func (w *World) pvpOp(p *Player, in Input) {
	switch in.Op {
	case "pmode":
		switch pvp.Mode(in.Mode) {
		case pvp.Peaceful, pvp.Prepared, pvp.Predator:
			p.pvpMode = pvp.Mode(in.Mode)
		}
	case "rank":
		w.sendPvpRank(p, in.By)
	case "buy":
		if err := w.honorBuy(p, in.Base); err != nil {
			w.refuse(p, err)
		}
	case "duel", "accept", "decline", "forfeit":
		if err := w.duelOp(p, in); err != nil {
			w.refuse(p, err)
		}
	case "arena", "leave", "queue", "unqueue", "maccept", "mdecline":
		w.arenaOp(p, in)
	default:
		w.refuse(p, errNotYet)
	}
}

// rankTabs are the client's ranking tabs.
var rankTabs = map[string]bool{"rating": true, "kills": true, "duels_won": true, "arena_kills": true, "bg_won": true}

const rankRows = 50

// sendPvpRank answers the rankings panel: the top characters by the tab's column (as last saved) and the
// player's own live record.
func (w *World) sendPvpRank(p *Player, by string) {
	if !rankTabs[by] {
		by = "rating"
	}
	me := map[string]any{"rating": p.pvp.Rating, "kills": p.pvp.Kills, "deaths": p.pvp.Deaths, "honor": p.pvp.Honor, "honor_spent": p.pvp.HonorSpent,
		"duels_won": p.pvp.DuelsWon, "duels_lost": p.pvp.DuelsLost, "arena_kills": p.pvp.ArenaKills, "bg_won": p.pvp.BgWon, "bg_lost": p.pvp.BgLost}
	id := p.char.ID
	reply := func(rows []map[string]any) {
		if o := w.players[id]; o != nil {
			w.send(o.conn, map[string]any{"t": "pvprank", "rows": rows, "me": me})
		}
	}
	if w.deps.Social == nil {
		reply([]map[string]any{})
		return
	}
	w.async(func(ctx context.Context) func() {
		list, err := w.deps.Social.PvpRanks(ctx, by, rankRows)
		if err != nil {
			w.deps.Log.Printf("pvp ranks: %v", err)
		}
		rows := []map[string]any{}
		for _, r := range list {
			rows = append(rows, map[string]any{"id": r.ID, "name": r.Name, "job": r.Job, "stage": r.Stage,
				"level": r.Level, "rating": r.Rating, "kills": r.Kills, "honor": r.Honor, "duels_won": r.DuelsWon,
				"arena_kills": r.ArenaKills, "bg_won": r.BgWon})
		}
		return func() { reply(rows) }
	})
}

// depthOp applies "depth": "enter" confirms the Depths portal the player was asked about.
func (w *World) depthOp(p *Player, in Input) {
	if in.Op != "enter" || p.depthTo == nil {
		return
	}
	pt := *p.depthTo
	p.depthTo = nil
	if !p.alive() || p.zone.def.PortalAt(p.x, p.y) == nil || p.zone.def.PortalAt(p.x, p.y).To != pt.To {
		return // the player stepped away since it was asked
	}
	if why := w.deps.Data.CanEnter(pt.To, p.char.Level); why != "" {
		w.refuse(p, errors.New(why))
		return
	}
	w.transfer(p, pt.To, gamedata.TileCenter(pt.ToTX), gamedata.TileCenter(pt.ToTY))
}

// honorShop is the client's cT: what honour buys, base -> price. No level or rank gate, no limit.
var honorShop = map[string]int64{"upgrade_stone": 30, "gl_helm": 400, "gl_amulet": 400, "gl_ring": 400,
	"gl_cloak": 400, "conquerors_medal": 1500}

var errHonorShort = errors.New("Not enough honour")

// honorBuy is {t:"pvp", op:"buy", base}: spends honour (Honor - HonorSpent) on one item for the bag. The
// bag and the spent total are one character row, so one save keeps them together.
func (w *World) honorBuy(p *Player, base string) error {
	price, ok := honorShop[base]
	if !ok {
		return errNotSold
	}
	if p.pvp.Honor-p.pvp.HonorSpent < price {
		return errHonorShort
	}
	r := w.deps.Data.Items
	// ilvl is the buyer's level: the client's shop shows no item level, so this is the project's own choice.
	trial := p.bag.Clone()
	if _, lost := r.Add(&trial, []item.Item{r.Roll(w.deps.Rand, base, p.char.Level, 0)}, newUID); lost > 0 {
		return item.ErrBagFull
	}
	p.bag = trial
	p.pvp.HonorSpent += price
	w.sendInv(p)
	w.sendPvpRank(p, "rating")
	w.save(p.char.ID, p.progress())
	return nil
}
