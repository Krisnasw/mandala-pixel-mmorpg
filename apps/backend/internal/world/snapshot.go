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
		"stats": p.stats, "res": math.Floor(p.res), "exp": c.Exp, "next": w.deps.Data.ExpToNext(c.Level), "gold": c.Gold,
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

// Interest management: a player is sent only what is within viewRange; an entity leaves only past
// viewRange+viewMargin so ones at the edge do not flicker. The client drops an entity on rm and rebuilds
// it from a later add, and keeps the selected target by id, so leaving the range is clean.
// Sizing: the client's widest view is a 3840x2160 screen at one device pixel per world pixel (camera zoom -2,
// integer scale 1), so the farthest visible corner is hypot(3840, 2160)/2 = 2203 px from the player; viewRange
// adds about 150 px for sprites and name tags that reach into view from outside it.
// shortcut: a screen bigger than 4K at scale 1 loses entities in its far corners, derive viewRange from the
// largest screen the client reports if that matters.
var (
	viewRange  = 2350.0
	viewMargin = 300.0
)

const gridCell = 1200 // about viewRange/2: a query touches a handful of cells

type gridEnt struct {
	id   int64
	x, y float64
	p    *Player
	m    *monster
}

type gridKey [2]int32

func cellOf(v float64) int32 { return int32(math.Floor(v / gridCell)) }

// buildGrid buckets the zone's players and visible monsters once per tick (O(n)), reusing the cell slices.
func (z *zone) buildGrid() {
	if z.grid == nil {
		z.grid = map[gridKey][]gridEnt{}
	}
	for k := range z.grid {
		z.grid[k] = z.grid[k][:0]
	}
	for id, p := range z.players {
		k := gridKey{cellOf(p.x), cellOf(p.y)}
		z.grid[k] = append(z.grid[k], gridEnt{id: id, x: p.x, y: p.y, p: p})
	}
	for id, m := range z.monsters {
		if m.visible {
			k := gridKey{cellOf(m.x), cellOf(m.y)}
			z.grid[k] = append(z.grid[k], gridEnt{id: id, x: m.x, y: m.y, m: m})
		}
	}
}

// broadcast sends each player its snapshot: newly visible entities (add), gone ones (rm), movement (mv),
// HP changes, this tick's events and damage, plus its own authoritative state (x, y, a, me).
func (z *zone) broadcast(now int64) {
	z.buildGrid()
	for _, p := range z.players {
		z.w.send(p.conn, z.snapFor(p, now))
	}
	for _, p := range z.players {
		p.moved, p.hpDirty = false, false
	}
	for _, m := range z.monsters {
		m.moved, m.hpDirty = false, false
	}
	z.ev, z.dm = nil, nil
}

func (z *zone) snapFor(p *Player, now int64) map[string]any {
	var add []any
	var rm []int64
	var mv, hp [][]any
	for id := range p.seen {
		var gone bool
		if id >= monsterIDBase {
			m := z.monsters[id]
			gone = m == nil || !m.visible || math.Hypot(m.x-p.x, m.y-p.y) > viewRange+viewMargin
		} else {
			o := z.players[id]
			gone = o == nil || math.Hypot(o.x-p.x, o.y-p.y) > viewRange+viewMargin
		}
		if gone {
			delete(p.seen, id)
			rm = append(rm, id)
		}
	}
	reach := viewRange + viewMargin
	x0, x1, y0, y1 := cellOf(p.x-reach), cellOf(p.x+reach), cellOf(p.y-reach), cellOf(p.y+reach)
	for k, cell := range z.grid {
		if k[0] < x0 || k[0] > x1 || k[1] < y0 || k[1] > y1 {
			continue
		}
		for _, e := range cell {
			if e.p == p {
				continue
			}
			if !p.seen[e.id] {
				if math.Hypot(e.x-p.x, e.y-p.y) > viewRange {
					continue
				}
				p.seen[e.id] = true
				if e.p != nil {
					add = append(add, e.p.remote())
				} else {
					add = append(add, e.m.remote())
				}
				continue
			}
			if e.p != nil {
				if e.p.moved {
					mv = append(mv, []any{e.id, e.p.x, e.p.y, e.p.dir, 1})
				}
				if e.p.hpDirty {
					hp = append(hp, []any{e.id, math.Ceil(e.p.hp), e.p.stats.MaxHP, e.p.fx.bits()})
				}
			} else {
				if e.m.moved {
					mv = append(mv, []any{e.id, e.m.x, e.m.y, e.m.dir, b2i(e.m.moving)})
				}
				if e.m.hpDirty {
					hp = append(hp, []any{e.id, e.m.hp, e.m.def.HP, e.m.fx.bits()})
				}
			}
		}
	}
	deadMs := int64(0)
	if !p.alive() {
		deadMs = max(1, p.deadUntil-now)
	}
	me := map[string]any{"st": p.fx.mine(now), "dead": deadMs, "hp": math.Ceil(p.hp), "res": math.Floor(p.res), "exp": p.char.Exp,
		"tgt": p.target, "atk": b2i(p.attacking)}
	if p.xpGain > 0 {
		me["xp"], p.xpGain = p.xpGain, 0
	}
	snap := map[string]any{"t": "snap", "k": now / movement.TickMs, "a": p.ack, "x": p.x, "y": p.y, "me": me}
	putIf(snap, "add", add)
	putIf(snap, "rm", rm)
	putIf(snap, "mv", mv)
	putIf(snap, "hp", hp)
	putIf(snap, "ev", p.near(z.ev, 0, 0))
	putIf(snap, "dm", p.near(z.dm, 0, 3))
	return snap
}

// near keeps the rows that concern p: it is one of the ids at cols a or b, or one of them is in p.seen
// (an entity the player cannot see has nothing to draw).
func (p *Player) near(rows [][]any, a, b int) [][]any {
	if len(rows) == 0 {
		return nil
	}
	var out [][]any
	for _, r := range rows {
		if p.knows(r[a]) || p.knows(r[b]) {
			out = append(out, r)
		}
	}
	return out
}

func (p *Player) knows(v any) bool {
	id, ok := v.(int64)
	return ok && (id == p.char.ID || p.seen[id])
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
