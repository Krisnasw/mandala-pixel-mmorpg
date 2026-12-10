package world

import (
	"errors"
	"fmt"
	"slices"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/profession"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/quest"
)

var (
	errNotNear      = errors.New("Too far away")
	errNodeGrowing  = errors.New("It has not grown back yet")
	errCacheOpened  = errors.New("Already opened")
	errNothingThere = errors.New("Nothing to gather here")
)

// gather picks materials from a node the player stands by. Each node regrows per player after the
// client's iq. The node's profession must have the tier's level (qu), the gather spends energy (rx), mining
// adds ore with its level (X$), a roll of the haul multiplies the yield (oDe) and the gather earns
// profession experience (j9).
func (w *World) gather(p *Player, id string) error {
	d := w.deps.Data
	o := d.ObjectByID(p.zone.def.ID, id)
	switch {
	case o != nil && o.Kind == "crystal":
		return w.gatherCrystal(p, id)
	case o == nil || o.Kind != "node" || o.Res == "":
		return errNothingThere
	case !w.nearNPC(p, id):
		return errNotNear
	}
	prof, tier := d.Life.ProfOf(o.Res), d.Life.TierOf(o.Res)
	if prof == "" {
		return errNothingThere
	}
	lv := p.life.Prof[prof].Lv
	if need := profession.LevelFor(tier); lv < need {
		return gateText(prof, need, tier, lv, d.Items.Def(o.Res).Name)
	}
	now := w.nowMs()
	if p.nodeCd[id] > now {
		return errNodeGrowing
	}
	cost, left := profession.EnergyCost(tier), p.energyLeft(now)
	if left < cost {
		return fmt.Errorf("Not enough energy: this takes %d, you have %d (it fills again tomorrow)", cost, left)
	}
	qty := 1
	if prof == "mining" {
		qty += profession.ExtraOre(lv)
	}
	qty *= profession.Haul(lv, w.deps.Rand.Float64())
	qty = w.omenQty(qty, "fair_winds", "gather")
	trial := p.bag.Clone()
	if _, lost := d.Items.Add(&trial, []item.Item{{Base: o.Res, Ilvl: 1, Aff: []item.Affix{}, Qty: qty}}, newUID); lost > 0 {
		return item.ErrBagFull
	}
	p.bag = trial
	p.life.Energy.N, p.life.Energy.Day = left-cost, profession.Day(now)
	p.gainProf(prof, profession.GatherXP(tier))
	p.nodeCd[id] = now + d.Travel.NodeCdMs
	w.send(p.conn, map[string]any{"t": "nodes", "cd": [][]any{{id, d.Travel.NodeCdMs}}})
	w.sendInv(p)
	w.sendLife(p)
	w.track(p, "gather", 1)
	w.track(p, "energy", cost)
	w.advance(p, func(ob *quest.Objective) int {
		if ob.Kind == "collect" && ob.Item == o.Res {
			return qty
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
