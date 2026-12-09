package item

import "math"

// Armaments: a per-slot enhancement (0..ArmMax) that multiplies the slot's base stats once the character
// is level ArmMinLevel, plus set bonuses for the main and accessory slots. Ported from the client's
// Zh, b_, A$, N$, E$, N9, X3, x_, P$ and the drop tables C$ and B$.
const (
	ArmMinLevel = 30 // Zh (ARMAMENT_LEVEL)
	ArmMax      = 20 // b_

	WorldBossArmLevel = 30 // E9 (WORLD_BOSS_ARM_LEVEL)
)

var (
	armMain = []string{"weapon", "offhand", "armor", "helmet", "gloves", "legs"} // T$
	armAcc  = []string{"amulet", "ring", "back"}                                 // S$
	armPct  = []float64{8, 17, 30, 50}                                           // _$: main set % on every slot
)

// ArmSet is one tier of an armament set (Y3): reached when every slot of the group is at +At.
type ArmSet struct{ At, Atk, Matk, Def, MaxHp, Mana float64 }

var armSets = []ArmSet{
	{5, 50, 50, 20, 100, 50}, {10, 100, 100, 40, 200, 100}, {15, 200, 200, 60, 400, 200}, {20, 400, 400, 100, 1000, 500},
}

func armTier(arm map[string]int, slots []string) int {
	low := math.MaxInt
	for _, s := range slots {
		low = min(low, arm[s])
	}
	tier := 0
	for i, t := range armSets {
		if float64(low) >= t.At {
			tier = i + 1
		}
	}
	return tier
}

// ArmMainPct is the main set's percent boost (A9).
func ArmMainPct(arm map[string]int) float64 {
	if t := armTier(arm, armMain); t > 0 {
		return armPct[t-1]
	}
	return 0
}

// ArmAccessory is the accessory set's flat bonus (qde over _9); the zero value when no tier is reached.
func ArmAccessory(arm map[string]int) ArmSet {
	if t := armTier(arm, armAcc); t > 0 {
		return armSets[t-1]
	}
	return ArmSet{}
}

// ArmChance is the percent chance that enhancing from +e works (A$).
func ArmChance(e int) float64 {
	if e < 6 {
		return 100
	}
	return map[int]float64{6: 90, 7: 80, 8: 70, 9: 60, 10: 50, 11: 40, 12: 30, 13: 20, 14: 10, 15: 9, 16: 8, 17: 7, 18: 6, 19: 5}[e]
}

// ArmFallback is the level a failed enhancement from +e lands on (N$): one down, but never below the last
// milestone passed.
func ArmFallback(e int) int {
	floor := 0
	for _, m := range []int{6, 9, 12, 15, 18, 20} {
		if m <= e {
			floor = m
		}
	}
	return max(floor, e-1)
}

// armStep is the percent boost of reaching +n on its own (N9).
func armStep(n int) float64 {
	switch {
	case n <= 6:
		return 1
	case n <= 9:
		return 1.5
	case n <= 12:
		return 2
	case n <= 15:
		return 2.5
	case n <= 18:
		return 3
	}
	return 5
}

// ArmBoost is the total percent boost of a slot at +e (X3).
func ArmBoost(e int) float64 {
	a := 0.0
	for i := 1; i <= min(ArmMax, e); i++ {
		a += armStep(i)
	}
	return math.Round(a*10) / 10
}

// ArmCost is what enhancing from +e costs (E$).
type ArmCost struct {
	Gold int64
	Mat  string
	Qty  int
}

func ArmCostFor(e int) ArmCost {
	a := e + 1
	var g float64
	if a <= 12 {
		g = float64(10000 * a)
	} else {
		g = jsRound((200000+float64(a-13)*800000/7)/1000) * 1000
	}
	switch {
	case e < 6:
		return ArmCost{int64(g), "arm_shard", 1 + e/2}
	case e < 12:
		return ArmCost{int64(g), "arm_core", 1 + (e-6)/2}
	}
	return ArmCost{int64(g), "arm_relic", 1 + (e-12)/3}
}

// ArmMultipliers are the per-slot base-stat multipliers (x_), only for slots that differ from 1; the
// caller checks the level.
func (r *Rules) ArmMultipliers(arm map[string]int) map[string]float64 {
	out := map[string]float64{}
	n := 1 + ArmMainPct(arm)/100
	for _, s := range r.Slots {
		if m := (1 + ArmBoost(arm[s])/100) * n; m != 1 {
			out[s] = m
		}
	}
	return out
}

// ArmDrops is what a Nightmare or Armageddon dungeon boss drops besides loot (C$); level is the
// dungeon's level.
func ArmDrops(rng Rand, diff string, level int) []Item {
	var out []Item
	add := func(base string, n int) { out = append(out, plain(base, n)) }
	chance := func(p float64) bool { return rng.Float64() < p }
	bonus := func(p float64) int {
		if chance(p) {
			return 1
		}
		return 0
	}
	switch diff {
	case "nightmare":
		if chance(0.6) {
			add("arm_shard", 1+bonus(0.4))
		}
		if level >= 24 && chance(0.22) {
			add("arm_core", 1)
		}
		if level >= 32 && chance(0.07) {
			add("arm_relic", 1)
		}
	case "armageddon":
		add("arm_shard", 2+bonus(0.5))
		if level >= 16 && chance(0.45) {
			add("arm_core", 1+bonus(0.3))
		}
		if level >= 24 && chance(0.15) {
			add("arm_relic", 1)
		}
	}
	return out
}

// WorldBossArm is what a world boss of level lv drops besides loot (B$).
func WorldBossArm(rng Rand, lv int) []Item {
	var out []Item
	if lv < WorldBossArmLevel {
		return out
	}
	if rng.Float64() < 0.7 {
		n := 1
		if rng.Float64() < 0.4 {
			n = 2
		}
		out = append(out, plain("arm_shard", n))
	}
	if lv >= 60 && rng.Float64() < 0.25 {
		out = append(out, plain("arm_core", 1))
	}
	if lv >= 100 && rng.Float64() < 0.08 {
		out = append(out, plain("arm_relic", 1))
	}
	return out
}
