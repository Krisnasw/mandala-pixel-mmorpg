package world

import (
	"math"
	"sort"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/combat"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/skill"
)

// effect is one active status on a player or monster.
type effect struct {
	def    *skill.StatusDef
	until  int64
	stacks int
	pow    float64
	dps    float64 // damage per second per stack for damage over time, from the source's attack
	aux    float64
	src    int64
	nextAt int64 // next damage-over-time tick
}

// effects is the set of statuses on one entity, by the client's status index.
type effects map[int]*effect

const dotTickMs = 1000

// add applies a status: refreshes its duration, adds stacks up to the maximum.
func (e effects) add(idx int, d *skill.StatusDef, until int64, stacks int, pow, dps float64, src, now int64) {
	cur := e[idx]
	if cur == nil {
		cur = &effect{def: d, nextAt: now + dotTickMs}
		e[idx] = cur
	}
	cur.until = max(cur.until, until)
	cur.stacks = min(max(1, d.MaxStacks), cur.stacks+max(1, stacks))
	cur.pow, cur.src = pow, src
	cur.dps = max(cur.dps, dps)
}

// expire drops ended statuses; true when something changed.
func (e effects) expire(now int64) bool {
	changed := false
	for i, f := range e {
		if now >= f.until {
			delete(e, i)
			changed = true
		}
	}
	return changed
}

func (e effects) stunned() bool {
	for _, f := range e {
		if f.def.Stun {
			return true
		}
	}
	return false
}

// The multipliers below mirror the client's fPe (its per-entity status aggregate), plus the statuses that
// carry a plain multiplier field (haste, rally, slows).

func (e effects) moveMul() float64 {
	m := 1.0
	for _, f := range e {
		if f.def.MoveMul != nil {
			m *= *f.def.MoveMul
		}
		if f.def.ID == "swiftness" {
			m *= 1 + f.pow
		}
	}
	return m
}

func (e effects) mul(get func(*skill.StatusDef) float64) float64 {
	m := 1.0
	for _, f := range e {
		if v := get(f.def); v != 0 {
			m *= v
		}
	}
	return m
}

// atkMul is the client's deal × atk: damage dealt scales linearly with attack in combat.Roll.
func (e effects) atkMul() float64 {
	m := e.mul(func(d *skill.StatusDef) float64 { return d.AtkMul })
	for _, f := range e {
		switch f.def.ID {
		case "might":
			m *= 1 + f.pow
		case "inspire":
			m *= 1 + f.pow*math.Max(1, f.aux)
		case "dampen", "enfeeble":
			m *= 1 - f.pow
		}
	}
	return m
}

// takeMul is how much more (expose) or less (petrify) damage the entity takes.
func (e effects) takeMul() float64 {
	m := 1.0
	for _, f := range e {
		switch f.def.ID {
		case "expose":
			m *= 1 + f.pow
		case "petrify":
			m *= 1 - f.pow
		}
	}
	return m
}

// defMul combines defence multipliers, fortify and the armour breaks (armor crack is per stack).
func (e effects) defMul() float64 {
	m := e.mul(func(d *skill.StatusDef) float64 { return d.DefMul })
	for _, f := range e {
		switch f.def.ID {
		case "fortify":
			m *= 1 + f.pow
		case "sunder":
			m *= 1 - f.pow
		case "corrode":
			m *= 1 - f.def.Pow
		case "armor_crack":
			m *= math.Max(0, 1-f.pow*float64(f.stacks))
		}
	}
	return m
}

func (e effects) intervalMul() float64 {
	m := e.mul(func(d *skill.StatusDef) float64 { return d.IntervalMul })
	if f := e.byID("quicken"); f != nil {
		m /= 1 + f.pow
	}
	return m
}

// sum adds up pow × scale over the statuses with this id (focus, ferocity, clarity, thorns, mana flow).
func (e effects) sum(id string, scale float64) float64 {
	if f := e.byID(id); f != nil {
		return f.pow * scale
	}
	return 0
}

// cdr is the clarity cooldown cut, at most half (the client's min(0.5, …)).
func (e effects) cdr() float64 { return math.Min(0.5, e.sum("clarity", 1)) }

func (e effects) byID(id string) *effect {
	for _, f := range e {
		if f.def.ID == id {
			return f
		}
	}
	return nil
}

// bits is the client's status mask for other entities: one number while every index fits in 32 bits,
// else an array of 32-bit words (its xC).
func (e effects) bits() any {
	if len(e) == 0 {
		return 0
	}
	hi := 0
	for i := range e {
		hi = max(hi, i)
	}
	words := make([]uint32, hi/32+1)
	for i := range e {
		words[i>>5] |= 1 << (i & 31)
	}
	if len(words) == 1 {
		return words[0]
	}
	return words
}

// mine is the client's own-status list: [[index, ms left]], stable order.
func (e effects) mine(now int64) [][2]int64 {
	out := make([][2]int64, 0, len(e))
	for i, f := range e {
		out = append(out, [2]int64{int64(i), max(0, f.until-now)})
	}
	sort.Slice(out, func(a, b int) bool { return out[a][0] < out[b][0] })
	return out
}

// applyStatuses puts a skill's statuses on its enemy targets and on the caster.
func (w *World) applyStatuses(p *Player, list []skill.StatusApply, hit []int64, ex, ey float64, now int64) {
	ab := w.deps.Data.Abilities
	z := p.zone
	for _, s := range list {
		idx, d := ab.Status(s.ID)
		if d == nil {
			continue
		}
		ms := d.Ms
		if s.Ms > 0 {
			ms = s.Ms
		}
		if s.DurMul > 0 {
			ms *= s.DurMul
		}
		pow := d.Pow
		if s.Pow != nil {
			pow = *s.Pow
		}
		until := now + int64(ms)
		switch s.On {
		case "enemy":
			dps := d.Dot * math.Max(p.stats.Atk, p.stats.Matk)
			for _, id := range hit {
				m := z.monsters[id]
				if m == nil || !m.alive() || (d.NoBoss && m.def.Boss != nil) {
					continue
				}
				if s.Near > 0 && math.Hypot(m.x-ex, m.y-ey) > s.Near+m.def.Radius {
					continue
				}
				if s.Chance > 0 && w.deps.Rand.Float64()*100 >= s.Chance {
					continue
				}
				m.fx.add(idx, d, until, s.Stacks, pow, dps, p.char.ID, now)
				m.hpDirty = true
				if d.Stun {
					m.windupUntil = 0 // a stun interrupts the wind-up
				}
			}
		default: // self, ally, allies: no parties yet, so the caster
			// shortcut: ally and party statuses land on the caster only until parties exist.
			if s.Chance > 0 && w.deps.Rand.Float64()*100 >= s.Chance {
				continue
			}
			p.fx.add(idx, d, until, s.Stacks, pow, 0, p.char.ID, now)
			p.hpDirty = true
		}
	}
}

// tickMonsterEffects expires statuses and deals damage over time.
func (z *zone) tickMonsterEffects(m *monster, now int64) {
	if len(m.fx) == 0 {
		return
	}
	if m.fx.expire(now) {
		m.hpDirty = true
	}
	for _, f := range m.fx {
		if f.dps <= 0 || now < f.nextAt || !m.alive() {
			continue
		}
		f.nextAt += dotTickMs
		amount := max(1, int(math.Round(f.dps*float64(f.stacks))))
		z.damage(m.id, combat.Hit{Amount: amount}, f.src)
		if p := z.players[f.src]; p != nil {
			z.hurtMonster(m, p, amount, now)
		} else {
			m.hp = max(1, m.hp-amount) // the caster left: the DoT can't kill (no one to credit)
			m.hpDirty = true
		}
	}
}

// tickPlayerEffects expires statuses and applies regeneration.
func (w *World) tickPlayerEffects(p *Player, now int64, dt float64) {
	if len(p.fx) == 0 {
		return
	}
	if p.fx.expire(now) {
		p.hpDirty = true
		if i, _ := w.deps.Data.Abilities.Status("barrier"); p.fx[i] == nil {
			p.shield = 0 // the barrier ran out of time
		}
	}
	if f := p.fx.byID("regen"); f != nil && p.hp < p.stats.MaxHP {
		p.hp = math.Min(p.stats.MaxHP, p.hp+p.stats.MaxHP*f.pow*dt)
		p.hpDirty = true
	}
}
