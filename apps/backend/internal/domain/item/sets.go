package item

import "strconv"

// Gear set bonuses (the client's R5) and Divine class sets (Dle, CBe).

// SetBonus is one tier of a set: percent multipliers and flat additions.
type SetBonus struct {
	Text string             `json:"text"`
	Pct  map[string]float64 `json:"pct"`
	Flat map[string]float64 `json:"flat"`
}

// SetDef is one entry of the client's Ls: Pieces is how many worn pieces unlock each bonus.
type SetDef struct {
	ID     string     `json:"id"`
	Name   string     `json:"name"`
	Job    string     `json:"job"` // Divine sets only
	Lvl    int        `json:"lvl"`
	Pieces []int      `json:"pieces"`
	Bonus  []SetBonus `json:"bonus"`
}

var defaultPieces = []int{2, 4, 6} // Ele

// SetOf is the client's Od: the set an item counts for.
func (r *Rules) SetOf(it Item) string {
	if it.Set != "" {
		return it.Set
	}
	if d := r.byID[it.Base]; d != nil && d.Unique != nil {
		return d.Unique.Set
	}
	return ""
}

// ActiveSetBonuses lists the unlocked bonuses of the worn sets in the order R5 applies them: sets in the
// order their first piece appears over the slots, each set's tiers in order.
func (r *Rules) ActiveSetBonuses(eq map[string]Item) []SetBonus {
	var order []string
	count := map[string]int{}
	for _, slot := range r.Slots {
		it, ok := eq[slot]
		if !ok {
			continue
		}
		if id := r.SetOf(it); r.SetDefs[id].ID != "" {
			if count[id] == 0 {
				order = append(order, id)
			}
			count[id]++
		}
	}
	var out []SetBonus
	for _, id := range order {
		def := r.SetDefs[id]
		pieces := def.Pieces
		if pieces == nil {
			pieces = defaultPieces
		}
		for i, b := range def.Bonus {
			if i < len(pieces) && count[id] >= pieces[i] {
				out = append(out, b)
			}
		}
	}
	return out
}

// divineSet mirrors the client's Dle: a Divine item's class set, of the highest Divine level at or below
// its item level. A class-less item hashes to one of the classes.
func (r *Rules) divineSet(d *Def, ilvl int, key string) string {
	job := d.Job
	if job == "" {
		pool := d.Jobs
		if pool == nil {
			pool = r.Classes
		}
		job = pool[nz(key)%uint32(len(pool))]
	}
	return DivineSetID(job, r.divineLevel(ilvl))
}

// DivineSetID is the client's xB.
func DivineSetID(job string, lvl int) string { return "dv_" + job + "_" + strconv.Itoa(lvl) }

// divineLevel is the client's $z: the highest Divine level at or below lvl, else the first.
func (r *Rules) divineLevel(lvl int) int {
	best := 0
	for _, l := range r.DivineLevels {
		if l <= lvl {
			best = l
		}
	}
	if best == 0 {
		return r.DivineLevels[0]
	}
	return best
}

// RollDivine mirrors the client's CBe: one Divine piece of the class's set for a raid of that level, in a
// random slot; false when the raid is below the first Divine level.
func (r *Rules) RollDivine(rng Rand, job string, raidLevel int) (Item, bool) {
	if len(r.DivineLevels) == 0 || raidLevel < r.DivineLevels[0] {
		return Item{}, false
	}
	lvl := r.divineLevel(raidLevel)
	slot := r.Slots[int(rng.Float64()*float64(len(r.Slots)))]
	var pool []*Def
	for _, d := range r.equip {
		if d.Slot == slot && d.usableBy(job) {
			pool = append(pool, d)
		}
	}
	if len(pool) == 0 {
		return Item{}, false
	}
	d := pool[int(rng.Float64()*float64(len(pool)))]
	it := r.Roll(rng, d.ID, lvl, r.Divine)
	it.Set = DivineSetID(job, lvl)
	return it, true
}
