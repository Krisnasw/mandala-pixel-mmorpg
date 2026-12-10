package world

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"sort"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/combat"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/skill"
)

const (
	evCastStart = 1 // [src, 1, ability index, castMs, stage]
	evSkill     = 4 // [src, 4, ability index, x, y, target, key, ...chain targets]

	castRangeSlack = 48  // beyond the client's own range check (+24), for latency
	chainHop       = 140 // shortcut: how far a chain jumps between targets (not in the client data), tune by feel
	splashMulDef   = 0.5 // the client's default splashMul

	manaRegenCombat = 0.01 // shortcut: share of max mana per second in combat; the real rates are server-only
	manaRegenIdle   = 0.04 // and out of combat
	rageDecayPerSec = 2    // shortcut: rage lost per second out of combat
)

var (
	errNoSkill       = errors.New("Skill not learned (press K)")
	errSkillNotReady = errors.New("Not ready")
	errNoMana        = errors.New("Not enough mana")
	errNoRage        = errors.New("Not enough rage")
	errNoTarget      = errors.New("No target")
	errOutOfRange    = errors.New("Out of range")
	errNotYet        = errors.New("Not available yet")
	errWrongClass    = errors.New("Not a skill of this job")
	errInTownSkill   = errors.New("Monsters cannot be fought in town")
)

// pendingCast is a skill with a cast time waiting to go off.
type pendingCast struct {
	ab     skill.Ability
	mul    float64 // rank or rune level multiplier
	el     string  // runes: the element that gains XP
	at     int64
	tid    int64
	ax, ay float64
	aimed  bool
}

func (p *Player) usesRage(w *World) bool {
	j := w.deps.Data.Jobs[p.char.Job]
	return j != nil && j.Resource == "rage"
}

// useSkill is the client's "use": checks it as the client does (useAbility), spends the cost, starts
// the cooldown and either fires now or after the cast time.
func (w *World) useSkill(p *Player, in Input) {
	d := w.deps.Data
	base := d.Abilities.Get(in.A)
	now := w.nowMs()
	err := func() error {
		switch {
		case base == nil:
			return errNoSkill
		case base.Proc != nil:
			return errNotYet // shortcut: proc runes fire on their own; not yet
		case (base.Kind == "rune" || base.Kind == "fusion") && !d.Abilities.SharedRunes(p.char.Job):
			return errWrongClass
		case base.Job != "" && base.Job != p.char.Job:
			return errWrongClass
		case !p.alive() || p.fx.stunned():
			return errSkillNotReady
		}
		ab := d.Skills.EffectiveWith(base, p.build, w.sigilExtra(p))
		var mul float64
		switch base.Kind {
		case "rune":
			if !runeSlotted(p, base.El) {
				return errRuneNotSlotted
			}
			if lv := runeLevel(p, base.El); lv < base.Unlock {
				return fmt.Errorf("Requires rune level %d", base.Unlock)
			}
			ab.Cost = math.Round(ab.Cost * p.stats.RuneCost)
			mul = d.Abilities.RuneMul(p.build, base.El, p.stats.RuneLevel)
		case "ult": // the client's ultReady: level 70, this path's ultimate, a full gauge
			a := &d.Abilities.Asc
			if path := a.Path(p.asc.Path, p.char.Job); path == nil || path.Ult != base.ID || p.char.Level < a.Level {
				return errNoSkill
			}
			if p.ult < a.UltMax {
				return errUltNotReady
			}
			mul = a.UltScale(p.char.Level)
		case "fusion": // the client's bar check: level, both runes slotted, both at the fusion rune level
			if p.char.Level < d.Abilities.FusionLevel {
				return fmt.Errorf("Requires level %d", d.Abilities.FusionLevel)
			}
			for _, el := range base.Els {
				if !runeSlotted(p, el) {
					return errFusionRunes
				}
				if runeLevel(p, el) < d.Abilities.FusionRuneLevel {
					return fmt.Errorf("Both runes need level %d", d.Abilities.FusionRuneLevel)
				}
			}
			ab.Cost = math.Round(ab.Cost * p.stats.RuneCost)
			mul = d.Abilities.FusionMul(p.build, base.Els, p.stats.RuneLevel)
		default:
			rank := skill.Rank(base, p.build, p.char.Level, max(1, p.char.Stage))
			if rank <= 0 {
				return errNoSkill
			}
			mul = d.Abilities.RankMul(rank)
			if slices.Contains(p.asc.Awake, base.ID) { // the client's ability(): IR after pC
				ab = d.Abilities.Awaken(ab)
			}
		}
		if now < p.gcdUntil || now < p.cdReady[ab.ID] || p.cast != nil {
			return errSkillNotReady
		}
		if p.res < ab.Cost || (ab.CostAll && p.res <= 0) {
			if p.usesRage(w) {
				return errNoRage
			}
			return errNoMana
		}
		c := &pendingCast{ab: ab, mul: mul, el: base.El, at: now + int64(ab.CastMs), tid: in.TID, ax: in.AX, ay: in.AY,
			aimed: in.AX != 0 || in.AY != 0}
		if err := w.checkTarget(p, c); err != nil {
			return err
		}
		if ab.CostAll {
			p.res = 0
		} else {
			p.res -= ab.Cost
		}
		p.cdReady[ab.ID] = now + int64(ab.CdMs*(1-p.cdr()))
		if base.Kind == "ult" {
			p.ult = 0
			w.send(p.conn, map[string]any{"t": "ult", "v": 0})
		}
		p.gcdUntil = now + int64(d.Abilities.GcdMs)
		p.attacking = false
		w.afoot(p) // casting puts a rider back on foot
		if ab.CastMs > 0 {
			p.cast = c
			p.zone.ev = append(p.zone.ev, []any{p.char.ID, evCastStart, d.Abilities.Index(ab.ID), ab.CastMs, p.char.Stage})
			return nil
		}
		w.fire(p, c, now)
		return nil
	}()
	if err != nil {
		w.refuse(p, err)
	}
}

// checkTarget validates the target the way the client does before sending (range plus slack).
func (w *World) checkTarget(p *Player, c *pendingCast) error {
	ab := &c.ab
	if c.aimed {
		if math.Hypot(c.ax-p.x, c.ay-p.y) > (ab.Range+20)*2 {
			return errOutOfRange
		}
		return nil
	}
	if ab.Target == "ally" { // tid is the ally's character id; anyone else (or nobody) means the caster
		p.allyTarget = c.tid
		return nil
	}
	if ab.Target != "enemy" {
		return nil
	}
	if v := p.zone.players[c.tid]; v != nil && w.pvpBlock(p, v, w.nowMs()) == "" { // a player the rules let it hit
		if math.Hypot(v.x-p.x, v.y-p.y) > ab.Range+playerRadius+castRangeSlack {
			return errOutOfRange
		}
		p.target = v.char.ID
		return nil
	}
	m := p.zone.monsters[c.tid]
	if m == nil || !m.alive() {
		m = p.zone.nearestMonster(p.x, p.y, ab.Range+40)
		if m == nil {
			return errNoTarget
		}
		c.tid = m.id
	}
	if p.zone.inTown(m.x, m.y) {
		return errInTownSkill
	}
	if math.Hypot(m.x-p.x, m.y-p.y) > ab.Range+m.def.Radius+castRangeSlack {
		return errOutOfRange
	}
	p.target = m.id
	return nil
}

// tickCast fires a pending cast when its time comes; a dead caster loses it.
func (w *World) tickCast(p *Player, now int64) {
	if p.cast == nil || now < p.cast.at {
		return
	}
	c := p.cast
	p.cast = nil
	if p.alive() {
		w.fire(p, c, now)
	}
}

// fire applies a skill: damage, heal and taunt, then tells everyone with the skill event.
func (w *World) fire(p *Player, c *pendingCast, now int64) {
	z, ab := p.zone, &c.ab
	if ab.Move != "" {
		w.moveCaster(p, ab, c.tid)
	}
	ex, ey := p.x, p.y // effect centre
	if c.aimed {
		ex, ey = c.ax, c.ay
	} else if m := z.monsters[c.tid]; m != nil && ab.Target == "enemy" {
		ex, ey = m.x, m.y
	} else if v := z.players[c.tid]; v != nil && v != p && ab.Target == "enemy" {
		ex, ey = v.x, v.y
	}
	mul := c.mul
	if c.el == "fire" {
		mul *= w.omenMul("ember_sky", "fire")
	}
	var hitIDs []int64
	if ab.Hit != nil {
		hitIDs = z.skillTargets(p, c, ex, ey)
		for i, id := range hitIDs {
			share := 1.0
			if ab.Hit.Splash > 0 && i > 0 {
				share = ab.Hit.SplashMul
				if share == 0 {
					share = splashMulDef
				}
			}
			if m := z.monsters[id]; m != nil {
				z.skillHit(p, m, ab.Hit, hitElement(ab), mul*share, now)
			} else if v := z.players[id]; v != nil {
				z.skillHitPlayer(p, v, ab.Hit, hitElement(ab), mul*share, now)
			}
		}
	}
	if ab.Field != nil && ab.Field.Hit != nil { // shortcut: a lingering field hits once, when placed
		for _, m := range z.monstersNear(ex, ey, ab.Field.R, 0) {
			z.skillHit(p, m, ab.Field.Hit, hitElement(ab), mul, now)
		}
		for _, v := range z.playersNear(p, ex, ey, ab.Field.R, 0, now) {
			z.skillHitPlayer(p, v, ab.Field.Hit, hitElement(ab), mul, now)
		}
	}
	if ab.Heal > 0 || (ab.Field != nil && ab.Field.Heal > 0) {
		for _, o := range w.allies(p, ab, ab.HealOn) {
			w.heal(p, o, ab, mul)
		}
	}
	w.applyStatuses(p, ab, ab.Status, hitIDs, ex, ey, now)
	w.grantBarrier(p, ab, mul)
	if (ab.Special == "cleanse" || ab.Special == "cleanseAll") && p.fx.cleanse(-1) { // no parties: the caster
		p.hpDirty = true
	}
	if ab.Disp != nil {
		z.displace(p, ab.Disp, hitIDs, ex, ey)
	}
	if ab.Field != nil && len(ab.Field.Status) > 0 { // shortcut: a field's statuses land once on what stands in it
		var in []int64
		for _, m := range z.monstersNear(ex, ey, ab.Field.R, 0) {
			in = append(in, m.id)
		}
		for _, v := range z.playersNear(p, ex, ey, ab.Field.R, 0, now) {
			in = append(in, v.char.ID)
		}
		w.applyStatuses(p, ab, ab.Field.Status, in, ex, ey, now)
	}
	if ab.Taunt {
		for _, m := range z.monstersNear(p.x, p.y, ab.Radius, 0) {
			if !z.inTown(p.x, p.y) {
				m.state, m.target = chase, p.char.ID
			}
		}
	}
	if c.el != "" { // a rune cast trains its element
		w.deps.Data.Abilities.GainRuneXp(&p.build, c.el, w.deps.Data.Abilities.RuneXpPerCast)
		w.sendBuild(p)
	}
	if c.el != "" || ab.Kind == "fusion" { // the client's rune mission: cast or trigger a rune spell (procs come through here too)
		w.track(p, "rune", 1)
	}
	if ab.Kind == "skill" {
		w.procs(p, "skill", ab.ID, c.tid, now)
		w.advanceCombo(p, ab.ID, c.tid, now)
	}
	w.fxKey++
	ev := []any{p.char.ID, evSkill, w.deps.Data.Abilities.Index(ab.ID), math.Round(ex), math.Round(ey), c.tid, w.fxKey}
	if ab.Hit != nil && ab.Hit.Chain > 0 && len(hitIDs) > 1 {
		for _, id := range hitIDs[1:] {
			ev = append(ev, id)
		}
	}
	z.ev = append(z.ev, ev)
	p.lastCombat = now
}

// skillTargets picks who a hit lands on, in order: the primary target first.
func (z *zone) skillTargets(p *Player, c *pendingCast, ex, ey float64) []int64 {
	h, ab := c.ab.Hit, &c.ab
	limit := h.MaxTargets
	var out []*monster
	switch {
	case h.Cone > 0:
		ang := math.Atan2(ey-p.y, ex-p.x)
		if ex == p.x && ey == p.y {
			ang = facingAngle(p.dir)
		}
		for _, m := range z.monstersNear(p.x, p.y, ab.Range, 0) {
			if d := math.Abs(angleDiff(math.Atan2(m.y-p.y, m.x-p.x), ang)); d <= h.Cone || math.Hypot(m.x-p.x, m.y-p.y) < m.def.Radius {
				out = append(out, m)
			}
		}
	case h.AoeSelf > 0:
		out = z.monstersNear(p.x, p.y, h.AoeSelf, 0)
	case h.Aoe > 0:
		out = z.monstersNear(ex, ey, h.Aoe, c.tid)
	case h.Splash > 0:
		out = z.monstersNear(ex, ey, h.Splash, c.tid)
	case h.Chain > 0:
		out = z.chain(c.tid, h.Chain)
	default:
		if m := z.monsters[c.tid]; m != nil && m.alive() {
			out = []*monster{m}
		} else if ab.Target == "self" { // a self-centred hit without an area: everything in range
			out = z.monstersNear(p.x, p.y, ab.Range, 0)
		}
	}
	ids := make([]int64, 0, len(out))
	for _, m := range out {
		if !z.inTown(m.x, m.y) {
			ids = append(ids, m.id)
		}
	}
	players := z.skillPlayers(p, c, ex, ey)              // the PvP rules decide who counts
	if len(players) > 0 && players[0].char.ID == c.tid { // the primary target is a player: it goes first
		ids = append([]int64{c.tid}, ids...)
		players = players[1:]
	}
	for _, o := range players {
		ids = append(ids, o.char.ID)
	}
	if limit > 0 && len(ids) > limit {
		ids = ids[:limit]
	}
	return ids
}

// skillPlayers are the players a skill hit reaches, by the same shapes as monsters; a chain does not
// jump from a player (shortcut), and the primary target, when it is one, comes first.
func (z *zone) skillPlayers(p *Player, c *pendingCast, ex, ey float64) []*Player {
	h, ab := c.ab.Hit, &c.ab
	now := z.w.nowMs()
	var out []*Player
	switch {
	case h.Cone > 0:
		ang := math.Atan2(ey-p.y, ex-p.x)
		if ex == p.x && ey == p.y {
			ang = facingAngle(p.dir)
		}
		for _, o := range z.playersNear(p, p.x, p.y, ab.Range, 0, now) {
			if math.Abs(angleDiff(math.Atan2(o.y-p.y, o.x-p.x), ang)) <= h.Cone || math.Hypot(o.x-p.x, o.y-p.y) < playerRadius {
				out = append(out, o)
			}
		}
	case h.AoeSelf > 0:
		out = z.playersNear(p, p.x, p.y, h.AoeSelf, 0, now)
	case h.Aoe > 0:
		out = z.playersNear(p, ex, ey, h.Aoe, c.tid, now)
	case h.Splash > 0:
		out = z.playersNear(p, ex, ey, h.Splash, c.tid, now)
	default:
		if v := z.players[c.tid]; v != nil && z.w.pvpBlock(p, v, now) == "" {
			out = []*Player{v}
		} else if ab.Target == "self" && h.Chain == 0 {
			out = z.playersNear(p, p.x, p.y, ab.Range, 0, now)
		}
	}
	return out
}

// monstersNear lists live monsters whose body is within r of a point, nearest first; first, when set,
// goes to the front (the primary target).
func (z *zone) monstersNear(x, y, r float64, first int64) []*monster {
	var out []*monster
	for _, m := range z.monsters {
		if m.alive() && math.Hypot(m.x-x, m.y-y)-m.def.Radius <= r {
			out = append(out, m)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if (out[i].id == first) != (out[j].id == first) {
			return out[i].id == first
		}
		di, dj := math.Hypot(out[i].x-x, out[i].y-y), math.Hypot(out[j].x-x, out[j].y-y)
		if di != dj {
			return di < dj
		}
		return out[i].id < out[j].id
	})
	return out
}

func (z *zone) nearestMonster(x, y, r float64) *monster {
	if l := z.monstersNear(x, y, r, 0); len(l) > 0 {
		return l[0]
	}
	return nil
}

// chain jumps from the primary target to the nearest unhit monster, up to n targets.
func (z *zone) chain(first int64, n int) []*monster {
	m := z.monsters[first]
	if m == nil || !m.alive() {
		return nil
	}
	out, hit := []*monster{m}, map[int64]bool{m.id: true}
	for len(out) < n {
		var next *monster
		for _, o := range z.monstersNear(m.x, m.y, chainHop, 0) {
			if !hit[o.id] {
				next = o
				break
			}
		}
		if next == nil {
			break
		}
		out, hit[next.id], m = append(out, next), true, next
	}
	return out
}

func (z *zone) skillHit(p *Player, m *monster, h *skill.Hit, el string, mul float64, now int64) {
	if m == nil || !m.alive() {
		return
	}
	atk := p.stats.Atk
	if h.Magic {
		atk = p.stats.Matk
	}
	if h.ExecuteBelow > 0 && float64(m.hp) < h.ExecuteBelow*float64(m.def.HP) {
		mul *= h.ExecuteMul
	}
	for range max(1, h.Hits) {
		if !m.alive() {
			return
		}
		hit := combat.Roll(combat.Attack{Atk: atk * p.fx.atkMul() * m.fx.takeMul(el), Mul: h.Mul * mul,
			CritPct: p.stats.Crit + h.CritAdd + p.fx.sum("focus", 100), CritDmg: p.stats.CritDmg + p.fx.sum("ferocity", 1)},
			m.def.Def*m.fx.defMul(), z.w.deps.Rand)
		z.damage(m.id, hit, p.char.ID)
		z.hurtMonster(m, p, hit.Amount, now)
		z.w.afterHit(p, m, hit.Amount, now)
	}
}

// skillHitPlayer is skillHit on a player: the same roll, scaled by the PvP damage factor.
func (z *zone) skillHitPlayer(p, v *Player, h *skill.Hit, el string, mul float64, now int64) {
	atk := p.stats.Atk
	if h.Magic {
		atk = p.stats.Matk
	}
	if h.ExecuteBelow > 0 && v.hp < h.ExecuteBelow*v.stats.MaxHP {
		mul *= h.ExecuteMul
	}
	for range max(1, h.Hits) {
		if !v.alive() || z.w.pvpBlock(p, v, now) != "" {
			return
		}
		hit := combat.Roll(combat.Attack{Atk: atk * p.fx.atkMul() * v.fx.takeMul(el), Mul: h.Mul * mul,
			CritPct: p.stats.Crit + h.CritAdd + p.fx.sum("focus", 100), CritDmg: p.stats.CritDmg + p.fx.sum("ferocity", 1)},
			v.stats.Def*v.fx.defMul(), z.w.deps.Rand)
		z.w.hitPlayer(p, v, hit, now)
	}
}

// heal mirrors the client's heal tooltip: heal × rank × (maxHp or matk) × healPower × the cleric's
// stage factor.
func (w *World) heal(p, to *Player, ab *skill.Ability, mul float64) {
	h := ab.Heal
	if h == 0 && ab.Field != nil {
		h = ab.Field.Heal
	}
	scale := p.stats.Matk
	if ab.HpScale {
		scale = p.stats.MaxHP
	}
	amount := math.Round(h * mul * scale * max(1, p.stats.HealPower) * w.deps.Data.Abilities.HealFactor(p.char.Job, p.char.Level))
	amount = math.Round(amount * w.healMul(to))
	if amount <= 0 {
		return
	}
	to.hp, to.hpDirty = math.Min(to.stats.MaxHP, to.hp+amount), true
	p.zone.damage(to.char.ID, combat.Hit{Amount: int(amount), Flags: combat.FlagHeal}, p.char.ID)
}

// regenResource: mana comes back over time, faster out of combat; rage drains out of combat.
func (w *World) regenResource(p *Player, now int64, dt float64) {
	idle := now-p.lastCombat > int64(w.deps.Data.Abilities.CombatTimeoutMs)
	if p.usesRage(w) {
		if idle && p.res > 0 {
			p.res = math.Max(0, p.res-rageDecayPerSec*dt)
		}
		return
	}
	rate := manaRegenCombat
	if idle {
		rate = manaRegenIdle
	}
	p.res = math.Min(p.stats.MaxRes, p.res+p.stats.MaxRes*rate*(1+p.fx.sum("mana_flow", 1))*dt)
}

// gainRage adds rage to a berserker (basic hits dealt and hits taken).
func (w *World) gainRage(p *Player, n float64) {
	if p.usesRage(w) {
		p.res = math.Min(p.stats.MaxRes, p.res+n)
	}
}

func facingAngle(dir int) float64 {
	switch dir {
	case 1:
		return math.Pi
	case 2:
		return 0
	case 3:
		return -math.Pi / 2
	}
	return math.Pi / 2
}

func angleDiff(a, b float64) float64 {
	d := math.Mod(a-b+3*math.Pi, 2*math.Pi) - math.Pi
	return d
}

var (
	errNoRuneHere  = errors.New("Talk to a Rune Merchant to do that")
	errRuneOwned   = errors.New("You already know this rune")
	errRuneNotSold = errors.New("This rune is not sold: it is found on bosses")
)

// buyRune mirrors the rune merchant (the client's sra and CV): the first rune is free, later ones cost
// their price; some need a level, some are never sold.
func (w *World) buyRune(p *Player, el string) error {
	ab := w.deps.Data.Abilities
	offer, ok := ab.RuneShop[el]
	switch {
	case !ok:
		return errNothingThere
	case !w.nearKind(p, "runesmith"):
		return errNoRuneHere
	case p.build.Runes.Lv[el] >= 1:
		return errRuneOwned
	case offer.Sold != nil && !*offer.Sold:
		return errRuneNotSold
	case p.char.Level < offer.Level:
		return fmt.Errorf("Requires level %d", offer.Level)
	}
	price := offer.Price
	if len(p.build.Runes.Lv) == 0 || !ownsAnyRune(p) {
		price = 0
	}
	if p.char.Gold < price {
		return errNoGold
	}
	p.char.Gold -= price
	p.build.Runes.Lv[el] = 1
	w.sendBuild(p)
	w.sendInv(p)
	w.save(p.char.ID, p.progress())
	return nil
}

func ownsAnyRune(p *Player) bool {
	for _, lv := range p.build.Runes.Lv {
		if lv >= 1 {
			return true
		}
	}
	return false
}

// nearKind reports whether an NPC of this kind of the player's zone is within reach.
func (w *World) nearKind(p *Player, kind string) bool {
	for _, o := range w.deps.Data.Objects[p.zone.def.ID] {
		if o.Kind == kind && w.nearNPC(p, o.ID) {
			return true
		}
	}
	return false
}

// runeSlots mirrors the client's qoe: mages carry three rune slots, everyone else two.
func runeSlots(job string) int {
	if job == "mage" {
		return 3
	}
	return 2
}

// slotRune puts an owned rune element into a slot, or clears it (the client's attune).
func (w *World) slotRune(p *Player, in Input) {
	slots := p.build.Runes.Slots
	for len(slots) < runeSlots(p.char.Job) {
		slots = append(slots, nil)
	}
	p.build.Runes.Slots = slots
	if in.Slot2 < 0 || in.Slot2 >= len(slots) {
		return
	}
	if in.El == nil {
		slots[in.Slot2] = nil
	} else {
		el := *in.El
		if p.build.Runes.Lv[el] < 1 {
			w.refuse(p, errors.New("Not owned yet: buy it from a Rune Merchant or read a Rune Scroll"))
			return
		}
		for i, s := range slots {
			if s != nil && *s == el {
				slots[i] = nil // one slot per element
			}
		}
		slots[in.Slot2] = &el
	}
	w.sendBuild(p)
	w.save(p.char.ID, p.progress())
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

var (
	errRuneNotSlotted = errors.New("Slot this rune first")
	errFusionRunes    = errors.New("Slot both runes of this fusion first")
)

func runeSlotted(p *Player, el string) bool {
	return slices.ContainsFunc(p.build.Runes.Slots, func(s *string) bool { return s != nil && *s == el })
}

// runeLevel mirrors the client's o(el): owned level (unowned counts as 1) plus gear's runeLevel.
func runeLevel(p *Player, el string) int {
	return max(1, p.build.Runes.Lv[el]) + int(p.stats.RuneLevel)
}

var errUltNotReady = errors.New("Your ultimate is still charging")

// procs fires the class runes that trigger by themselves (the client's proc.help): every slotted element
// adds one that may follow a basic attack and one that always follows the signature skill. Each needs
// its rune level, its cooldown and its cost, like a cast.
func (w *World) procs(p *Player, on, skillID string, tid int64, now int64) {
	ab := w.deps.Data.Abilities
	if ab.SharedRunes(p.char.Job) || !p.alive() {
		return
	}
	for i := range ab.List {
		a := &ab.List[i]
		if a.Proc == nil || a.Proc.On != on || (on == "skill" && a.Proc.Skill != skillID) || now < p.cdReady[a.ID] {
			continue
		}
		mul := ab.RuneMul(p.build, a.El, p.stats.RuneLevel)
		if on == "finisher" { // fusion procs: both runes slotted, like a fusion cast
			if !slices.ContainsFunc(a.Els, func(el string) bool { return !runeSlotted(p, el) }) && len(a.Els) == 2 &&
				p.char.Level >= ab.FusionLevel && min(runeLevel(p, a.Els[0]), runeLevel(p, a.Els[1])) >= ab.FusionRuneLevel {
				mul = ab.FusionMul(p.build, a.Els, p.stats.RuneLevel)
			} else {
				continue
			}
		} else if a.Job != p.char.Job || !runeSlotted(p, a.El) || runeLevel(p, a.El) < a.Unlock {
			continue
		}
		cost := math.Round(a.Cost * p.stats.RuneCost)
		if p.res < cost || (a.Proc.Chance < 100 && w.deps.Rand.Float64()*100 >= a.Proc.Chance) {
			continue
		}
		m := p.zone.monsters[tid]
		if a.Target == "enemy" && (m == nil || !m.alive()) {
			continue
		}
		p.res -= cost
		p.cdReady[a.ID] = now + int64(a.CdMs*(1-p.cdr()))
		w.fire(p, &pendingCast{ab: *a, mul: mul, el: a.El, tid: tid}, now)
	}
}
