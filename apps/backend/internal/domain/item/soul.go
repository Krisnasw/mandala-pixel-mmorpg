package item

import "math"

// SoulRules is the client's soul module (SOUL_* constants, exported by tools/extract-data.mjs): five soul
// types, three tiers, a slot level per type, and the rules to roll, level, combine and total them.
type SoulRules struct {
	Types     []string                      `json:"types"`     // di: one slot per type, in this order
	Tiers     int                           `json:"tiers"`     // Tp
	MaxLevel  int                           `json:"maxLevel"`  // Yu
	Essence   string                        `json:"essence"`   // Qh: the material that levels a slot
	Stats     []string                      `json:"stats"`     // Wb: the rollable sub-stats
	Caps      map[string]float64            `json:"caps"`      // h_: a sub-stat total stops here
	Main      map[string]map[string]float64 `json:"main"`      // f9: stat per slot level, by type
	Roll      map[string][][2]float64       `json:"roll"`      // g$: [min, max] per tier, by sub-stat
	CombineN  int                           `json:"combineN"`  // p_
	CombineUp float64                       `json:"combineUp"` // w9: chance of the next tier
	Dismantle []int                         `json:"dismantle"` // Gde: essence per tier
	SetMin    int                           `json:"setMin"`    // b9
	SetStep   int                           `json:"setStep"`   // k9
}

// TypeOf is the slot index of a soul base id ("soul_might" -> 0), or -1 (the client's Xu and f$).
func (s *SoulRules) TypeOf(base string) int {
	for i, t := range s.Types {
		if base == "soul_"+t {
			return i
		}
	}
	return -1
}

// LevelCost is the essence for the next level of a slot at level lv (f_).
func (s *SoulRules) LevelCost(lv int) int {
	if lv >= s.MaxLevel {
		return 0
	}
	return 2 * ((max(1, lv) + 9) / 10)
}

// Affordable is how many levels from lv the essence pays for, at most limit (p9).
func (s *SoulRules) Affordable(lv, have, limit int) int {
	n := 0
	for l := lv; l < s.MaxLevel && n < limit; l++ {
		c := s.LevelCost(l)
		if c > have {
			break
		}
		have -= c
		n++
	}
	return n
}

// CostBetween is the essence from level lo up to hi (POe).
func (s *SoulRules) CostBetween(lo, hi int) int {
	t := 0
	for l := max(1, lo); l < min(s.MaxLevel, hi); l++ {
		t += s.LevelCost(l)
	}
	return t
}

// EssenceYield is what dismantling a soul gives (z2).
func (s *SoulRules) EssenceYield(it Item) int {
	return s.Dismantle[max(1, min(s.Tiers, it.St))-1]
}

// RiftTier is the tier of the soul an Endless Rift floor drops (Q5).
func (s *SoulRules) RiftTier(floor int) int {
	switch {
	case floor >= 140:
		return 3
	case floor >= 70:
		return 2
	}
	return 1
}

// share is how much of its rolled sub-stats a slot level gives (c9): half at level 1, all at the top.
func (s *SoulRules) share(lv int) float64 {
	return 0.5 + 0.5*float64(max(1, min(s.MaxLevel, lv))-1)/float64(s.MaxLevel-1)
}

// NewSoul rolls a soul of a tier (h9): the type when typ is "", then distinct sub-stats and their values,
// consuming the source in the client's order.
func (s *SoulRules) NewSoul(rng Rand, tier int, typ string) Item {
	n := max(1, min(s.Tiers, tier))
	if typ == "" {
		typ = s.Types[int(math.Floor(rng.Float64()*float64(len(s.Types))))]
	}
	ss := []Affix{}
	for len(ss) < n {
		st := s.Stats[int(math.Floor(rng.Float64()*float64(len(s.Stats))))]
		dup := false
		for _, a := range ss {
			dup = dup || a.Stat == st
		}
		if dup {
			continue
		}
		r := s.Roll[st][n-1]
		ss = append(ss, Affix{st, jsRound((r[0]+rng.Float64()*(r[1]-r[0]))*10) / 10})
	}
	return Item{Base: "soul_" + typ, Rar: n + 1, Ilvl: 1, Aff: []Affix{}, Qty: 1, St: n, Ss: ss, Bd: 1}
}

// Combine is the result of merging CombineN souls of a tier (GOe): the same tier, or one more at CombineUp.
func (s *SoulRules) Combine(rng Rand, tier int) Item {
	t := max(1, min(s.Tiers, tier))
	if t < s.Tiers && rng.Float64() < s.CombineUp {
		t++
	}
	return s.NewSoul(rng, t, "")
}

// CombineWhy is "" when the souls can be merged, else why not (w$): "count", "kind" or "tier".
func (s *SoulRules) CombineWhy(its []Item) string {
	if len(its) != s.CombineN {
		return "count"
	}
	for _, it := range its {
		if s.TypeOf(it.Base) < 0 {
			return "kind"
		}
	}
	for _, it := range its {
		if max(1, it.St) != max(1, its[0].St) {
			return "tier"
		}
	}
	return ""
}

// MainStats is what a slot level adds on its own (b$): the type's stats times the level. Rage classes
// have no mana, so withRes is false for them.
func (s *SoulRules) MainStats(typ string, lv int, withRes bool) map[string]float64 {
	out := map[string]float64{}
	for k, v := range s.Main[typ] {
		if k != "maxRes" || withRes {
			out[k] = v * float64(max(1, min(s.MaxLevel, lv)))
		}
	}
	return out
}

// Totals is the sub-stats of the equipped souls (zb): each rolled value scaled by the slot's level, summed
// per stat and capped, plus accuracy and crit resist from the main stats.
func (s *SoulRules) Totals(souls []*Item, lv []int) map[string]float64 {
	raw := map[string]float64{}
	out := map[string]float64{"acc": 0, "critRes": 0}
	for i, it := range souls {
		if it == nil {
			continue
		}
		for _, a := range it.Ss {
			raw[a.Stat] += jsRound(a.Val*s.share(lv[i])*100) / 100
		}
		m := s.MainStats(s.Types[i], lv[i], true)
		out["acc"] += m["acc"]
		out["critRes"] += m["critRes"]
	}
	for _, st := range s.Stats {
		out[st] = jsRound(math.Min(s.Caps[st], raw[st])*100) / 100
	}
	return out
}
