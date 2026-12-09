package item_test

import (
	"testing"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
)

type constRng float64

func (c constRng) Float64() float64 { return float64(c) }

func TestArmTables(t *testing.T) {
	for _, c := range []struct {
		lv       int
		chance   float64
		fallback int
		boost    float64
		cost     item.ArmCost
	}{
		{0, 100, -1, 0, item.ArmCost{Gold: 10000, Mat: "arm_shard", Qty: 1}},
		{5, 100, 4, 5, item.ArmCost{Gold: 60000, Mat: "arm_shard", Qty: 3}},
		{6, 90, 6, 6, item.ArmCost{Gold: 70000, Mat: "arm_core", Qty: 1}},
		{7, 80, 6, 7.5, item.ArmCost{Gold: 80000, Mat: "arm_core", Qty: 1}},
		{12, 30, 12, 16.5, item.ArmCost{Gold: 200000, Mat: "arm_relic", Qty: 1}},
		{19, 5, 18, 38, item.ArmCost{Gold: 1_000_000, Mat: "arm_relic", Qty: 3}},
		{20, 0, 19, 43, item.ArmCost{Gold: 1_000_000, Mat: "arm_relic", Qty: 3}},
	} {
		if got := item.ArmChance(c.lv); got != c.chance {
			t.Errorf("chance(%d) = %v, want %v", c.lv, got, c.chance)
		}
		if c.lv < item.ArmMax {
			if got := item.ArmCostFor(c.lv); got != c.cost && c.lv != 20 {
				t.Errorf("cost(%d) = %+v, want %+v", c.lv, got, c.cost)
			}
		}
		if got := item.ArmBoost(c.lv); got != c.boost {
			t.Errorf("boost(%d) = %v, want %v", c.lv, got, c.boost)
		}
		if c.lv > 0 && c.lv < 20 && item.ArmFallback(c.lv) != max(c.fallback, 0) {
			t.Errorf("fallback(%d) = %d, want %d", c.lv, item.ArmFallback(c.lv), c.fallback)
		}
	}
}

func TestArmSetTiers(t *testing.T) {
	arm := map[string]int{"weapon": 10, "offhand": 10, "armor": 10, "helmet": 10, "gloves": 10, "legs": 9}
	if item.ArmMainPct(arm) != 8 {
		t.Fatalf("the weakest slot decides: +9 is tier 1 (8%%), got %v", item.ArmMainPct(arm))
	}
	arm["legs"] = 10
	if item.ArmMainPct(arm) != 17 {
		t.Fatal("all +10 is tier 2")
	}
	if item.ArmAccessory(map[string]int{"amulet": 20, "ring": 20}).Atk != 0 {
		t.Fatal("a missing accessory slot counts as +0")
	}
	if a := item.ArmAccessory(map[string]int{"amulet": 20, "ring": 20, "back": 15}); a.Atk != 200 || a.MaxHp != 400 {
		t.Fatalf("tier 3: %+v", a)
	}
}

func TestArmDropsByDifficulty(t *testing.T) {
	count := func(items []item.Item, base string) int {
		n := 0
		for _, it := range items {
			if it.Base == base {
				n += it.Qty
			}
		}
		return n
	}
	if len(item.ArmDrops(constRng(0), "normal", 99))+len(item.ArmDrops(constRng(0), "hard", 99)) != 0 {
		t.Fatal("only Nightmare and Armageddon bosses drop materials")
	}
	nm := item.ArmDrops(constRng(0), "nightmare", 32)
	if count(nm, "arm_shard") != 2 || count(nm, "arm_core") != 1 || count(nm, "arm_relic") != 1 {
		t.Fatalf("nightmare, lucky, level 32: %+v", nm)
	}
	if nm = item.ArmDrops(constRng(0), "nightmare", 23); count(nm, "arm_core")+count(nm, "arm_relic") != 0 {
		t.Fatalf("cores need dungeon level 24: %+v", nm)
	}
	if got := item.ArmDrops(constRng(0.99), "nightmare", 40); len(got) != 0 {
		t.Fatalf("nightmare, unlucky: %+v", got)
	}
	ag := item.ArmDrops(constRng(0.99), "armageddon", 40)
	if len(ag) != 1 || ag[0].Base != "arm_shard" || ag[0].Qty != 2 {
		t.Fatalf("armageddon always drops shards: %+v", ag)
	}
	if got := item.WorldBossArm(constRng(0), 29); len(got) != 0 {
		t.Fatalf("world bosses below level 30 drop none: %+v", got)
	}
	if got := item.WorldBossArm(constRng(0), 100); count(got, "arm_shard") != 2 || count(got, "arm_core") != 1 || count(got, "arm_relic") != 1 {
		t.Fatalf("world boss level 100: %+v", got)
	}
}

func TestSetBonusesFollowPieceCount(t *testing.T) {
	r := rules(t)
	wear := func(ids ...string) map[string]item.Item {
		eq := map[string]item.Item{}
		for _, id := range ids {
			eq[r.Def(id).Slot] = item.Item{Base: id, Aff: []item.Affix{}, Qty: 1}
		}
		return eq
	}
	for n, want := range map[int]int{1: 0, 2: 1, 3: 1, 4: 2} {
		ids := []string{"rb_circlet", "rb_amulet", "rb_ring", "rb_cloak"}[:n]
		if got := len(r.ActiveSetBonuses(wear(ids...))); got != want {
			t.Errorf("%d runebound pieces unlock %d bonuses, got %d", n, want, got)
		}
	}
	if got := len(r.ActiveSetBonuses(wear("rb_circlet", "longsword"))); got != 0 {
		t.Fatalf("other items do not count: %d", got)
	}
}

func TestDivineItemsTakeAClassSet(t *testing.T) {
	r := rules(t)
	it := r.Assemble("longsword", r.Divine, 100, nil)
	if it.Set != "dv_knight_100" {
		t.Fatalf("a Divine knight weapon at item level 100: %q", it.Set)
	}
	if got := r.Assemble("longsword", r.Divine, 59, nil).Set; got != "dv_knight_60" {
		t.Fatalf("below the first Divine level: %q", got)
	}
	if _, ok := r.RollDivine(constRng(0.5), "mage", 59); ok {
		t.Fatal("raids below level 60 give no Divine item")
	}
	d, ok := r.RollDivine(constRng(0.5), "mage", 130)
	if !ok || d.Rar != r.Divine || d.Set != "dv_mage_120" || d.Ilvl != 120 || len(d.Aff) != r.AffCount[r.Divine] {
		t.Fatalf("a Divine mage piece for a level 130 raid: %+v", d)
	}
	// the set's pieces unlock at 3, 6 and 9
	def := r.SetDefs["dv_mage_120"]
	if len(def.Pieces) != 3 || def.Pieces[0] != 3 || def.Pieces[2] != 9 || len(def.Bonus) != 3 {
		t.Fatalf("divine set: %+v", def)
	}
}
