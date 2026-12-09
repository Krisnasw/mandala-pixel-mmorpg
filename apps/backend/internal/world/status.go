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
	el     string // elem_weak: the element it weakens to
	src    int64
	nextAt int64 // next damage-over-time tick
}

// effects is the set of statuses on one entity, by the client's status index.
type effects map[int]*effect

const dotTickMs = 1000

// add applies a status: refreshes its duration, adds stacks up to the maximum.
func (e effects) add(idx int, d *skill.StatusDef, until int64, stacks int, pow, dps float64, src, now int64) *effect {
	cur := e[idx]
	if cur == nil {
		cur = &effect{def: d, nextAt: now + dotTickMs}
		e[idx] = cur
	}
	cur.until = max(cur.until, until)
	cur.stacks = min(max(1, d.MaxStacks), cur.stacks+max(1, stacks))
	cur.pow, cur.src = pow, src
	cur.dps = max(cur.dps, dps)
	return cur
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

// takeMul is how much more (expose, elemental weakness to el) or less (petrify) damage the entity takes.
func (e effects) takeMul(el string) float64 {
	m := 1.0
	for _, f := range e {
		switch f.def.ID {
		case "elem_weak":
			if el != "" && f.el == el {
				m *= 1 + f.pow
			}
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
func (w *World) applyStatuses(p *Player, a *skill.Ability, list []skill.StatusApply, hit []int64, ex, ey float64, now int64) {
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
				if v := z.players[id]; v != nil { // a player hit: weaker statuses (the client's gPe with n.pvp)
					if !v.alive() || (s.Near > 0 && math.Hypot(v.x-ex, v.y-ey) > s.Near+playerRadius) {
						continue
					}
					if s.Chance > 0 && w.deps.Rand.Float64()*100 >= s.Chance {
						continue
					}
					vpow, vms, vdps := pvpStatus(d, pow, ms, dps)
					v.fx.add(idx, d, now+int64(vms), s.Stacks, vpow, vdps, p.char.ID, now)
					v.hpDirty = true
					if d.Stun {
						v.cast, v.attacking = nil, false
					}
					continue
				}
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
				f := m.fx.add(idx, d, until, s.Stacks, pow, dps, p.char.ID, now)
				if d.ID == "elem_weak" && len(ab.Elements) > 0 { // elRandom, and the client's default
					f.el = ab.Elements[min(len(ab.Elements)-1, int(w.deps.Rand.Float64()*float64(len(ab.Elements))))]
				}
				m.hpDirty = true
				if d.Stun {
					m.windupUntil = 0 // a stun interrupts the wind-up
				}
			}
		default: // self, ally, allies
			if s.Chance > 0 && w.deps.Rand.Float64()*100 >= s.Chance {
				continue
			}
			for _, o := range w.allies(p, a, s.On) {
				o.fx.add(idx, d, until, s.Stacks, pow, 0, p.char.ID, now)
				o.hpDirty = true
			}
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
	w.tickPlayerDots(p, now)
}

// tickPlayerDots deals the damage over time other players put on this one. It stops when the rules no
// longer let the caster hurt it (the sanctuary, town, a mode change) and cannot kill when the caster left.
func (w *World) tickPlayerDots(p *Player, now int64) {
	z := p.zone
	for _, f := range p.fx {
		if f.dps <= 0 || now < f.nextAt || !p.alive() {
			continue
		}
		f.nextAt += dotTickMs
		src := z.players[f.src]
		if src == nil || src == p {
			continue // the caster left (or it is a self effect): nobody to credit
		}
		if w.pvpBlock(src, p, now) != "" {
			continue
		}
		amount := max(1, int(math.Round(f.dps*float64(f.stacks))))
		z.damage(p.char.ID, combat.Hit{Amount: amount}, f.src)
		z.hurtPlayerBy(p, amount, now, src)
	}
}

// cleanse lifts up to n harmful effects (all when n < 0), lowest status index first.
func (e effects) cleanse(n int) bool {
	ids := make([]int, 0, len(e))
	for i, f := range e {
		if f.def.Debuff {
			ids = append(ids, i)
		}
	}
	sort.Ints(ids)
	if n >= 0 && len(ids) > n {
		ids = ids[:n]
	}
	for _, i := range ids {
		delete(e, i)
	}
	return len(ids) > 0
}

const (
	maxDodge   = 40 // the client caps dodge at 40%
	venomDot   = "poison"
	leechQuick = 3 // quicken: +3% of damage dealt back as health (the client's fPe)
)

// hitElement is the element a skill's hits carry: its own (smite: light) or its rune's.
func hitElement(ab *skill.Ability) string {
	if ab.Elem != "" {
		return ab.Elem
	}
	return ab.El
}

// afterHit applies what a landed hit on a monster carries: lifesteal and venom (a chance to poison).
func (w *World) afterHit(p *Player, m *monster, dmg int, now int64) {
	if dmg <= 0 || !p.alive() {
		return
	}
	w.leech(p, dmg)
	if v := p.fx.sum("venom", 1); v > 0 && m.alive() && w.deps.Rand.Float64() < v {
		if i, d := w.deps.Data.Abilities.Status(venomDot); d != nil {
			m.fx.add(i, d, now+int64(d.Ms), 1, 0, d.Dot*math.Max(p.stats.Atk, p.stats.Matk), p.char.ID, now)
			m.hpDirty = true
		}
	}
}

// leech heals the attacker by the lifesteal stat and quicken's leech share of the damage it dealt.
func (w *World) leech(p *Player, dmg int) {
	if dmg <= 0 || !p.alive() {
		return
	}
	leech := p.stats.Lifesteal + p.fx.sum("leech", 100)
	if p.fx.byID("quicken") != nil {
		leech += leechQuick
	}
	if leech > 0 && p.hp < p.stats.MaxHP {
		p.hp = math.Min(p.stats.MaxHP, p.hp+float64(dmg)*leech/100)
		p.hpDirty = true
	}
}
