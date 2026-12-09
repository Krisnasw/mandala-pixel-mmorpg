package world

import (
	"errors"
	"math"
	"slices"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/skill"
)

var errUnknownAura = errors.New("Unknown aura")

// setAura turns a class aura on ({t:"aura", id}) or off (id ""), like the client's arts panel.
func (w *World) setAura(p *Player, id string) {
	if id == "" {
		delete(p.build.Skills, skill.AuraKey)
	} else {
		au := w.deps.Data.Abilities.Auras
		i := slices.IndexFunc(au.List, func(a skill.Aura) bool { return a.ID == id })
		if i < 0 {
			w.refuse(p, errUnknownAura)
			return
		}
		if why := au.List[i].Locked(p.char.Job, p.char.Level, max(1, p.char.Stage)); why != "" {
			w.refuse(p, errors.New(why))
			return
		}
		p.build.Skills[skill.AuraKey] = i + 1
	}
	w.sendBuild(p)
	w.save(p.char.ID, p.progress())
}

// tickAura refreshes the active aura once per aura tick: its party statuses on the holder (no parties
// party members in range, the holder included), its enemy statuses on monsters in range.
func (w *World) tickAura(p *Player, now int64) {
	au := w.deps.Data.Abilities.Auras
	n := p.build.Skills[skill.AuraKey]
	if n < 1 || n > len(au.List) || now < p.auraAt || !p.alive() {
		return
	}
	p.auraAt = now + au.TickMs
	a := &au.List[n-1]
	if a.Locked(p.char.Job, p.char.Level, max(1, p.char.Stage)) != "" { // e.g. a level lost to a reset
		return
	}
	until := now + 2*au.TickMs // outlives the next tick, so it never flickers
	near := w.partyNear(p, p.x, p.y, au.Range)
	for _, s := range a.Party {
		if i, d := w.deps.Data.Abilities.Status(s.ID); d != nil {
			for _, o := range near {
				o.fx.add(i, d, until, 1, s.Pow, 0, p.char.ID, now)
				o.hpDirty = true
			}
		}
	}
	if a.CleanseMs > 0 && now >= p.cleanseAt { // purity: one harmful effect lifted per period
		p.cleanseAt = now + a.CleanseMs
		p.fx.cleanse(1)
	}
	els := w.deps.Data.Abilities.Elements
	for _, s := range a.Enemy {
		i, d := w.deps.Data.Abilities.Status(s.ID)
		if d == nil {
			continue
		}
		el := ""
		if a.Rotate && len(els) > 0 { // a different element every tick
			el = els[int(now/au.TickMs)%len(els)]
		}
		for _, m := range p.zone.monsters {
			if m.alive() && math.Hypot(m.x-p.x, m.y-p.y) <= au.Range+m.def.Radius {
				f := m.fx.add(i, d, until, 1, s.Pow, 0, p.char.ID, now)
				if el != "" {
					f.el = el
				}
				m.hpDirty = true
			}
		}
	}
	p.hpDirty = true
}
