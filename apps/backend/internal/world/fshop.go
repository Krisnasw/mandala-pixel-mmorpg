package world

import (
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/quest"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/gamedata"
)

// Faction shops ({t:"quest", op:"shop", faction, base, tier}): the lorekeeper of a faction's own region, or of
// any town, sells the faction's wares for gold, each tier of each ware once per character, from the
// reputation tier the client's _q gives it. The lines and their prices are the client's (game.json "fshop").
// A purchase is recorded in quests.fs under the client's key (Aq): "faction:base", "faction@zone:base" in a
// town of another region, plus "#tier" from the second tier on.

var (
	errUnknownFaction = errors.New("Unknown faction")
	errNotFaction     = errors.New("Not sold by this faction")
	errFsOnce         = errors.New("You have already bought that; the faction sells it to you only once")
	errNoLorekeeper   = errors.New("Talk to the lorekeeper to do that")
)

// factionShopOf mirrors the client's iw: the shop a zone's lorekeeper runs and the key prefix of its purchases.
func (w *World) factionShopOf(zone, faction string) (id, prefix string, shop []gamedata.FactionLine) {
	fs := &w.deps.Data.FShop
	var own string
	for _, f := range fs.Factions {
		if f.Region == zone && (own == "" || f.ID == faction) {
			own, shop = f.ID, f.Shop
		}
	}
	if own != "" {
		return own, own + ":", shop
	}
	if z, ok := fs.Zones[zone]; ok && w.deps.Data.Quests.Factions[z.Faction] != "" {
		return z.Faction, z.Faction + "@" + zone + ":", z.Shop
	}
	return "", "", nil
}

func (w *World) factionShop(p *Player, in Input) error {
	d := w.deps.Data
	if _, ok := d.Quests.Factions[in.Faction]; !ok {
		return errUnknownFaction
	}
	zone := p.zone.def.ID
	fid, prefix, shop := w.factionShopOf(zone, in.Faction)
	if fid != in.Faction {
		return errNotFaction
	}
	near := false
	for _, o := range d.Objects[zone] {
		near = near || o.Kind == "lorekeeper" && math.Hypot(p.x-o.X, p.y-o.Y) <= npcReach
	}
	if !near {
		return errNoLorekeeper
	}
	var tier *gamedata.FactionTier
	var line gamedata.FactionLine
	for _, l := range shop {
		if l.Base != in.Base {
			continue
		}
		for _, t := range d.FShop.TiersOf(l, len(d.Quests.RepTiers)) {
			if t.I == in.Tier {
				line, tier = l, &t
			}
		}
	}
	if tier == nil {
		return errNotFaction
	}
	key := prefix + line.Base
	if tier.I != 0 {
		key = fmt.Sprintf("%s#%d", key, tier.I)
	}
	switch {
	case slices.Contains(p.quests.Fs, key):
		return errFsOnce
	case d.Quests.RepTier(p.rep[fid]) < tier.Rank:
		return fmt.Errorf("Requires %s reputation with %s", d.Quests.RepTiers[tier.Rank].Name, d.Quests.Factions[fid])
	case p.char.Gold < tier.Price:
		return errNoGold
	}
	trial := item.Bag{Inv: slices.Clone(p.bag.Inv), Eq: p.bag.Eq}
	if _, lost := d.Items.Add(&trial, []item.Item{{Base: line.Base, Ilvl: 1, Aff: []item.Affix{}, Qty: tier.Qty}}, newUID); lost > 0 {
		return item.ErrBagFull
	}
	p.bag.Inv = trial.Inv
	p.char.Gold -= tier.Price
	p.quests.Fs = append(p.quests.Fs, key)
	w.sendInv(p)
	w.sendQuests(p)
	w.save(p.char.ID, p.progress())
	return nil
}

// repGifts adds the gifts for the reputation tiers a turn-in newly reaches (the client's REP_GIFT) to the bag
// copy it is building, and tells the player of each rise.
func (w *World) repGifts(p *Player, trial *item.Bag, gains []quest.Pair) (rises []string, err error) {
	d := w.deps.Data
	for _, g := range gains {
		before := d.Quests.RepTier(p.rep[g.Key])
		after := d.Quests.RepTier(min(d.Quests.RepCap, p.rep[g.Key]+g.N))
		for t := before + 1; t <= after; t++ {
			rises = append(rises, fmt.Sprintf("%s is now %s with %s.", p.char.Name, d.Quests.RepTiers[t].Name, d.Quests.Factions[g.Key]))
			for _, gift := range d.FShop.Gifts[t] {
				base, _ := gift[0].(string)
				qty, _ := gift[1].(float64)
				if _, lost := d.Items.Add(trial, []item.Item{{Base: base, Ilvl: 1, Aff: []item.Affix{}, Qty: int(qty)}}, newUID); lost > 0 {
					return nil, item.ErrBagFull
				}
			}
		}
	}
	return rises, nil
}
