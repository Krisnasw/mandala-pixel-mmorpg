package world

import (
	"errors"
	"slices"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/quest"
)

var (
	errNotNear      = errors.New("Too far away")
	errNodeGrowing  = errors.New("It has not grown back yet")
	errNeedsProf    = errors.New("Needs a higher profession level")
	errCacheOpened  = errors.New("Already opened")
	errNothingThere = errors.New("Nothing to gather here")
)

// gather picks one material from a node the player stands by. Each node regrows per player after the
// client's iq.
// shortcut: professions (mining, herbalism) have no levels yet, so only tier-1 nodes can be gathered,
// which is also all the client lets a new character try.
func (w *World) gather(p *Player, id string) error {
	d := w.deps.Data
	o := d.ObjectByID(p.zone.def.ID, id)
	switch {
	case o == nil || o.Kind != "node" || o.Res == "":
		return errNothingThere
	case !w.nearNPC(p, id):
		return errNotNear
	case o.Tier > 1:
		return errNeedsProf
	}
	now := w.nowMs()
	if p.nodeCd[id] > now {
		return errNodeGrowing
	}
	if _, lost := d.Items.Add(&p.bag, []item.Item{{Base: o.Res, Ilvl: 1, Aff: []item.Affix{}, Qty: 1}}, newUID); lost > 0 {
		return item.ErrBagFull
	}
	p.nodeCd[id] = now + d.Travel.NodeCdMs
	w.send(p.conn, map[string]any{"t": "nodes", "cd": [][]any{{id, d.Travel.NodeCdMs}}})
	w.sendInv(p)
	w.advance(p, func(ob *quest.Objective) int {
		if ob.Kind == "collect" && ob.Item == o.Res {
			return 1
		}
		return 0
	})
	w.save(p.char.ID, p.progress())
	return nil
}

// openCache opens a hidden cache once per character: it joins the discovered list (which hides it in
// the client), pays a small reward and counts for "discover" objectives of its region.
// shortcut: the reward (gold by region level and an upgrade stone) is ours; the client does not define one.
func (w *World) openCache(p *Player, id string) error {
	d := w.deps.Data
	o := d.ObjectByID(p.zone.def.ID, id)
	switch {
	case o == nil || o.Kind != "cache":
		return errNothingThere
	case slices.Contains(p.disc, id):
		return errCacheOpened
	case !w.nearNPC(p, id):
		return errNotNear
	}
	p.disc = append(p.disc, id)
	gold := int64(max(1, p.zone.def.Level[0]) * 10)
	p.char.Gold += gold
	stone := []item.Item{{Base: "upgrade_stone", Ilvl: 1, Aff: []item.Affix{}, Qty: 1}}
	added, _ := d.Items.Add(&p.bag, stone, newUID)
	if added == nil {
		added = []item.Item{}
	}
	w.send(p.conn, map[string]any{"t": "disc", "list": p.disc})
	w.send(p.conn, map[string]any{"t": "loot", "gold": gold, "items": added})
	w.sys(p, "cache", "You found a hidden cache.")
	w.sendInv(p)
	zone := p.zone.def.ID
	w.advance(p, func(ob *quest.Objective) int {
		if ob.Kind == "discover" && ob.Zone == zone {
			return 1
		}
		return 0
	})
	w.save(p.char.ID, p.progress())
	return nil
}
