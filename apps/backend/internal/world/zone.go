package world

import (
	"math"
	"math/rand/v2"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/game"
)

const (
	playerRadius    = 10   // client collision box half-size
	corpseMs        = 3000 // how long a dead monster stays visible before it is removed
	idleWanderSpeed = 0.4  // fraction of monster speed while wandering
	returnSpeed     = 1.6  // fraction of monster speed while walking home after a leash break
	meleeSlack      = 12   // extra reach so attacks don't miss on rounding at the edge of range
)

type monsterState int

const (
	idle monsterState = iota
	chase
	returning
	dead
)

type Monster struct {
	id               int64
	def              *game.Monster
	area             game.SpawnArea
	x, y             float64
	homeX, homeY     float64
	dir              int
	hp               int
	state            monsterState
	target           int64
	wanderX, wanderY float64
	nextWander       int64
	nextAttack       int64
	windupUntil      int64
	hideAt           int64
	respawnAt        int64
	visible          bool
	moved, moving    bool
	hpDirty          bool
}

func (m *Monster) alive() bool { return m.state != dead }
func (m *Monster) dropTarget() {
	if m.state == chase {
		m.state, m.target, m.windupUntil = returning, 0, 0
	}
}

type Zone struct {
	w        *World
	def      *game.Zone
	players  map[int64]*Player
	monsters map[int64]*Monster
	dm       [][]any
	ev       [][]any
}

func newZone(w *World, def *game.Zone) *Zone {
	z := &Zone{w: w, def: def, players: map[int64]*Player{}, monsters: map[int64]*Monster{}}
	next := int64(monsterIDBase)
	for _, a := range w.data.Spawns[def.ID] {
		md := w.data.Monsters[a.Type]
		for range a.Count {
			next++
			m := &Monster{id: next, def: md, area: a}
			z.placeMonster(m)
			z.monsters[m.id] = m
		}
	}
	return z
}

func (z *Zone) event(e []any) { z.ev = append(z.ev, e) }

// randomPoint picks a walkable pixel inside a spawn area (falls back to its centre).
func (z *Zone) randomPoint(a game.SpawnArea) (float64, float64) {
	cx, cy := game.TileCenter(a.TX), game.TileCenter(a.TY)
	r := float64(a.R * game.TileSize)
	for range 30 {
		ang, d := rand.Float64()*2*math.Pi, math.Sqrt(rand.Float64())*r
		x, y := game.Round2(cx+math.Cos(ang)*d), game.Round2(cy+math.Sin(ang)*d)
		if !z.def.Blocked(x, y) {
			return x, y
		}
	}
	return cx, cy
}

func (z *Zone) placeMonster(m *Monster) {
	m.x, m.y = z.randomPoint(m.area)
	m.homeX, m.homeY = m.x, m.y
	m.hp, m.state, m.target, m.visible = m.def.HP, idle, 0, true
	m.wanderX, m.wanderY = m.x, m.y
	m.windupUntil, m.nextAttack = 0, 0
}

// moveToward walks an entity up to dist pixels toward (tx, ty), sliding along walls per axis like players.
func (z *Zone) moveToward(x, y, tx, ty, dist float64) (float64, float64, int, bool) {
	dx, dy := tx-x, ty-y
	l := math.Hypot(dx, dy)
	if l < 0.5 {
		return x, y, -1, false
	}
	s := min(dist, l) / l
	nx, ny := game.Round2(x+dx*s), game.Round2(y+dy*s)
	moved := false
	if !z.def.Blocked(nx, y) {
		x, moved = nx, true
	}
	if !z.def.Blocked(x, ny) {
		y, moved = ny, true
	}
	d := 0
	if math.Abs(dx) >= math.Abs(dy) {
		if dx < 0 {
			d = 1
		} else {
			d = 2
		}
	} else if dy < 0 {
		d = 3
	}
	return x, y, d, moved
}

func (z *Zone) tick(now int64) {
	dt := float64(game.TickMs) / 1000
	for _, p := range z.players {
		z.tickPlayer(p, now, dt)
	}
	for _, m := range z.monsters {
		z.tickMonster(m, now, dt)
	}
}

func (z *Zone) tickPlayer(p *Player, now int64, dt float64) {
	if p.deadUntil != 0 {
		if now >= p.deadUntil {
			z.w.revive(p)
		}
		return
	}
	if p.attacking {
		m := z.monsters[p.target]
		reach := p.stats.Range + meleeSlack
		if m == nil || !m.alive() {
			p.attacking = false
		} else if gap := math.Hypot(m.x-p.x, m.y-p.y) - m.def.Radius; gap > reach {
			// Attacking walks you into range; the client reconciles to these server positions.
			step := game.Round2(160 * dt * p.stats.MoveMul)
			if x, y, d, ok := z.moveToward(p.x, p.y, m.x, m.y, min(step, gap-reach+1)); ok {
				p.x, p.y, p.moved = x, y, true
				if d >= 0 {
					p.dir = d
				}
			}
		} else if now >= p.nextSwing {
			p.nextSwing = now + int64(p.stats.AtkIntervalMs)
			p.lastCombat = now
			dmg, crit := damage(p.stats.Atk, 1, m.def.Def, p.stats.Crit, p.stats.CritDmg)
			flags := 0
			if crit {
				flags = 1
			}
			z.event([]any{p.char.ID, 0, m.id})
			z.dm = append(z.dm, []any{m.id, dmg, flags, p.char.ID})
			z.hurtMonster(m, p, dmg, now)
		}
	}
	if now-p.lastCombat > regenDelayMs && p.hp < p.stats.MaxHP {
		p.hp = min(p.stats.MaxHP, p.hp+p.stats.MaxHP*regenPctPerSec*dt)
		p.hpDirty = true
	}
}

func (z *Zone) hurtMonster(m *Monster, by *Player, dmg int, now int64) {
	m.hp -= dmg
	m.hpDirty = true
	if m.hp > 0 {
		if m.state != chase {
			m.state, m.target = chase, by.char.ID
		}
		return
	}
	m.hp, m.state, m.target = 0, dead, 0
	m.hideAt, m.respawnAt = now+corpseMs, now+int64(m.def.RespawnMs)
	by.attacking = false
	exp := int64(m.def.Exp)
	if by.char.Level-m.def.Level >= 10 { // far over-levelled kills are worth little
		exp = max(1, exp/10)
	}
	z.w.gainExp(by, exp)
}

func (z *Zone) tickMonster(m *Monster, now int64, dt float64) {
	m.moving = false
	switch m.state {
	case dead:
		if m.visible && now >= m.hideAt {
			m.visible = false
		}
		if now >= m.respawnAt {
			z.placeMonster(m)
		}
		return
	case idle:
		if m.def.Aggro > 0 {
			if p := z.nearestPlayer(m.x, m.y, m.def.Aggro); p != nil {
				m.state, m.target = chase, p.char.ID
				return
			}
		}
		if now >= m.nextWander {
			m.wanderX, m.wanderY = z.randomPoint(m.area)
			m.nextWander = now + 3000 + rand.Int64N(5000)
		}
		z.walk(m, m.wanderX, m.wanderY, m.def.Speed*idleWanderSpeed*dt)
	case returning:
		m.hp, m.hpDirty = m.def.HP, true // leashing resets the fight
		z.walk(m, m.homeX, m.homeY, m.def.Speed*returnSpeed*dt)
		if math.Hypot(m.x-m.homeX, m.y-m.homeY) < 2 {
			m.state, m.nextWander = idle, now+2000
		}
	case chase:
		p := z.players[m.target]
		if p == nil || p.deadUntil != 0 || math.Hypot(m.x-m.homeX, m.y-m.homeY) > m.def.Leash {
			m.dropTarget()
			return
		}
		atk := m.def.Pattern[0]
		reach := atk.Range + playerRadius
		dist := math.Hypot(p.x-m.x, p.y-m.y)
		if m.windupUntil != 0 {
			if now < m.windupUntil {
				return
			}
			m.windupUntil = 0
			m.nextAttack = now + int64(m.def.IntervalMs)
			if dist <= reach+meleeSlack { // the player can step out of a wind-up to dodge it
				dmg, crit := damage(m.def.Atk, atk.Mul, p.stats.Def, 5, 1.5)
				flags := 0
				if crit {
					flags = 1
				}
				z.event([]any{m.id, 0, p.char.ID})
				z.dm = append(z.dm, []any{p.char.ID, dmg, flags, m.id})
				z.hurtPlayer(p, dmg, now)
			}
			return
		}
		if dist <= reach {
			if now >= m.nextAttack {
				m.windupUntil = now + int64(atk.WindupMs)
			}
			return
		}
		z.walk(m, p.x, p.y, m.def.Speed*dt)
	}
}

func (z *Zone) walk(m *Monster, tx, ty, dist float64) {
	x, y, d, moved := z.moveToward(m.x, m.y, tx, ty, dist)
	if !moved {
		return
	}
	m.x, m.y, m.moved, m.moving = x, y, true, true
	if d >= 0 {
		m.dir = d
	}
}

func (z *Zone) hurtPlayer(p *Player, dmg int, now int64) {
	p.hp -= float64(dmg)
	p.lastCombat, p.hpDirty = now, true
	if p.hp > 0 {
		return
	}
	p.hp, p.deadUntil, p.attacking = 0, now+autoReviveMs, false
	for _, m := range z.monsters {
		if m.target == p.char.ID {
			m.dropTarget()
		}
	}
}

func (z *Zone) nearestPlayer(x, y, within float64) *Player {
	var best *Player
	for _, p := range z.players {
		if p.deadUntil != 0 {
			continue
		}
		if d := math.Hypot(p.x-x, p.y-y); d < within {
			best, within = p, d
		}
	}
	return best
}

func (p *Player) remote() map[string]any {
	return map[string]any{"id": p.char.ID, "name": p.char.Name, "job": p.char.Job, "level": p.char.Level,
		"stage": p.char.Stage, "ap": p.char.Appearance, "x": p.x, "y": p.y, "d": p.dir,
		"hp": math.Ceil(p.hp), "mhp": p.stats.MaxHP, "st": []any{}}
}

func (m *Monster) remote() map[string]any {
	return map[string]any{"id": m.id, "mt": m.def.ID, "name": m.def.Name, "level": m.def.Level,
		"x": m.x, "y": m.y, "d": m.dir, "hp": m.hp, "mhp": m.def.HP, "st": []any{}}
}

// broadcast sends each player its snapshot: newly visible entities (add), gone ones (rm), movement (mv),
// HP changes, this tick's events and damage, plus its own authoritative state (x, y, a, me).
func (z *Zone) broadcast(now int64) {
	k := now / game.TickMs
	var mv, hp [][]any
	for _, p := range z.players {
		if p.moved {
			mv = append(mv, []any{p.char.ID, p.x, p.y, p.dir, 1})
		}
		if p.hpDirty {
			hp = append(hp, []any{p.char.ID, math.Ceil(p.hp), p.stats.MaxHP, []any{}})
		}
	}
	for _, m := range z.monsters {
		if m.moved && m.visible {
			mv = append(mv, []any{m.id, m.x, m.y, m.dir, b2i(m.moving)})
		}
		if m.hpDirty && m.visible {
			hp = append(hp, []any{m.id, m.hp, m.def.HP, []any{}})
		}
	}
	for _, p := range z.players {
		var add []any
		var rm []int64
		for id, o := range z.players {
			if o != p && !p.seen[id] {
				p.seen[id] = true
				add = append(add, o.remote())
			}
		}
		for id, m := range z.monsters {
			if m.visible && !p.seen[id] {
				p.seen[id] = true
				add = append(add, m.remote())
			}
		}
		for id := range p.seen {
			gone := false
			if id >= monsterIDBase {
				m := z.monsters[id]
				gone = m == nil || !m.visible
			} else {
				gone = z.players[id] == nil
			}
			if gone {
				delete(p.seen, id)
				rm = append(rm, id)
			}
		}
		dead := int64(0)
		if p.deadUntil != 0 {
			dead = max(1, p.deadUntil-now)
		}
		me := map[string]any{"st": []any{}, "dead": dead, "hp": math.Ceil(p.hp), "res": p.res, "exp": p.exp,
			"tgt": p.target, "atk": b2i(p.attacking)}
		if p.xpGain > 0 {
			me["xp"], p.xpGain = p.xpGain, 0
		}
		snap := map[string]any{"t": "snap", "k": k, "a": p.ack, "x": p.x, "y": p.y, "me": me}
		putIf(snap, "add", len(add) > 0, add)
		putIf(snap, "rm", len(rm) > 0, rm)
		mvOthers := withoutSelf(mv, p.char.ID)
		putIf(snap, "mv", len(mvOthers) > 0, mvOthers)
		putIf(snap, "hp", len(hp) > 0, hp)
		putIf(snap, "ev", len(z.ev) > 0, z.ev)
		putIf(snap, "dm", len(z.dm) > 0, z.dm)
		send(p.conn, snap)
	}
	for _, p := range z.players {
		p.moved, p.hpDirty = false, false
	}
	for _, m := range z.monsters {
		m.moved, m.hpDirty = false, false
	}
	z.ev, z.dm = nil, nil
}

func withoutSelf(mv [][]any, self int64) [][]any {
	out := make([][]any, 0, len(mv))
	for _, e := range mv {
		if e[0].(int64) != self {
			out = append(out, e)
		}
	}
	return out
}

func putIf(m map[string]any, k string, ok bool, v any) {
	if ok {
		m[k] = v
	}
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}
