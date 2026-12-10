package world

import (
	"maps"
	"math"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/movement"
)

// welcome is the first message after join: the player's own state, bag and equipment, and the empty
// sections of later milestones the client expects (skills, runes, discoveries).
func (w *World) welcome(p *Player) map[string]any {
	c := p.char
	return map[string]any{
		"t": "welcome", "zone": p.zone.def.ID, "channel": 1, "x": p.x, "y": p.y, "hp": p.hp, "fxs": 1,
		"self": map[string]any{"id": c.ID, "uuid": c.UUID, "name": c.Name, "job": c.Job, "level": c.Level,
			"stage": c.Stage, "ap": rawJSON(c.Appearance)},
		"stats": p.stats, "res": p.res, "exp": c.Exp, "next": w.deps.Data.ExpToNext(c.Level), "gold": c.Gold,
		"build": p.build, "arena": p.arena, "dev": p.role.Staff(),
		"inv": p.bag.Inv, "eq": p.bag.Eq, "disc": p.disc,
		"auto": w.autoCfg(p), "bank": p.bank.view(), "gear": p.gearView(), "rd": p.shop.RD, "comp": p.comp.View(),
	}
}

func (p *Player) remote() map[string]any {
	m := map[string]any{"id": p.char.ID, "name": p.char.Name, "job": p.char.Job, "level": p.char.Level,
		"stage": p.char.Stage, "ap": rawJSON(p.char.Appearance), "x": p.x, "y": p.y, "d": p.dir,
		"hp": math.Ceil(p.hp), "mhp": p.stats.MaxHP, "st": p.fx.bits()}
	if p.life.Aura != "" {
		m["wk"] = p.life.Aura // the aura glow others see on the weapon
	}
	maps.Copy(m, p.look())
	return m
}

func (m *monster) remote() map[string]any {
	return map[string]any{"id": m.id, "mt": m.def.ID, "name": m.def.Name, "level": m.def.Level,
		"x": m.x, "y": m.y, "d": m.dir, "hp": m.hp, "mhp": m.def.HP, "st": m.fx.bits()}
}

// broadcast sends each player its snapshot: newly visible entities (add), gone ones (rm), movement (mv),
// HP changes, this tick's events and damage, plus its own authoritative state (x, y, a, me).
func (z *zone) broadcast(now int64) {
	var mv, hp [][]any
	for _, p := range z.players {
		if p.moved {
			mv = append(mv, []any{p.char.ID, p.x, p.y, p.dir, 1})
		}
		if p.hpDirty {
			hp = append(hp, []any{p.char.ID, math.Ceil(p.hp), p.stats.MaxHP, p.fx.bits()})
		}
	}
	for _, m := range z.monsters {
		if m.moved && m.visible {
			mv = append(mv, []any{m.id, m.x, m.y, m.dir, b2i(m.moving)})
		}
		if m.hpDirty && m.visible {
			hp = append(hp, []any{m.id, m.hp, m.def.HP, m.fx.bits()})
		}
	}
	for _, p := range z.players {
		z.w.send(p.conn, z.snapFor(p, now, mv, hp))
	}
	for _, p := range z.players {
		p.moved, p.hpDirty = false, false
	}
	for _, m := range z.monsters {
		m.moved, m.hpDirty = false, false
	}
	z.ev, z.dm = nil, nil
}

func (z *zone) snapFor(p *Player, now int64, mv, hp [][]any) map[string]any {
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
		var gone bool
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
	deadMs := int64(0)
	if !p.alive() {
		deadMs = max(1, p.deadUntil-now)
	}
	me := map[string]any{"st": p.fx.mine(now), "dead": deadMs, "hp": math.Ceil(p.hp), "res": p.res, "exp": p.char.Exp,
		"tgt": p.target, "atk": b2i(p.attacking)}
	if p.xpGain > 0 {
		me["xp"], p.xpGain = p.xpGain, 0
	}
	snap := map[string]any{"t": "snap", "k": now / movement.TickMs, "a": p.ack, "x": p.x, "y": p.y, "me": me}
	putIf(snap, "add", add)
	putIf(snap, "rm", rm)
	putIf(snap, "mv", withoutSelf(mv, p.char.ID))
	putIf(snap, "hp", hp)
	putIf(snap, "ev", z.ev)
	putIf(snap, "dm", z.dm)
	return snap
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

func putIf[T any](m map[string]any, k string, v []T) {
	if len(v) > 0 {
		m[k] = v
	}
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// rawJSON embeds stored JSON verbatim (the appearance blob), or {} when empty.
type rawJSON []byte

func (r rawJSON) MarshalJSON() ([]byte, error) {
	if len(r) == 0 {
		return []byte("{}"), nil
	}
	return r, nil
}
