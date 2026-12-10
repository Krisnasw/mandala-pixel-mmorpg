package world

import (
	"math"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/combat"
)

// Pet skills (the client's PET_SKILLS): a summoned pet casts its kind's skill on its cooldown when it is worth it,
// as the client's pet.desc texts say. The client draws the cast from the event [owner, 6, pet kind index, target,
// stage]; it defines no formula, so the strength is the owner's attack (or health, for heals and shields) times
// the skill's mul times the pet's power (petSkillPower: +1% a level, by tier).
// shortcut: the Storm Roc strikes on its cooldown, not after a critical hit; the Abyssal Pull strikes and weakens
// without dragging monsters; skills hit monsters only, never players; the pet does not crit.

const (
	evPetSkill = 6   // [owner, 6, pet kind index, target, stage]
	petReach   = 260 // shortcut: how far from its owner a pet's target may stand; the client names none
	petMaxHit  = 8   // shortcut: monsters one area skill reaches
)

// tickPet casts the summoned pet's skill when its cooldown is over and the moment is right.
func (w *World) tickPet(p *Player, now int64) {
	r := w.deps.Data.Comp
	pet := p.comp.Summoned()
	if pet == nil || now < p.petAt || p.comp.AwayAt(pet.UID) >= 0 {
		return
	}
	sk := r.Skills[pet.Kind]
	if sk == nil || sk.Kind == "revive" {
		return
	}
	pw := sk.Mul * r.Power(pet)
	z := p.zone
	var tid = p.char.ID
	switch sk.Kind {
	case "heal", "shield":
		if !sk.Always && p.hp >= sk.Below*p.stats.MaxHP {
			return
		}
		if sk.Kind == "heal" {
			w.petHeal(p, p, pw)
		} else {
			p.shield, p.hpDirty = math.Max(p.shield, math.Round(pw*p.stats.MaxHP)), true
		}
	case "partyheal":
		var hurt []*Player
		for _, o := range w.partyNear(p, p.x, p.y, sk.Radius) {
			if o.hp < sk.Below*o.stats.MaxHP {
				hurt = append(hurt, o)
			}
		}
		if len(hurt) == 0 {
			return
		}
		for _, o := range hurt {
			w.petHeal(p, o, pw)
		}
	default:
		first := z.petTarget(p, sk.Radius, now)
		if first == nil {
			return
		}
		tid = first.id
		var hit []*monster
		switch sk.Kind {
		case "strike":
			hit = []*monster{first}
		case "area":
			hit = z.monstersNear(first.x, first.y, sk.Radius, first.id)
		case "chain":
			hit = z.chain(first.id, 4)
		default: // aura, pull: everything round the owner
			hit = z.monstersNear(p.x, p.y, sk.Radius, first.id)
		}
		for _, m := range hit[:min(len(hit), petMaxHit)] {
			if z.inTown(m.x, m.y) {
				continue
			}
			w.petHit(p, m, sk.Magic, pw, sk.Status, now)
		}
		p.lastCombat = now
	}
	p.petAt = now + sk.CdMs
	z.ev = append(z.ev, []any{p.char.ID, evPetSkill, r.KindIndex(pet.Kind), tid, p.char.Stage})
}

// petTarget is the monster the owner is fighting if it is within reach, else, for skills that need no target,
// the nearest monster in `radius` while the owner is in a fight.
func (z *zone) petTarget(p *Player, radius float64, now int64) *monster {
	if m := z.monsters[p.target]; m != nil && m.alive() && math.Hypot(m.x-p.x, m.y-p.y) <= petReach {
		return m
	}
	if radius > 0 && p.inCombat(now) {
		return z.nearestMonster(p.x, p.y, radius)
	}
	return nil
}

// petHit is one monster struck by a pet skill and the status it carries.
func (w *World) petHit(p *Player, m *monster, magic bool, mul float64, status string, now int64) {
	atk := p.stats.Atk
	if magic {
		atk = p.stats.Matk
	}
	hit := combat.Roll(combat.Attack{Atk: atk * m.fx.takeMul(""), Mul: mul, CritDmg: 1}, m.def.Def*m.fx.defMul(), w.deps.Rand)
	p.zone.damage(m.id, hit, p.char.ID)
	p.zone.hurtMonster(m, p, hit.Amount, now)
	if idx, d := w.deps.Data.Abilities.Status(status); d != nil && m.alive() && !(d.NoBoss && m.def.Boss != nil) {
		m.fx.add(idx, d, now+int64(d.Ms), 1, d.Pow, d.Dot*math.Max(p.stats.Atk, p.stats.Matk), p.char.ID, now)
		m.hpDirty = true
		if d.Stun {
			m.windupUntil = 0
		}
	}
}

// petHeal heals `to` for a share of its own maximum health.
func (w *World) petHeal(p, to *Player, share float64) {
	amount := math.Round(share * to.stats.MaxHP)
	if amount <= 0 {
		return
	}
	to.hp, to.hpDirty = math.Min(to.stats.MaxHP, to.hp+amount), true
	p.zone.damage(to.char.ID, combat.Hit{Amount: int(amount), Flags: combat.FlagHeal}, p.char.ID)
}

// petRevive answers a monster's killing blow (Rebirth Flame, a Divine pet's skill): the owner stands again at
// `mul` of its health and the monsters round it burn. It reports whether the death was undone.
func (w *World) petRevive(p *Player, now int64) bool {
	r := w.deps.Data.Comp
	pet := p.comp.Summoned()
	if pet == nil || now < p.petAt || p.comp.AwayAt(pet.UID) >= 0 {
		return false
	}
	sk := r.Skills[pet.Kind]
	if sk == nil || sk.Kind != "revive" {
		return false
	}
	p.petAt = now + sk.CdMs
	p.hp, p.hpDirty = math.Max(1, math.Round(sk.Mul*p.stats.MaxHP)), true
	z := p.zone
	for _, m := range z.monstersNear(p.x, p.y, sk.Radius, 0) {
		if !z.inTown(m.x, m.y) {
			w.petHit(p, m, sk.Magic, sk.Mul*r.Power(pet), sk.Status, now)
		}
	}
	z.ev = append(z.ev, []any{p.char.ID, evPetSkill, r.KindIndex(pet.Kind), p.char.ID, p.char.Stage})
	return true
}
