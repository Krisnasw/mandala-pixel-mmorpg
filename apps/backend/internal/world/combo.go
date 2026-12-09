package world

import (
	"encoding/json"
	"errors"
	"slices"
	"sort"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/combat"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/skill"
)

// advanceCombo counts a class skill toward the class combo and fires the finisher on the last step,
// then the finisher procs. The client shows progress from {t:"combo", i, name}.
// shortcut: the finisher bursts around the target (or the caster with no target).
func (w *World) advanceCombo(p *Player, id string, tid int64, now int64) {
	cs := &w.deps.Data.Abilities.Combos
	x := cs.For(p.char.Job)
	if x == nil || p.char.Level < cs.Level {
		return
	}
	i := cs.Next(x, p.combo, p.comboAt, now, id)
	if i == 0 && p.combo == 0 {
		return
	}
	p.combo, p.comboAt = i, now
	w.send(p.conn, map[string]any{"t": "combo", "i": i, "name": x.Name})
	if i < len(x.Steps) {
		return
	}
	p.combo = 0
	z := p.zone
	cx, cy := p.x, p.y
	if m := z.monsters[tid]; m != nil && m.alive() {
		cx, cy = m.x, m.y
	} else if v := z.players[tid]; v != nil && v != p && v.alive() {
		cx, cy = v.x, v.y
	}
	atk := p.stats.Atk
	if x.Magic {
		atk = p.stats.Matk
	}
	for _, m := range z.monstersNear(cx, cy, x.R, 0) {
		hit := combat.Roll(combat.Attack{Atk: atk * p.fx.atkMul() * m.fx.takeMul(""), Mul: x.Mul,
			CritPct: p.stats.Crit + p.fx.sum("focus", 100), CritDmg: p.stats.CritDmg + p.fx.sum("ferocity", 1)},
			m.def.Def*m.fx.defMul(), w.deps.Rand)
		z.damage(m.id, hit, p.char.ID)
		z.hurtMonster(m, p, hit.Amount, now)
	}
	for _, v := range z.playersNear(p, cx, cy, x.R, 0, now) {
		hit := combat.Roll(combat.Attack{Atk: atk * p.fx.atkMul() * v.fx.takeMul(""), Mul: x.Mul,
			CritPct: p.stats.Crit + p.fx.sum("focus", 100), CritDmg: p.stats.CritDmg + p.fx.sum("ferocity", 1)},
			v.stats.Def*v.fx.defMul(), w.deps.Rand)
		w.hitPlayer(p, v, hit, now)
	}
	w.procs(p, "finisher", "", tid, now)
}

var errBadLoadout = errors.New("Unknown loadout slot")

// loadout is one saved build (the client's v7e shape): skill ranks and rune slots.
type loadout struct {
	Name   string         `json:"name"`
	Skills map[string]int `json:"skills"`
	Slots  []*string      `json:"slots"`
}

const loadoutSlots = 3 // the client's _8

// saveLoadout stores the current build in a slot (the client trims the name to 20 letters).
func (w *World) saveLoadout(p *Player, slot int, name string) error {
	if slot < 0 || slot >= loadoutSlots {
		return errBadLoadout
	}
	clean := []rune{}
	for _, r := range name {
		if len(clean) < 20 && (r == ' ' || r == '\'' || r == '-' || r >= '0' && r <= '9' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r > 127) {
			clean = append(clean, r)
		}
	}
	if len(clean) == 0 {
		clean = []rune("Loadout " + string(rune('1'+slot)))
	}
	for len(p.asc.Loadouts) < loadoutSlots {
		p.asc.Loadouts = append(p.asc.Loadouts, nil)
	}
	skills := map[string]int{}
	for k, v := range p.build.Skills {
		if k != skill.AuraKey {
			skills[k] = min(v, 9)
		}
	}
	p.asc.Loadouts[slot] = loadout{Name: string(clean), Skills: skills, Slots: slices.Clone(p.build.Runes.Slots)}
	w.sendAsc(p)
	w.save(p.char.ID, p.progress())
	return nil
}

// loadLoadout refunds the build and learns the saved one rank by rank through the normal learn rules,
// so a loadout can never hold more than the character could learn now. Out of combat only, like respec.
func (w *World) loadLoadout(p *Player, slot int) error {
	if slot < 0 || slot >= len(p.asc.Loadouts) || p.asc.Loadouts[slot] == nil {
		return errBadLoadout
	}
	if p.inCombat(w.nowMs()) {
		return errInCombat
	}
	var lo loadout
	if err := remarshal(p.asc.Loadouts[slot], &lo); err != nil {
		return errBadLoadout
	}
	r := w.deps.Data.Skills
	r.Reset(&p.build)
	ids := make([]string, 0, len(lo.Skills))
	for id := range lo.Skills {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for progress := true; progress; { // repeat: a skill's requirements may come later in the list
		progress = false
		for _, id := range ids {
			if p.build.Skills[id] < lo.Skills[id] &&
				r.CanLearn(p.char.Job, p.char.Level, max(1, p.char.Stage), p.build, id) == "" {
				skill.Learn(&p.build, id)
				progress = true
			}
		}
	}
	for i := range p.build.Runes.Slots {
		p.build.Runes.Slots[i] = nil
		if i < len(lo.Slots) && lo.Slots[i] != nil && p.build.Runes.Lv[*lo.Slots[i]] >= 1 {
			p.build.Runes.Slots[i] = lo.Slots[i]
		}
	}
	w.sendBuild(p)
	w.save(p.char.ID, p.progress())
	return nil
}

// remarshal reads a loadout kept as decoded JSON (any) into its struct.
func remarshal(v any, out any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, out)
}
