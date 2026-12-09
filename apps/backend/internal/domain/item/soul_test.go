package item_test

import (
	"encoding/json"
	"testing"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/data"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
)

type seq struct {
	v []float64
	i int
}

func (s *seq) Float64() float64 { x := s.v[s.i%len(s.v)]; s.i++; return x }

func soulRules(t *testing.T) *item.SoulRules {
	t.Helper()
	var g struct {
		Souls *item.SoulRules `json:"souls"`
	}
	if err := json.Unmarshal(data.GameJSON, &g); err != nil || g.Souls == nil {
		t.Fatal("souls missing from game.json", err)
	}
	return g.Souls
}

func TestSoulLevelCosts(t *testing.T) {
	s := soulRules(t)
	for _, c := range []struct{ lv, cost int }{{1, 2}, {10, 2}, {11, 4}, {199, 40}, {200, 0}} {
		if got := s.LevelCost(c.lv); got != c.cost {
			t.Errorf("cost at %d = %d, want %d", c.lv, got, c.cost)
		}
	}
	if got := s.CostBetween(1, 12); got != 10*2+4 {
		t.Errorf("1..12 = %d", got)
	}
	if n := s.Affordable(1, 5, 10); n != 2 {
		t.Errorf("5 essence from 1 pays %d levels, want 2", n)
	}
	if n := s.Affordable(1, 1000, 3); n != 3 {
		t.Errorf("limit: %d", n)
	}
	if n := s.Affordable(200, 1000, 10); n != 0 {
		t.Errorf("maxed slot: %d", n)
	}
}

func TestSoulRollAndCombine(t *testing.T) {
	s := soulRules(t)
	// type 0.0 -> might; stat 0.0 (pen) rolling 0.5 of [2,4]; stat 0.0 again is a duplicate and skipped;
	// stat 0.12 (mpen) rolling 0.5 of [2,4]
	got := s.NewSoul(&seq{v: []float64{0, 0, 0.5, 0, 0.12, 0.5}}, 2, "")
	if got.Base != "soul_might" || got.St != 2 || got.Rar != 3 || got.Bd != 1 || len(got.Ss) != 2 ||
		got.Ss[0].Stat != "pen" || got.Ss[0].Val != 3 || got.Ss[1].Stat != "mpen" || got.Ss[1].Val != 3 {
		t.Fatalf("roll: %+v", got)
	}
	if up := s.Combine(&seq{v: []float64{0.05, 0.9, 0.9}}, 1); up.St != 2 {
		t.Errorf("a low roll goes up a tier: %d", up.St)
	}
	if same := s.Combine(&seq{v: []float64{0.5, 0.9, 0.9}}, 1); same.St != 1 {
		t.Errorf("a high roll stays: %d", same.St)
	}
	if top := s.Combine(&seq{v: []float64{0, 0.1, 0.5, 0.3, 0.5, 0.6, 0.5}}, 3); top.St != 3 {
		t.Errorf("tier 3 cannot go up: %d", top.St)
	}
	if s.RiftTier(10) != 1 || s.RiftTier(70) != 2 || s.RiftTier(140) != 3 {
		t.Error("rift tiers")
	}
}

func TestSoulCombineWhy(t *testing.T) {
	s := soulRules(t)
	mk := func(base string, st int) item.Item { return item.Item{Base: base, St: st} }
	five := func(base string, st int) []item.Item {
		return []item.Item{mk(base, st), mk(base, st), mk(base, st), mk(base, st), mk(base, st)}
	}
	if s.CombineWhy(five("soul_might", 1)[:4]) != "count" || s.CombineWhy(five("hp_potion", 1)) != "kind" || s.CombineWhy(five("soul_might", 2)) != "" {
		t.Error("count, kind, ok")
	}
	mixed := five("soul_might", 1)
	mixed[4].St = 2
	if s.CombineWhy(mixed) != "tier" {
		t.Error("tier")
	}
}

func TestSoulTotals(t *testing.T) {
	s := soulRules(t)
	pen := &item.Item{Base: "soul_might", St: 1, Ss: []item.Affix{{Stat: "pen", Val: 2}, {Stat: "area", Val: 3}}}
	res := &item.Item{Base: "soul_resolve", St: 1, Ss: []item.Affix{{Stat: "pen", Val: 40}}}
	lv := []int{1, 1, 1, 1, 200}
	tot := s.Totals([]*item.Item{pen, nil, nil, nil, res}, lv)
	// level 1 gives half of the roll (1), level 200 all of it (40) and the sum stops at the 30 cap
	if tot["pen"] != 30 || tot["area"] != 1.5 || tot["critRes"] != 200 || tot["acc"] != 0 {
		t.Fatalf("totals: %v", tot)
	}
	m := s.MainStats("vitality", 3, false)
	if m["maxHp"] != 120 || len(m) != 1 {
		t.Fatalf("rage has no mana: %v", m)
	}
	if s.EssenceYield(item.Item{St: 3}) != 9 {
		t.Error("dismantle yield")
	}
}
