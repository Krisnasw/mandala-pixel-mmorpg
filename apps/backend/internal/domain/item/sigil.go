package item

import "encoding/json"

// Sigils: six shaped slots, three symbols, six tiers (the client's SIGIL_* tables and Jde/ax/P9/ex).

const (
	SigilLevel = 50   // SIGIL_LEVEL: the level sigils unlock
	SigilDrop  = 0.35 // SIGIL_DROP: chance of a sigil from an Armageddon dungeon boss, per player
)

var (
	SigilShapes  = []string{"circle", "triangle", "square", "diamond", "star", "crescent"}                 // SIGIL_SHAPES
	SigilSymbols = []string{"dark_moon", "bright_ember", "fallen_angel"}                                   // SIGIL_SYMBOLS
	SigilCosts   = []int{50, 100, 500, 1000, 1500, 2000}                                                   // Proof of Mightiest per tier (the client's $2)
	SigilTiers   = []SigilTier{{50, 1, 1}, {80, 1, 2}, {110, 2, 2}, {140, 2, 3}, {170, 3, 3}, {200, 3, 4}} // SIGIL_TIERS
)

// SigilTier is what a tier needs and gives: its level, skill slots per sigil and the top boost of each.
type SigilTier struct{ Level, Slots, Max int }

// sigilSets is SIGIL_SETS: per symbol, the bonus at 2, 4 and 6 sigils (percent; atkTime lowers the interval).
var sigilSets = map[string][3]map[string]float64{
	"bright_ember": {{"dmg": 9, "critDmg": 10}, {"dmg": 12, "critDmg": 15}, {"dmg": 15, "critDmg": 20}},
	"fallen_angel": {{"maxHp": 10, "mdef": 5, "def": 5}, {"maxHp": 15, "mdef": 10, "def": 10}, {"maxHp": 20, "mdef": 15, "def": 15}},
	"dark_moon":    {{"atkTime": 5, "crit": 5, "lifesteal": 0.5}, {"atkTime": 7, "crit": 10, "lifesteal": 1}, {"atkTime": 10, "crit": 15, "lifesteal": 1.5}},
}

// SigilSkill is one skill a sigil raises, sent as [id, n].
type SigilSkill struct {
	ID string
	N  int
}

func (s SigilSkill) MarshalJSON() ([]byte, error) { return json.Marshal([2]any{s.ID, s.N}) }

func (s *SigilSkill) UnmarshalJSON(b []byte) error {
	var v [2]json.RawMessage
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	if err := json.Unmarshal(v[0], &s.ID); err != nil {
		return err
	}
	return json.Unmarshal(v[1], &s.N)
}

// SigilBase is the catalog id of a symbol and shape (indexes into SigilSymbols and SigilShapes).
func SigilBase(sym, shape int) string {
	return "sigil_" + SigilSymbols[sym] + "_" + SigilShapes[shape]
}

// SigilOf reads a catalog id back (the client's ew).
func SigilOf(base string) (sym, shape int, ok bool) {
	for sym = range SigilSymbols {
		for shape = range SigilShapes {
			if base == SigilBase(sym, shape) {
				return sym, shape, true
			}
		}
	}
	return 0, 0, false
}

// SigilTierFor is the tier a boss of that level drops (the client's w_); 0 below the first tier.
func SigilTierFor(level int) int {
	t := 0
	for i, s := range SigilTiers {
		if level >= s.Level {
			t = i + 1
		}
	}
	return t
}

// RollSigil mirrors the client's Jde: a negative sym or shape is random; each slot of the tier gets a
// distinct skill from ids and a boost of 1..max.
func RollSigil(rnd Rand, ids []string, tier, sym, shape int) Item {
	if sym < 0 {
		sym = int(rnd.Float64() * float64(len(SigilSymbols)))
	}
	if shape < 0 {
		shape = int(rnd.Float64() * float64(len(SigilShapes)))
	}
	t := SigilTiers[tier-1]
	var sks []SigilSkill
	for len(sks) < min(t.Slots, len(ids)) {
		id := ids[int(rnd.Float64()*float64(len(ids)))]
		dup := false
		for _, s := range sks {
			dup = dup || s.ID == id
		}
		if !dup {
			sks = append(sks, SigilSkill{id, 1 + int(rnd.Float64()*float64(t.Max))})
		}
	}
	return Item{Base: SigilBase(sym, shape), Ilvl: 1, Aff: []Affix{}, Qty: 1, St: tier, Sks: sks}
}

// SigilSet is one symbol's progress over the worn sigils: how many, the set tier it reaches (0..3) and the
// lowest sigil tier among them.
type SigilSet struct{ Sym, N, Tier, St int }

// SigilSets mirrors the client's ax: only symbols with at least one sigil worn, for a character at level.
func SigilSets(worn []*Item, level int) []SigilSet {
	if level < SigilLevel {
		return nil
	}
	n := make([]int, len(SigilSymbols))
	low := make([]int, len(SigilSymbols))
	for i := range low {
		low[i] = len(SigilTiers)
	}
	for _, it := range worn {
		if it == nil {
			continue
		}
		if sym, _, ok := SigilOf(it.Base); ok {
			n[sym]++
			low[sym] = min(low[sym], max(1, it.St)) // the client's Q3: no tier means 1
		}
	}
	var out []SigilSet
	for sym, c := range n {
		if c > 0 {
			out = append(out, SigilSet{Sym: sym, N: c, Tier: min(3, c/2), St: low[sym]})
		}
	}
	return out
}

// SigilBonus mirrors the client's P9: the set bonus at a set tier (1..3), raised by the sigils' tier.
func SigilBonus(sym, tier, st int) map[string]float64 {
	out := map[string]float64{}
	for k, v := range sigilSets[SigilSymbols[sym]][tier-1] {
		if k == "lifesteal" {
			out[k] = jsRound((v+0.1*float64(max(0, st-1)))*100) / 100
		} else {
			out[k] = v + float64(max(0, st-1))
		}
	}
	return out
}

// SigilExtra mirrors the client's ex: the ranks worn sigils add to learned skills of the class.
func SigilExtra(worn []*Item, level int, job string, learned map[string]int, jobOf func(string) string) map[string]int {
	if level < SigilLevel {
		return nil
	}
	out := map[string]int{}
	for _, it := range worn {
		if it == nil {
			continue
		}
		for _, s := range it.Sks {
			if jobOf(s.ID) == job && learned[s.ID] > 0 {
				out[s.ID] += s.N
			}
		}
	}
	return out
}
