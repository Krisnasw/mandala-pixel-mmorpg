package world

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/gamedata"
)

// Armaments and gear sets. A character's gear blob (the client's Z5: {arm, sig, soul, soulLv}) lives in
// game.characters.gear; only "arm" is owned here, every other key is kept as stored so the sigil and soul
// systems can share the blob.

var (
	errArmLevel = fmt.Errorf("Armaments unlock at level %d", item.ArmMinLevel)
	errArmSlot  = errors.New("No such equipment slot")
	errArmMax   = errors.New("That armament is at its maximum")
	errNoArmMat = errors.New("Not enough armament materials")
)

type gearState struct {
	rest map[string]json.RawMessage // keys this file does not own
	arm  map[string]int
}

// loadGear reads the stored blob and drops what the client's KOe would: levels outside 1..ArmMax and
// slots that do not exist.
func loadGear(raw []byte, r *item.Rules) gearState {
	g := gearState{rest: map[string]json.RawMessage{}, arm: map[string]int{}}
	_ = json.Unmarshal(raw, &g.rest) // a corrupt blob starts empty
	var arm map[string]int
	if json.Unmarshal(g.rest["arm"], &arm) == nil {
		for slot, n := range arm {
			if n > 0 && slices.Contains(r.Slots, slot) {
				g.arm[slot] = min(n, item.ArmMax)
			}
		}
	}
	delete(g.rest, "arm")
	return g
}

func (g gearState) marshal() []byte {
	out := map[string]any{"arm": g.arm}
	for k, v := range g.rest {
		out[k] = v
	}
	b, _ := json.Marshal(out)
	return b
}

// view is the gear the client reads (the client's Z5 shape); the sigil and soul parts default to empty.
func (g gearState) view() map[string]any {
	out := map[string]any{"arm": g.arm, "sig": make([]any, 6), "soul": make([]any, 5), "soulLv": []int{1, 1, 1, 1, 1}}
	for k, v := range g.rest {
		out[k] = v
	}
	return out
}

// armMultipliers is the client's x_: per-slot base-stat multipliers, from level 30.
func (p *Player) armMultipliers(d *gamedata.Data) map[string]float64 {
	if p.char.Level < item.ArmMinLevel {
		return nil
	}
	return d.Items.ArmMultipliers(p.gear.arm)
}

// applyGearSets adds the worn sets' bonuses (the client's R5, after the gear sum) and the armament set
// (P$, which comes after R5 in the client's pipeline).
func (p *Player) applyGearSets(d *gamedata.Data) {
	r := d.Items
	for _, b := range r.ActiveSetBonuses(p.bag.Eq) {
		for stat, v := range b.Flat {
			if f := statField(&p.stats, stat); f != nil {
				*f = r.Round(stat, *f+v)
			}
		}
		for stat, c := range b.Pct {
			if f := statField(&p.stats, stat); f != nil {
				*f = math.Floor(*f*(1+c) + 0.5) // the client's Math.round
			}
		}
	}
	if p.char.Level < item.ArmMinLevel {
		return
	}
	a := item.ArmAccessory(p.gear.arm)
	p.stats.Atk += a.Atk
	p.stats.Matk += a.Matk
	p.stats.Def += a.Def
	p.stats.MaxHP += a.MaxHp
	if j := d.Jobs[p.char.Job]; j != nil && j.Resource != "rage" {
		p.stats.MaxRes += a.Mana
	}
}

// arm is {t:"inv", op:"arm", slot}: pay the gold and materials of the next level; it works with probability
// ArmChance and otherwise falls back to ArmFallback. The slot needs no item worn. Reports whether stats
// changed.
func (w *World) arm(p *Player, slot string) (bool, error) {
	r := w.deps.Data.Items
	if p.char.Level < item.ArmMinLevel {
		return false, errArmLevel
	}
	if !slices.Contains(r.Slots, slot) {
		return false, errArmSlot
	}
	lv := p.gear.arm[slot]
	if lv >= item.ArmMax {
		return false, errArmMax
	}
	cost := item.ArmCostFor(lv)
	if p.char.Gold < cost.Gold {
		return false, errNoGold
	}
	trial := p.bag.Clone()
	if trial.TakeBase(cost.Mat, cost.Qty) != nil {
		return false, errNoArmMat
	}
	p.bag, p.char.Gold = trial, p.char.Gold-cost.Gold
	w.track(p, "arm", 1)
	if w.deps.Rand.Float64()*100 < item.ArmChance(lv) {
		p.gear.arm[slot] = lv + 1
		w.trackMax(p, "arm", int64(lv+1))
		w.sys(p, "upgrade_ok", fmt.Sprintf("Armament enhanced to +%d", lv+1))
	} else {
		if to := item.ArmFallback(lv); to > 0 {
			p.gear.arm[slot] = to
		} else {
			delete(p.gear.arm, slot)
		}
		w.sys(p, "upgrade_fail", "The enhancement failed")
	}
	w.save(p.char.ID, p.progress())
	return true, nil
}

// giveDrops puts extra boss drops (armament materials) in the bag and tells the client; a full bag loses
// the rest like any loot.
func (w *World) giveDrops(p *Player, items []item.Item) {
	if len(items) == 0 {
		return
	}
	added, lost := w.deps.Data.Items.Add(&p.bag, items, newUID)
	if added == nil {
		added = []item.Item{}
	}
	w.send(p.conn, map[string]any{"t": "loot", "gold": 0, "items": added})
	if lost > 0 {
		w.refuse(p, item.ErrBagFull)
	}
	w.sendInv(p)
}
