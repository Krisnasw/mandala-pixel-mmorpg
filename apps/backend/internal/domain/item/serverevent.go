package item

import "strconv"

// Server Event rules (the client's Privilege, Level Empowerment, Activity Fiesta and Sigil tabs): the weekly
// track, its rewards and the gear of the level milestones. Pure: the world keeps the state and the clock.

const (
	SEDays         = 7    // Bc: days of the Privilege track
	SEPremiumCost  = 3000 // O9: activity points that unlock Premium for a week
	SEFiestaPer    = 2000 // Qu.per: activity points earned in a week per claim
	SEFiestaScroll = 2    // Qu.scrolls: Blessing scrolls per claim
	SEFiestaWeekly = 3    // Qu.weekly: claims a week
	SESigilLevel   = 50   // S_
	seKillsPerHour = 600  // _me.killsPerHour
)

var (
	SELevels      = []int{10, 20, 30, 40, 50, 60, 70, 80, 90, 100} // I9
	SESigilLevels = []int{50, 60, 70, 80, 90, 100}                 // L9
	SERarities    = []int{4, 3, 2, 2}                              // rce: Legendary, Epic, Rare, Rare
	seKindPairs   = [][2]string{{"gold", "stone"}, {"gold", "arm"}, {"gold", "food"}, {"stone", "arm"}, {"stone", "food"}, {"arm", "food"}}
)

// SEWeek is the week a day (days since the epoch) belongs to (Ec); weeks start on Monday 00:00 UTC.
func SEWeek(day int64) int64 { return (day + 3) / 7 }

// SEDayOf is the day of the track (1..7) that a day is (H$).
func SEDayOf(day int64) int { return int(day - (SEWeek(day)*7 - 3) + 1) }

// seHash is the client's aDe: the same player, week, day and row always draw the same kinds.
func seHash(vals ...int64) uint32 {
	a := uint32(2166136261)
	for _, t := range vals {
		a = (a ^ uint32(t)) * 16777619
		a ^= a >> 15
	}
	a = (a ^ a>>13) * 1540483477
	return a ^ a>>16
}

// SEReward is what one row of one day gives: the kinds drawn, gold, and the items merged by base.
type SEReward struct {
	Kinds []string
	Gold  int64
	Items []Item
}

func seStack(base string, qty int) Item {
	return Item{Base: base, Ilvl: 1, Aff: []Affix{}, Qty: qty, Bd: 1} // account-bound, like every Server Event reward
}

// seDish is the food of a class (JOe): soup for casters (their weapon has matk), steak otherwise.
func (r *Rules) seDish(job string, wslot int) string {
	for _, d := range r.List {
		if d.Kind == "equip" && d.Slot == "weapon" && d.Job == job && d.WSlot != nil && *d.WSlot == wslot {
			if _, ok := d.Stats["matk"]; ok {
				return "soup"
			}
			break
		}
	}
	return "steak"
}

func (r *Rules) seGold(level int) int64 { // Zde
	t := r.LootTables["normal"]
	return int64(jsRound(seKillsPerHour * (t.Gold[0] + t.Gold[1]) / 2 * r.GoldMul * float64(max(1, level))))
}

// SEPrivilege mirrors the client's nce: the reward of a day's Regular (prem false) or Premium row.
func (r *Rules) SEPrivilege(charID, week int64, day, level int, prem bool, job string, wslot int) SEReward {
	big, row := day >= SEDays, 1
	if prem {
		row = 2
	}
	kinds := []string{"gold", "stone", "arm", "food"}
	if !big {
		p := seKindPairs[int(seHash(charID, week, int64(day), int64(row))%uint32(len(seKindPairs)))]
		kinds = p[:]
	}
	tier := min(10, 1+max(0, level)/20)
	stones := 3 + max(0, level)/25
	out := SEReward{Kinds: kinds}
	add := func(base string, qty int) {
		for i := range out.Items {
			if out.Items[i].Base == base {
				out.Items[i].Qty += qty
				return
			}
		}
		out.Items = append(out.Items, seStack(base, qty))
	}
	for _, k := range kinds {
		switch k {
		case "gold":
			if big {
				out.Gold += 4 * r.seGold(level)
			} else {
				out.Gold += 2 * r.seGold(level) * int64(row)
			}
		case "stone":
			n := stones * row
			if big {
				n *= 2
			}
			add("upgrade_stone", n)
		case "arm":
			switch {
			case level < 30:
				add("upgrade_stone", stones*row)
			case big && prem:
				if level < 100 {
					add("arm_shard", 3)
				} else {
					add("arm_relic", 1)
				}
			case level < 60:
				add("arm_shard", row)
			case level < 100 && prem:
				add("arm_core", 1)
			case level < 100:
				add("arm_shard", 2)
			default:
				add("arm_core", row)
			}
		case "food":
			dish := "dish_" + r.seDish(job, wslot) + "_" + itoa(tier)
			if big && prem {
				add(dish, 3)
				add("dish_pie_"+itoa(tier), 2)
			} else {
				add(dish, 2*row)
			}
		}
	}
	return out
}

// SEGear is the bundle of a Level Empowerment milestone: one piece per rarity in SERarities, each for a
// random slot, for the class and of item level ilvl.
func (r *Rules) SEGear(rng Rand, job string, ilvl int) []Item {
	bySlot := map[string][]*Def{}
	for _, d := range r.equip {
		if d.usableBy(job) {
			bySlot[d.Slot] = append(bySlot[d.Slot], d)
		}
	}
	var slots []string
	for _, s := range r.Slots {
		if len(bySlot[s]) > 0 {
			slots = append(slots, s)
		}
	}
	if len(slots) == 0 {
		return nil
	}
	var out []Item
	for _, rar := range SERarities {
		pool := bySlot[slots[int(rng.Float64()*float64(len(slots)))]]
		it := r.Roll(rng, pool[int(rng.Float64()*float64(len(pool)))].ID, ilvl, rar)
		it.Bd = 1
		out = append(out, it)
	}
	return out
}

func itoa(n int) string { return strconv.Itoa(n) }
