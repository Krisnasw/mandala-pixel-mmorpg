package world

import (
	"encoding/json"
	"errors"
	"math"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/gamedata"
)

// Souls (the client's Souls tab: {t:"inv", op} soul, unsoul, soulup, soulmerge). A soul is a bag item
// (kind "soul"); the five worn ones and each slot's level live in the character's `souls` column, saved
// with the bag in one statement, so an item is never in both places or lost between them.
// shortcut: only the main stats and Cooldown Reduction act in combat; the other sub-stats (pen, effHit,
// tenacity, bossDmg, block, healRecv, area, acc, critRes) are totalled and shown but no rule reads them
// yet, and the class set effects (SOUL_SET_*) are not applied; revisit with the combat rules.
// shortcut: no drop source yet: souls come from Endless Rift floors and dismantling, neither exists here.

const nMax = -1 // Input.N for the client's "max"

var (
	errNotSoul    = errors.New("Not a soul")
	errBadSlot    = errors.New("No such soul slot")
	errSlotEmpty  = errors.New("That slot has no soul")
	errSoulMaxed  = errors.New("This soul slot is at its highest level")
	errNoEssence  = errors.New("Not enough Soul Essence")
	errSoulMerge  = map[string]error{"count": errors.New("Pick exactly 5 souls"), "kind": errNotSoul, "tier": errors.New("Souls to combine must share a tier")}
	errSoulMerge0 = errors.New("Pick each soul once")
)

// soulState is the saved part: the worn soul of each slot (null when empty) and each slot's level.
type soulState struct {
	Soul [5]*item.Item `json:"soul"`
	Lv   [5]int        `json:"lv"`
	cdr  float64       // Cooldown Reduction in percent, from the worn souls (set by applySouls)
}

func (w *World) loadSouls(p *Player, raw []byte) {
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &p.souls) // a corrupt blob starts empty rather than blocking the join
	}
	for i := range p.souls.Lv {
		p.souls.Lv[i] = max(1, min(w.deps.Data.Souls.MaxLevel, p.souls.Lv[i]))
		if it := p.souls.Soul[i]; it != nil && w.deps.Data.Souls.TypeOf(it.Base) != i {
			p.souls.Soul[i] = nil
		}
	}
}

// gear is the client's gear blob (Z5): armaments and sigils are not here yet, the souls are.
func (p *Player) gear() map[string]any {
	soul := make([]*item.Item, len(p.souls.Soul))
	for i, it := range p.souls.Soul {
		if it != nil {
			c := *it
			c.Sl = p.souls.Lv[i] // Qde: a worn soul carries its slot level
			soul[i] = &c
		}
	}
	return map[string]any{"arm": map[string]int{}, "sig": make([]any, 6), "soul": soul, "soulLv": p.souls.Lv}
}

// applySouls adds the worn souls' main stats to the stats (the client's k$) and keeps the sub-stat totals.
func (p *Player) applySouls(d *gamedata.Data) {
	s := d.Souls
	rage := d.Jobs[p.char.Job] != nil && d.Jobs[p.char.Job].Resource == "rage"
	for i, it := range p.souls.Soul {
		if it == nil {
			continue
		}
		for stat, v := range s.MainStats(s.Types[i], p.souls.Lv[i], !rage) {
			if f := statField(&p.stats, stat); f != nil {
				*f += v
			}
		}
	}
	p.souls.cdr = s.Totals(p.souls.Soul[:], p.souls.Lv[:])["cdr"]
}

// cdr is the share a cooldown is cut by: Clarity plus the souls' Cooldown Reduction, at most half.
func (p *Player) cdr() float64 { return math.Min(0.5, p.fx.sum("clarity", 1)+p.souls.cdr/100) }

func (w *World) soulOp(p *Player, in Input) error {
	if w.deps.Data.Souls == nil {
		return errNotYet
	}
	var err error
	switch in.Op {
	case "soul":
		err = w.soulEquip(p, in.UID)
	case "unsoul":
		err = w.soulUnequip(p, in.Slot2)
	case "soulup":
		err = w.soulLevelUp(p, in.Slot2, in.N)
	default:
		err = w.soulMerge(p, in.UIDs)
	}
	if err == nil {
		p.recalcStats(w.deps.Data)
		w.sendStats(p)
		w.save(p.char.ID, p.progress())
	}
	return err
}

// soulEquip wears a bag soul in the slot of its type; the soul worn there comes back to the bag in its place.
func (w *World) soulEquip(p *Player, uid string) error {
	s := w.deps.Data.Souls
	for i := range p.bag.Inv {
		it := p.bag.Inv[i]
		if it.UID != uid {
			continue
		}
		slot := s.TypeOf(it.Base)
		if slot < 0 {
			return errNotSoul
		}
		old := p.souls.Soul[slot]
		if old != nil {
			p.bag.Inv[i] = *old // the bag slot is the same size, so it always fits
		} else {
			p.bag.Inv = append(p.bag.Inv[:i], p.bag.Inv[i+1:]...)
		}
		it.Bd = 1
		p.souls.Soul[slot] = &it
		return nil
	}
	return item.ErrNoItem
}

func (w *World) soulUnequip(p *Player, slot int) error {
	if slot < 0 || slot >= len(p.souls.Soul) {
		return errBadSlot
	}
	it := p.souls.Soul[slot]
	if it == nil {
		return errSlotEmpty
	}
	trial := p.bag.Clone()
	if _, lost := w.deps.Data.Items.Add(&trial, []item.Item{*it}, newUID); lost > 0 {
		return item.ErrBagFull
	}
	p.bag.Inv, p.souls.Soul[slot] = trial.Inv, nil
	return nil
}

// soulLevelUp raises a slot by n levels (1, 10 or "max" = as many as the essence pays for, at most n).
func (w *World) soulLevelUp(p *Player, slot, n int) error {
	s := w.deps.Data.Souls
	if slot < 0 || slot >= len(p.souls.Soul) {
		return errBadSlot
	}
	if n != 1 && n != 10 && n != nMax {
		return item.ErrBadAmount
	}
	lv := p.souls.Lv[slot]
	if lv >= s.MaxLevel {
		return errSoulMaxed
	}
	limit := s.MaxLevel
	if n > 0 {
		limit = n
	}
	up := s.Affordable(lv, p.bag.CountBase(s.Essence), limit)
	if up < 1 {
		return errNoEssence
	}
	if err := p.bag.TakeBase(s.Essence, s.CostBetween(lv, lv+up)); err != nil {
		return err
	}
	p.souls.Lv[slot] = lv + up
	return nil
}

// soulMerge turns five bag souls of one tier into one new soul, a tier up with some chance.
func (w *World) soulMerge(p *Player, uids []string) error {
	s := w.deps.Data.Souls
	seen := map[string]bool{}
	var picked []item.Item
	for _, uid := range uids {
		it, ok := p.bag.Peek(uid)
		if !ok {
			return item.ErrNoItem
		}
		if seen[uid] {
			return errSoulMerge0
		}
		seen[uid] = true
		picked = append(picked, it)
	}
	if why := s.CombineWhy(picked); why != "" {
		return errSoulMerge[why]
	}
	trial := p.bag.Clone()
	for _, it := range picked {
		if _, err := trial.Take(it.UID, 1); err != nil {
			return err
		}
	}
	made := s.Combine(w.deps.Rand, picked[0].St)
	added, lost := w.deps.Data.Items.Add(&trial, []item.Item{made}, newUID)
	if lost > 0 {
		return item.ErrBagFull
	}
	p.bag.Inv = trial.Inv
	w.send(p.conn, map[string]any{"t": "loot", "gold": 0, "items": added})
	return nil
}
