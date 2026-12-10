package world

import (
	"fmt"
	"math"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/gamedata"
)

// Boss adds and enrage. A summoning attack (pattern.adds, mul 0) calls its monsters in beside the boss when
// the wind-up ends; the boss's enrageMs gives it the client's "enrage" status (attack x1.35, 25% faster
// swings, 20% faster) once a fight has run that long. A leash break resets both.

const (
	maxAdds   = 12 // alive at once per boss, so a long fight does not bury the room
	addsRing  = 70.0
	enrageSay = "%s is enraged. End this quickly!" // the client's enragedEnd line
)

// spawnAdds brings a summoning attack's monsters in around the boss, already on its target.
// shortcut: adds are plain monsters with no hp bar of their own beyond the normal one, and are not
// re-skinned per phase; upgrade if the client ever shows add-specific data.
func (z *zone) spawnAdds(boss *monster, a *gamedata.Adds, now int64) {
	md := z.w.deps.Data.Monsters[a.Type]
	if md == nil {
		return
	}
	alive := 0
	for _, m := range z.monsters {
		if m.owner == boss.id && m.alive() {
			alive++
		}
	}
	if r := z.run; r != nil {
		diff := z.w.deps.Data.Dungeons.Difficulty[r.diff]
		md = md.Scaled(diff.HP*gamedata.PartyHPScale(r.size), diff.Atk, diff.Exp, diff.Gold, diff.Level)
	}
	for i := 0; i < a.Count && alive < maxAdds; i++ {
		ang := 2 * math.Pi * float64(i) / float64(max(1, a.Count))
		x, y := boss.x+math.Cos(ang)*addsRing, boss.y+math.Sin(ang)*addsRing
		if z.def.Blocked(x, y) || z.inTown(x, y) {
			x, y = boss.x, boss.y
		}
		m := &monster{def: md, owner: boss.id, area: boss.area}
		if r := z.run; r != nil {
			r.nextID++
			m.id = r.nextID
		} else {
			z.nextID++
			m.id = z.nextID
		}
		z.spawn(m)
		m.x, m.y, m.homeX, m.homeY, m.wanderX, m.wanderY = x, y, x, y, x, y
		m.state, m.target = chase, boss.target
		z.monsters[m.id] = m
		alive++
	}
}

// dismissAdds removes a fallen boss's remaining adds.
func (z *zone) dismissAdds(boss *monster, now int64) {
	if boss.def.Boss == nil {
		return
	}
	for _, m := range z.monsters {
		if m.owner == boss.id && m.alive() {
			m.hp, m.state, m.target, m.hpDirty = 0, dead, 0, true
			m.hideAt, m.respawnAt = now, math.MaxInt64
		}
	}
}

// enrageCheck starts the boss's enrage once its fight has run enrageMs.
func (z *zone) enrageCheck(m *monster, now int64) {
	if m.fightAt == 0 {
		m.fightAt = now
	}
	b := m.def.Boss
	if b == nil || b.EnrageMs <= 0 || m.enraged || now-m.fightAt < int64(b.EnrageMs) {
		return
	}
	i, d := z.w.deps.Data.Abilities.Status("enrage")
	if d == nil {
		return
	}
	m.enraged = true
	m.fx.add(i, d, math.MaxInt64, 1, 0, 0, 0, now)
	m.hpDirty = true
	for _, p := range z.players {
		z.w.sys(p, "", fmt.Sprintf(enrageSay, m.def.Name))
	}
}

// resetFight ends a fight that broke the leash: the boss calms down and its clock starts over.
func (z *zone) resetFight(m *monster) {
	m.fightAt = 0
	if m.enraged {
		m.enraged = false
		for i, f := range m.fx {
			if f.def.ID == "enrage" {
				delete(m.fx, i)
			}
		}
	}
}
