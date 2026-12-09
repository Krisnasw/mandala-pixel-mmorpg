package world

import (
	"math"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/movement"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/skill"
)

const (
	flagShield         = 32  // damage entry flag: some of the hit went into a barrier (the client's k & 32)
	manaShieldPerPoint = 0.5 // the client's z8: mana spent per point of damage a mana shield absorbs
	defaultMoveDist    = 160 // the client's default dash distance (E7e's "range" case)
	landStep           = 4.0 // px back toward the start while a landing spot is blocked
)

// landing is the farthest walkable point on the line from (fx, fy) to (tx, ty), so a dash stops at walls
// instead of passing through them; a blocked start means no move.
func landing(b movement.Blocker, fx, fy, tx, ty float64) (float64, float64) {
	d := math.Hypot(tx-fx, ty-fy)
	if d == 0 {
		return fx, fy
	}
	ux, uy := (tx-fx)/d, (ty-fy)/d
	last := 0.0
	for s := float64(landStep); s <= d; s += landStep { // walk the line: a wall in between stops the dash
		if b.Blocked(fx+ux*s, fy+uy*s) {
			break
		}
		last = s
	}
	if !b.Blocked(tx, ty) && last+landStep > d {
		last = d
	}
	return movement.Round2(fx + ux*last), movement.Round2(fy + uy*last)
}

// moveCaster applies a movement skill before its hit, the way the client animates it: blink forward,
// leap back, step behind the target or charge to it.
func (w *World) moveCaster(p *Player, ab *skill.Ability, tid int64) {
	z := p.zone
	dist := ab.Dist
	if dist == 0 {
		dist = defaultMoveDist
	}
	fx, fy := p.x, p.y
	tx, ty := fx, fy
	switch ab.Move {
	case "blink", "back":
		ang := facingAngle(p.dir)
		if m := z.monsters[p.target]; m != nil && m.alive() {
			ang = math.Atan2(m.y-fy, m.x-fx)
		}
		if ab.Move == "back" {
			ang += math.Pi
		}
		tx, ty = fx+math.Cos(ang)*dist, fy+math.Sin(ang)*dist
	case "behind", "toTarget":
		m := z.monsters[tid]
		if m == nil {
			return
		}
		d := math.Hypot(m.x-fx, m.y-fy)
		if d == 0 {
			return
		}
		ux, uy := (m.x-fx)/d, (m.y-fy)/d
		gap := m.def.Radius + playerRadius
		if ab.Move == "behind" {
			tx, ty = m.x+ux*gap, m.y+uy*gap
		} else {
			tx, ty = m.x-ux*gap, m.y-uy*gap
		}
	default: // toAlly: no parties yet
		return
	}
	x, y := landing(z.def, fx, fy, tx, ty)
	if x != fx || y != fy {
		p.x, p.y, p.moved = x, y, true
		p.dir = movement.Facing(x-fx, y-fy)
		if ab.Move == "behind" || ab.Move == "back" {
			if m := z.monsters[tid]; m != nil {
				p.dir = movement.Facing(m.x-x, m.y-y)
			}
		}
	}
}

// displace pushes or pulls the monsters a skill hit.
func (z *zone) displace(p *Player, d *skill.Disp, hit []int64, ex, ey float64) {
	cx, cy := p.x, p.y
	if d.At == "target" {
		cx, cy = ex, ey
	}
	for _, id := range hit {
		m := z.monsters[id]
		if m == nil || !m.alive() || m.def.Boss != nil { // shortcut: bosses don't budge
			continue
		}
		dx, dy := m.x-cx, m.y-cy
		l := math.Hypot(dx, dy)
		if l < 1 {
			continue
		}
		step := d.Dist
		if d.Kind == "pull" {
			step = -min(d.Dist, max(0, l-m.def.Radius-playerRadius))
		}
		tx, ty := m.x+dx/l*step, m.y+dy/l*step
		x, y := landing(z.def, m.x, m.y, tx, ty)
		if z.inTown(x, y) {
			continue
		}
		m.x, m.y, m.moved = x, y, true
		if d.WallStun && d.Kind == "push" && math.Hypot(tx-x, ty-y) > landStep {
			if i, def := z.w.deps.Data.Abilities.Status("stun"); def != nil {
				m.fx.add(i, def, z.w.nowMs()+int64(def.Ms), 1, def.Pow, 0, p.char.ID, z.w.nowMs())
				m.windupUntil, m.hpDirty = 0, true
			}
		}
	}
}

// absorb runs a hit on a player through its barrier and mana shield; it returns the damage left for HP
// and the extra damage-entry flags.
func (w *World) absorb(p *Player, dmg int) (int, int) {
	flags := 0
	left := float64(dmg)
	if p.shield > 0 {
		used := math.Min(p.shield, left)
		p.shield -= used
		left -= used
		flags |= flagShield
		if p.shield <= 0 {
			if i, _ := w.deps.Data.Abilities.Status("barrier"); i >= 0 {
				delete(p.fx, i)
			}
		}
	}
	for _, f := range p.fx {
		if f.def.AbsorbMana > 0 && left > 0 && p.res > 0 {
			share := left * f.def.AbsorbMana
			paid := math.Min(share, p.res/manaShieldPerPoint)
			p.res -= paid * manaShieldPerPoint
			left -= paid
			flags |= flagShield
		}
	}
	return int(math.Round(left)), flags
}

// grantBarrier gives the caster a barrier pool from a skill (the client's DC × matk or max HP).
func (w *World) grantBarrier(p *Player, ab *skill.Ability, rankMul float64) {
	if ab.Barrier <= 0 {
		return
	}
	scale := p.stats.Matk
	if ab.HpScale {
		scale = p.stats.MaxHP
	}
	p.shield = math.Max(p.shield, math.Round(ab.BarrierShare(rankMul)*scale))
}

// flee runs a feared monster straight away from whoever scared it, without attacking.
func (z *zone) flee(m *monster, from int64, dt float64) {
	m.windupUntil = 0
	p := z.players[from]
	if p == nil {
		return
	}
	dx, dy := m.x-p.x, m.y-p.y
	l := math.Hypot(dx, dy)
	if l < 1 {
		dx, dy, l = 1, 0, 1
	}
	z.walk(m, m.x+dx/l*100, m.y+dy/l*100, m.def.Speed*dt*m.fx.moveMul())
}
