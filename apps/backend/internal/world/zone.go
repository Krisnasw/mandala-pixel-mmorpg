package world

import (
	"errors"
	"math"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/combat"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/movement"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/progression"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/gamedata"
)

// Event kinds in snap.ev ([actor, kind, arg]), as the client's snap handler reads them (1 is a skill
// cast start there, so a level-up must not use it).
const (
	evAttack  = 0
	evLevelUp = 3
)

const targetSearchSlack = 70 // the client's auto-target radius beyond weapon range

type zone struct {
	w        *World
	def      *gamedata.Zone
	players  map[int64]*Player
	monsters map[int64]*monster
	nextID   int64                 // last monster id handed out outside a dungeon run (boss adds)
	dm       [][]any               // this tick's damage: [target, amount, flags, source]
	ev       [][]any               // this tick's events
	grid     map[gridKey][]gridEnt // snapshot interest grid, rebuilt each broadcast

	bountyAt int64       // next time the bounty marks are resent (their positions move)
	run      *dungeonRun // set on a dungeon run's private copy of its zone
	home     int64       // set on a home: its owner's character id (home.go)
	pro      *proRun     // set on a player's private copy of the prologue zone (prologue.go)
}

func newZone(w *World, def *gamedata.Zone) *zone {
	z := &zone{w: w, def: def, players: map[int64]*Player{}, monsters: map[int64]*monster{}}
	next := int64(monsterIDBase)
	for _, a := range w.deps.Data.Spawns[def.ID] {
		md := w.deps.Data.Monsters[a.Type]
		if def.Depth != nil {
			md = md.InDepths() // the Depths' tougher monsters (the client's DEPTH_MONSTER)
		}
		for range a.Count {
			next++
			m := &monster{id: next, def: md, area: a}
			z.spawn(m)
			z.monsters[m.id] = m
		}
	}
	wb := w.deps.Data.WorldBosses
	for _, b := range wb.List {
		if md := w.deps.Data.Monsters[b.Type]; b.Zone == def.ID && md != nil {
			next++
			m := &monster{id: next, def: md.Scaled(wb.HPMul, 1, 1, 1, 0), area: gamedata.SpawnArea{Type: b.Type, Count: 1, TX: b.TX, TY: b.TY}, world: true}
			z.spawn(m)
			z.monsters[m.id] = m
		}
	}
	z.nextID = next
	return z
}

func (z *zone) event(actor int64, kind int, arg any) { z.ev = append(z.ev, []any{actor, kind, arg}) }

func (z *zone) damage(target int64, h combat.Hit, source int64) {
	z.dm = append(z.dm, []any{target, h.Amount, h.Flags, source})
}

// forget drops a leaving player from every monster that targets it.
func (z *zone) forget(id int64) {
	for _, m := range z.monsters {
		if m.target == id {
			m.dropTarget()
		}
	}
}

func (z *zone) tick(now int64) {
	dt := float64(movement.TickMs) / 1000
	for _, p := range z.players {
		z.tickPlayer(p, now, dt)
	}
	for _, m := range z.monsters {
		z.tickMonster(m, now, dt)
	}
	z.tickBounty(now)
}

// startAttack mirrors the client: with no live target, pick the nearest monster within range+70.
func (z *zone) startAttack(p *Player, now int64) {
	if v := z.players[p.target]; v != nil { // a player target: the PvP rules decide, the nearest monster is not a fallback
		if why := z.w.pvpBlock(p, v, now); why != "" {
			z.w.refuse(p, errors.New(why))
			p.attacking = false
			return
		}
		p.attacking, p.lastCombat = true, now
		return
	}
	if m := z.monsters[p.target]; m == nil || !m.alive() {
		p.target = 0
		best := p.stats.Range + targetSearchSlack
		for id, m := range z.monsters {
			if !m.alive() {
				continue
			}
			if d := math.Hypot(m.x-p.x, m.y-p.y) - m.def.Radius; d < best {
				best, p.target = d, id
			}
		}
	}
	if p.target != 0 {
		p.attacking, p.lastCombat = true, now
	}
}

func (z *zone) tickPlayer(p *Player, now int64, dt float64) {
	if !p.alive() {
		if now >= p.deadUntil {
			z.revive(p)
		}
		return
	}
	if p.attacking {
		z.attack(p, now, dt)
	}
	z.w.tickAura(p, now)
	z.w.tickPet(p, now)
	z.w.tickPlayerEffects(p, now, dt)
	z.w.tickCast(p, now)
	p.regen(now, dt)
	z.w.tickFood(p, now)
	z.w.regenResource(p, now, dt)
	z.w.attune(p)
	z.w.questVisit(p)
	z.w.checkPortal(p) // last: it may move the player to another zone
}

// attack walks the player into range, then swings on its attack interval. The client reconciles to the
// server's position while this approach runs.
func (z *zone) attack(p *Player, now int64, dt float64) {
	if v := z.players[p.target]; v != nil {
		z.attackPlayer(p, v, now, dt)
		return
	}
	m := z.monsters[p.target]
	if m == nil || !m.alive() {
		p.attacking = false
		return
	}
	reach := p.stats.Range + reachSlack
	if gap := math.Hypot(m.x-p.x, m.y-p.y) - m.def.Radius; gap > reach {
		step := movement.Round2(approachSpeed * dt * p.stats.MoveMul)
		if x, y, d, ok := movement.Toward(z.def, p.x, p.y, m.x, m.y, min(step, gap-reach+1)); ok {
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
	p.nextSwing, p.lastCombat = now+int64(p.stats.AtkIntervalMs*p.fx.intervalMul()), now
	hit := combat.Roll(combat.Attack{Atk: p.stats.Atk * p.fx.atkMul() * m.fx.takeMul(""), Mul: 1,
		CritPct: p.stats.Crit + p.fx.sum("focus", 100), CritDmg: p.stats.CritDmg + p.fx.sum("ferocity", 1)},
		m.def.Def*m.fx.defMul(), z.w.deps.Rand)
	z.event(p.char.ID, evAttack, m.id)
	z.w.gainRage(p, z.w.deps.Data.Abilities.RagePerHit)
	z.damage(m.id, hit, p.char.ID)
	z.hurtMonster(m, p, hit.Amount, now)
	z.w.afterHit(p, m, hit.Amount, now)
	z.w.procs(p, "attack", "", m.id, now)
}

func (z *zone) hurtMonster(m *monster, by *Player, dmg int, now int64) {
	z.w.eventHit(m, by, dmg)
	m.hp -= dmg
	m.hpDirty = true
	if m.world {
		if m.dmg == nil {
			m.dmg = map[int64]int{}
		}
		m.dmg[by.char.ID] += dmg
	}
	ult := z.w.deps.Data.Abilities.Asc
	z.w.gainUlt(by, ult.UltPerHit) // shortcut: damage over time ticks charge too
	if m.hp > 0 {
		if m.state != chase {
			m.state, m.target = chase, by.char.ID
		}
		return
	}
	m.hp, m.state, m.target = 0, dead, 0
	m.hideAt, m.respawnAt = now+corpseMs, now+int64(m.def.RespawnMs)
	if z.run != nil { // dungeon monsters stay dead
		m.respawnAt = math.MaxInt64
	}
	by.attacking = false
	z.dismissAdds(m, now)
	if z.pro != nil { // the prologue pays in its own rewards
		z.pro.kill(m)
		return
	}
	share := z.w.partyNear(by, m.x, m.y, partyShareRng)
	for _, o := range share {
		exp := partyExp(progression.KillExp(o.char.Level, m.def.Level, int64(m.def.Exp)), len(share))
		if !z.w.rewardsOff(z, o) {
			z.w.gainExp(o, z.w.petExp(o, z.w.expBonus(o, exp)))
		}
		z.w.guildKill(o, m)
		z.w.questKill(o, m.def.ID)
		z.w.trackKill(o, m, share)
	}
	gold, drop := m.def.Rates()
	if isDark(m.def.ID) {
		drop *= z.w.omenMul("restless_dead", "darkDrop")
	}
	if looter := z.w.looter(by, share); !z.w.rewardsOff(z, looter) {
		z.w.giveLoot(looter, m.def.Level, m.def.Elite, drop, gold)
	}
	z.w.gainUlt(by, ult.UltPerKill)
	if z.run != nil {
		z.w.dungeonKill(z.run)
	}
	if m.world {
		z.w.worldBossDown(z, m, share)
	}
	z.w.eventKill(m)
}

func (z *zone) hurtPlayer(p *Player, dmg int, now int64) { z.hurtPlayerBy(p, dmg, now, nil) }

// hurtPlayerBy deals damage to a player; by is the player who dealt it (nil for monsters), who is
// credited when this kills.
func (z *zone) hurtPlayerBy(p *Player, dmg int, now int64, by *Player) {
	p.hp -= float64(dmg)
	if z.pro != nil { // nobody falls in the prologue before the scripted fall
		p.hp = max(p.hp, 1)
	}
	z.w.gainRage(p, z.w.deps.Data.Abilities.RagePerHitTaken)
	z.w.gainUlt(p, z.w.deps.Data.Abilities.Asc.UltPerHurt)
	p.lastCombat, p.hpDirty = now, true
	if p.hp > 0 {
		return
	}
	if by != nil && z.w.dueling(by, p, now) {
		z.w.duelLost(p, by)
		return
	}
	if by == nil && z.w.petRevive(p, now) {
		return
	}
	p.hp, p.deadUntil, p.attacking, p.cast, p.fx, p.shield = 0, now+autoReviveMs, false, nil, effects{}, 0
	z.forget(p.char.ID)
	if by != nil && by.match != nil && by.match == p.match {
		z.w.matchKill(p.match, by, p, now)
	} else if by != nil && p.arena && by.arena {
		z.w.arenaKill(by, p, now)
	} else if by != nil {
		z.w.pvpKill(by, p, now)
	} else if p.streak > 0 || p.bounty { // any death ends the streak and its bounty
		p.streak, p.bounty, z.bountyAt = 0, false, 0
	}
}

// revive brings a dead player back at the zone spawn with full HP and resource.
func (z *zone) revive(p *Player) {
	p.deadUntil = 0
	p.hp, p.res = p.stats.MaxHP, p.stats.MaxRes
	p.x, p.y = gamedata.TileCenter(z.def.Spawn.TX), gamedata.TileCenter(z.def.Spawn.TY)
	if r := z.run; r != nil && r.final && r.state == "active" && len(r.m.Respawn) > 0 { // at the boss's gate
		t := r.m.Respawn[int(p.char.ID%int64(len(r.m.Respawn)))]
		p.x, p.y = gamedata.TileCenter(t.TX), gamedata.TileCenter(t.TY)
	}
	if p.arena { // back in the fight: a match team returns to its base, and a moment of protection
		if m := p.match; m != nil {
			p.x, p.y = m.spawn(p)
		}
		p.shieldUntil = z.w.nowMs() + arenaShieldMs
	}
	p.moved, p.hpDirty = true, true
	p.attacking, p.target = false, 0
}

// inTown reports whether a point is in this zone's safe town area.
func (z *zone) inTown(x, y float64) bool { return z.w.deps.Data.InTown(z.def.ID, x, y) }

func (z *zone) nearestPlayer(x, y, within float64) *Player {
	var best *Player
	for _, p := range z.players {
		if !p.alive() || z.inTown(p.x, p.y) {
			continue
		}
		if d := math.Hypot(p.x-x, p.y-y); d < within {
			best, within = p, d
		}
	}
	return best
}
