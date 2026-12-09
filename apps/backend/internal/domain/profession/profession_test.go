package profession_test

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/data"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/profession"
)

func load(t *testing.T) (*profession.Rules, *item.Rules) {
	t.Helper()
	var g struct {
		Life  *profession.Rules `json:"life"`
		Items *item.Rules       `json:"items"`
	}
	if err := json.Unmarshal(data.GameJSON, &g); err != nil {
		t.Fatal(err)
	}
	if err := g.Life.Init(); err != nil {
		t.Fatal(err)
	}
	if err := g.Items.Init(); err != nil {
		t.Fatal(err)
	}
	return g.Life, g.Items
}

// The expected numbers below were computed by running the client's own functions (K$, __, T9, dDe, Z$,
// oDe, hDe) on the same inputs.

func TestXPToNext(t *testing.T) {
	for lv, want := range map[int]int{1: 40, 2: 113, 10: 1265, 49: 13720} {
		if got := profession.XPToNext(lv); got != want {
			t.Errorf("XPToNext(%d) = %d, want %d", lv, got, want)
		}
	}
}

func TestAddXP(t *testing.T) {
	for _, c := range []struct {
		name                   string
		lv, xp, gain, wLv, wXp int
	}{
		{"below the next level", 1, 0, 39, 1, 39},
		{"exactly one level", 1, 0, 40, 2, 0},
		{"carries the rest", 1, 30, 100, 2, 90},
		{"two levels at once", 1, 0, 40 + 113 + 5, 3, 5},
		{"capped", 50, 0, 9999, 50, 0},
		{"reaches the cap and stops", 49, 0, 1_000_000, 50, 1_000_000 - 13720},
	} {
		lv, xp := profession.AddXP(c.lv, c.xp, c.gain)
		if lv != c.wLv || xp != c.wXp {
			t.Errorf("%s: got %d/%d, want %d/%d", c.name, lv, xp, c.wLv, c.wXp)
		}
	}
}

func TestGatherRules(t *testing.T) {
	for tier, want := range map[int][3]int{1: {1, 2, 30}, 2: {5, 4, 60}, 5: {20, 10, 270}, 10: {45, 20, 1020}} {
		got := [3]int{profession.LevelFor(tier), profession.EnergyCost(tier), profession.GatherXP(tier)}
		if got != want {
			t.Errorf("tier %d: level/energy/xp = %v, want %v", tier, got, want)
		}
	}
	if profession.LevelFor(0) != 1 || profession.EnergyCost(0) != 2 {
		t.Error("tier 0 behaves as tier 1")
	}
	for lv, want := range map[int]int{1: 0, 14: 0, 15: 1, 44: 2, 45: 3, 50: 3} {
		if got := profession.ExtraOre(lv); got != want {
			t.Errorf("ExtraOre(%d) = %d, want %d", lv, got, want)
		}
	}
}

func TestEnergy(t *testing.T) {
	const day = 86_400_000
	for _, c := range []struct {
		name   string
		n      int
		day    int64
		now    int64
		expect int
	}{
		{"spent today", 12, 5, 5*day + 1, 12},
		{"spent yesterday", 12, 4, 5*day + 1, profession.EnergyMax},
		{"day boundary", 12, 5, 6 * day, profession.EnergyMax},
		{"last ms of the day", 0, 5, 6*day - 1, 0},
	} {
		if got := profession.EnergyLeft(c.n, c.day, c.now); got != c.expect {
			t.Errorf("%s: %d, want %d", c.name, got, c.expect)
		}
	}
}

func TestHaul(t *testing.T) {
	for _, c := range []struct {
		lv   int
		roll float64
		want int
	}{
		{1, 0, 1}, {10, 0.02, 4}, {10, 0.1, 2}, {10, 0.2, 1}, {50, 0.1, 4}, {50, 0.3, 3}, {50, 0.9, 2},
		{50, 0.99, 2}, {40, 0.99, 1},
	} {
		if got := profession.Haul(c.lv, c.roll); got != c.want {
			t.Errorf("Haul(%d, %v) = %d, want %d", c.lv, c.roll, got, c.want)
		}
	}
}

func TestForgeRates(t *testing.T) {
	for lv, want := range map[int][]float64{
		1: {35, 25, 20, 15, 5}, 2: {35, 25, 20, 15, 5}, 3: {34, 24, 19, 17, 6}, 10: {31, 21, 16, 23, 9},
		30: {21, 11, 6, 43, 19}, 50: {10.6, 1, 0, 60.6, 27.9},
	} {
		if got := profession.ForgeRates(lv); !reflect.DeepEqual(got, want) {
			t.Errorf("ForgeRates(%d) = %v, want %v", lv, got, want)
		}
	}
}

func TestWithProofs(t *testing.T) {
	for _, c := range []struct {
		name  string
		lv    int
		bonus float64
		want  []float64
	}{
		{"no bonus", 1, 0, []float64{35, 25, 20, 15, 5}},
		{"takes from normal first", 1, 3, []float64{26, 25, 23, 18, 8}},
		{"drains normal and rare, then renormalises", 1, 20, []float64{0, 0, 40, 35, 25}},
		{"high level", 50, 20, []float64{0, 0, 13.5, 54.3, 32.3}},
		{"mid level", 20, 20, []float64{0, 0, 26.3, 44.9, 28.8}},
	} {
		if got := profession.WithProofs(profession.ForgeRates(c.lv), c.bonus); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
	for proofs, want := range map[int]float64{0: 0, 9: 0, 10: 1, 95: 9, 200: 20, 500: 20, -10: 0} {
		if got := profession.ProofBonus(proofs); got != want {
			t.Errorf("ProofBonus(%d) = %v, want %v", proofs, got, want)
		}
	}
}

func TestPickRarity(t *testing.T) {
	for _, c := range []struct {
		lv    int
		roll  float64
		bonus float64
		want  int
	}{
		{1, 0.5, 0, 2}, {1, 0.34, 0, 0}, {1, 0.99, 0, 5}, {30, 0.5, 0, 4}, {50, 0.99, 0, 5}, {1, 0.4, 20, 4},
		{1, 0.01, 20, 3},
	} {
		if got := profession.PickRarity(c.lv, c.roll, c.bonus); got != c.want {
			t.Errorf("PickRarity(%d, %v, %v) = %d, want %d", c.lv, c.roll, c.bonus, got, c.want)
		}
	}
}

func TestSmithXP(t *testing.T) {
	for ilvl, want := range map[int][5]int{10: {50, 40, 60, 70, 80}, 20: {100, 80, 120, 140, 160},
		50: {750, 600, 900, 1050, 1200}, 200: {10000, 8000, 12000, 14000, 16000}} {
		var got [5]int
		for i, rar := range []int{2, 0, 3, 4, 5} {
			got[i] = profession.SmithXP(ilvl, rar)
		}
		if got != want {
			t.Errorf("SmithXP(%d) = %v, want %v", ilvl, got, want)
		}
	}
	if profession.Slots(0) != 1 || profession.Slots(2) != 2 || profession.Slots(5) != 5 {
		t.Error("slots follow max(1, rarity)")
	}
}

// seq replays a fixed list of rolls, as the client test did with its own.
func seq(vals ...float64) func() float64 {
	i := 0
	return func() float64 { v := vals[i%len(vals)]; i++; return v }
}

func TestPickStats(t *testing.T) {
	keys := []string{"maxHp", "maxRes", "atk", "matk", "def", "mdef", "crit", "critDmg", "lifesteal", "dodge", "healPower"}
	rolls := seq(0.1, 0.9, 0.3, 0.6, 0.7, 0.2, 0.8, 0.4, 0.55, 0.05)
	for _, c := range []struct {
		name  string
		req   []string
		slots int
		rng   func() float64
		stats []string
		kept  []bool
	}{
		{"one held, rest rolled", []string{"atk", "def", "crit"}, 3, rolls, []string{"atk", "matk", "lifesteal"}, []bool{true, false, false}},
		{"more slots than picks", []string{"atk", "def", "crit"}, 5, seq(0.1, 0.9, 0.3, 0.6, 0.7, 0.2, 0.8, 0.4, 0.55, 0.05),
			[]string{"atk", "matk", "lifesteal", "maxRes", "dodge"}, []bool{true, false, false, false, false}},
		{"a failed pick never rolls itself", []string{"atk"}, 1, seq(0.7), []string{"lifesteal"}, []bool{false}},
	} {
		stats, kept := profession.PickStats(keys, c.req, c.slots, c.rng)
		if !reflect.DeepEqual(stats, c.stats) || !reflect.DeepEqual(kept, c.kept) {
			t.Errorf("%s: %v %v, want %v %v", c.name, stats, kept, c.stats, c.kept)
		}
	}
}

func TestValidPicksAndForgeable(t *testing.T) {
	rules, items := load(t)
	for _, c := range []struct {
		name string
		req  []string
		ok   bool
	}{
		{"one", []string{"atk"}, true},
		{"five", []string{"atk", "def", "crit", "dodge", "maxHp"}, true},
		{"none", nil, false},
		{"six", []string{"atk", "def", "crit", "dodge", "maxHp", "mdef"}, false},
		{"duplicate", []string{"atk", "atk"}, false},
		{"unknown", []string{"luck"}, false},
	} {
		if got := profession.ValidPicks(items.StatKeys, c.req); got != c.ok {
			t.Errorf("%s: %v", c.name, got)
		}
	}
	if !profession.Forgeable(items, "longsword", "knight") || profession.Forgeable(items, "longsword", "mage") {
		t.Error("a class weapon is forgeable by its class only")
	}
	if profession.Forgeable(items, "rb_circlet", "knight") || profession.Forgeable(items, "hp_potion", "knight") ||
		profession.Forgeable(items, "nope", "knight") {
		t.Error("unique items, potions and unknown ids cannot be forged")
	}
	if rules.Step(10) == nil || rules.Step(15) != nil || len(rules.Forge) != 20 {
		t.Error("forge steps are every 10 levels, 20 of them")
	}
}

func TestAffixMatchesItemRoll(t *testing.T) {
	_, items := load(t)
	// a roll of 1 gives the top of the rarity's range: atk at ilvl 100 is 1+0.5*100, times the Mythic top.
	got := profession.Affix(items, "atk", 100, 5, func() float64 { return 1 })
	if want := (1 + 0.5*100) * items.AffRange[5][1]; got.Stat != "atk" || got.Val != float64(int(want+0.5)) {
		t.Errorf("affix = %+v, want atk %v", got, want)
	}
	// crit keeps one decimal: (1+0.08*50) * (0.5+(0.9-0.5)*0.5) = 5 * 0.7.
	if c := profession.Affix(items, "crit", 50, 0, func() float64 { return 0 }); c.Val != 3.5 {
		t.Errorf("crit = %v", c.Val)
	}
}

func TestMaterialTables(t *testing.T) {
	rules, items := load(t)
	for _, prof := range []string{"mining", "herbalism", "fishing"} {
		if len(rules.Mats[prof]) != 10 {
			t.Fatalf("%s has %d tiers", prof, len(rules.Mats[prof]))
		}
		for i, m := range rules.Mats[prof] {
			if rules.ProfOf(m) != prof || rules.TierOf(m) != i+1 || items.Def(m) == nil || rules.Mat(prof, i+1) != m {
				t.Errorf("%s tier %d: %s", prof, i+1, m)
			}
		}
	}
	if rules.Mat("mining", 0) != "" || rules.Mat("mining", 11) != "" || rules.ProfOf("hp_potion") != "" {
		t.Error("out of range tiers and non-materials have no profession")
	}
	cost := rules.CookCosts(3)
	if len(cost) != 2 || cost[0] != (profession.Mat{Base: "sunpetal", Qty: 5}) || cost[1] != (profession.Mat{Base: "moon_carp", Qty: 5}) {
		t.Errorf("cook cost = %v", cost)
	}
	step := rules.Step(30)
	if step == nil || step.Tier != 2 || step.Gold != 4500 || len(step.Mats) != 2 || step.Mats[0] != (profession.Mat{Base: "cobalt_ore", Qty: 22}) ||
		step.Mats[1] != (profession.Mat{Base: "iron_ore", Qty: 7}) {
		t.Errorf("forge step 30 = %+v", step)
	}
}

func TestDishAndBuffs(t *testing.T) {
	rules, items := load(t)
	for id, want := range map[string][2]any{"dish_steak_1": {"steak", 1}, "dish_drink_10": {"drink", 10}} {
		k, tier, ok := rules.Dish(id)
		if !ok || k != want[0] || tier != want[1] || items.Def(id) == nil {
			t.Errorf("Dish(%s) = %s %d %v", id, k, tier, ok)
		}
	}
	for _, id := range []string{"dish_steak_0", "dish_steak_11", "dish_cake_1", "dish_steak", "hp_potion", "xdish_steak_1"} {
		if _, _, ok := rules.Dish(id); ok {
			t.Errorf("%s is not a dish", id)
		}
	}
	food := map[string]profession.Eaten{"steak": {T: 3, Until: 100}, "drink": {T: 5, Until: 100}, "pie": {T: 1, Until: 50}, "soup": {T: 99, Until: 100}}
	got := rules.Buffs(food, 50)
	want := []profession.Buff{{Stat: "moveMul", V: 20, Mul: true}, {Stat: "atk", V: 170}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("buffs = %v, want %v (an expired dish and a bad tier give nothing)", got, want)
	}
	if len(rules.Buffs(food, 100)) != 0 {
		t.Error("a dish ends at its until")
	}
}

func TestWorkshopMakes(t *testing.T) {
	rules, _ := load(t)
	stock := map[string]int{"gear_scrap": 250, "gear_tool": 25, "gear_tech": 3, "arm_shard": 100, "arm_core": 1000}
	have := func(b string) int { return stock[b] }
	for name, want := range map[string]int{"tool": 2, "tech": 2, "arm_core": 10, "arm_relic": 1} {
		if got := rules.Recipes[name].WorkshopMakes(have); got != want {
			t.Errorf("%s makes %d, want %d", name, got, want)
		}
	}
	stock["gear_scrap"] = 100000
	if got := rules.Recipes["tool"].WorkshopMakes(have); got != 99 {
		t.Errorf("at most 99 at a time, got %d", got)
	}
}

func TestZoneTier(t *testing.T) {
	for _, c := range []struct{ lv, want int }{{-5, 1}, {0, 1}, {1, 1}, {19, 1}, {20, 2}, {39, 2}, {40, 3}, {180, 10}, {200, 10}, {999, 10}} {
		if got := profession.ZoneTier(c.lv); got != c.want {
			t.Errorf("profession.ZoneTier(%d) = %d, want %d", c.lv, got, c.want)
		}
	}
}
