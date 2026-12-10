package companion

import (
	"encoding/json"
	"math"
	"os"
	"testing"
)

type seq struct {
	v []float64
	i int
}

func (s *seq) Float64() float64 { x := s.v[s.i%len(s.v)]; s.i++; return x }

func rules(t *testing.T) *Rules {
	t.Helper()
	b, err := os.ReadFile("../../../data/game.json")
	if err != nil {
		t.Fatal(err)
	}
	var g struct {
		Comp *Rules `json:"comp"`
	}
	if err := json.Unmarshal(b, &g); err != nil || g.Comp == nil || g.Comp.Init() != nil {
		t.Fatalf("rules: %v", err)
	}
	return g.Comp
}

func TestBonusAndFlatMatchTheClient(t *testing.T) {
	r := rules(t)
	d := r.Pets["ember_kit"] // atk, 3..8 percent
	for _, c := range []struct {
		level, tier int
		want        float64
	}{{1, 0, 3}, {20, 0, 8}, {60, 4, 16}, {10, 2, 7.5}} { // level 10: 3+5*9/19 = 5.368, x1.4
		if got := r.Bonus(d, c.level, c.tier); math.Abs(got-c.want) > 0.11 {
			t.Errorf("bonus level %d tier %d: %v, want about %v", c.level, c.tier, got, c.want)
		}
	}
	if got := r.Flat("atk", 2, 100, 20); got != 42 { // 125 * 100 * 20 / 6000
		t.Errorf("flat %v", got)
	}
	if got := r.Flat("crit", 2, 100, 60); got != 2 {
		t.Errorf("crit flat %v", got)
	}
	if got := r.Quality(&Pet{Level: 60, Tier: 4, Gr: 100}); got != 1.795 { // the client's tooltip says "up to x1.8"
		t.Errorf("quality %v", got)
	}
}

func TestGradeRollAndTiers(t *testing.T) {
	r := rules(t)
	if g := r.RollGrade(&seq{v: []float64{0, 0}}); g != 30 {
		t.Errorf("lowest roll %d", g)
	}
	if g := r.RollGrade(&seq{v: []float64{0.999, 0.999}}); g != 100 {
		t.Errorf("highest roll %d", g)
	}
	if tier, tx := r.AddTierExp(0, 5, 110, 4); tier != 2 || tx != 5 {
		t.Errorf("tier %d tx %d", tier, tx) // 115 tier exp: 10 to Rare, 100 more to Epic
	}
	if tier, tx := r.AddTierExp(3, 900, 1000000000, 4); tier != 4 || tx != 0 {
		t.Errorf("capped at Mythic: %d %d", tier, tx)
	}
	p := Pet{Kind: "ember_kit", Level: 59, Exp: 0}
	if up := r.GainExp(&p, r.ExpNext[59]); up != 1 || p.Level != 60 || p.Exp != 0 {
		t.Errorf("level cap: %+v up %d", p, up)
	}
}

func TestWorldBossPetRoll(t *testing.T) {
	r := rules(t)
	pool := []string{"pet_ember_kit", "pet_moss_sprout"}
	// level <= 30: Mythic 0.1%, Legend 3%, Epic 5%, Rare 10%, Normal 20%.
	for _, c := range []struct {
		n    float64
		base string
		rar  int
	}{{0.0005, "pet_ember_kit_t4", 5}, {0.01, "pet_ember_kit_t3", 4}, {0.05, "pet_ember_kit_t2", 3}, {0.15, "pet_ember_kit_t1", 2}, {0.30, "pet_ember_kit", 0}, {0.5, "", 0}} {
		if base, rar := r.RollWorldBossPet(&seq{v: []float64{c.n, 0}}, 12, pool); base != c.base || (base != "" && rar != c.rar) {
			t.Errorf("roll %v: %q rar %d, want %q rar %d", c.n, base, rar, c.base, c.rar)
		}
	}
	if base, _ := r.RollWorldBossPet(&seq{v: []float64{0.0005, 0.99}}, 12, pool); base != "pet_moss_sprout_t4" {
		t.Errorf("the second kind: %q", base)
	}
	if got := WhistleBase(r, "div_seraph_lion", 3); got != "pet_div_seraph_lion" {
		t.Errorf("Divine whistles have no tiers: %q", got)
	}
}

func TestCleanAndView(t *testing.T) {
	r := rules(t)
	s := State{Pets: []Pet{{UID: "a", Kind: "div_seraph_lion", Name: "x", Level: 99, Tier: 0, Gr: 5}, {UID: "a", Kind: "ember_kit"}},
		Pet: "a", Mounts: []string{"sky_griffin", "sky_griffin", "bogus"}, Riding: "sky_griffin",
		Ex: []Away{{UID: "a", Find: &Find{}}, {UID: "zzz"}}}
	r.Clean(&s, &seq{v: []float64{0.5}})
	if len(s.Pets) != 1 || s.Pets[0].Level != r.MaxLevel || s.Pets[0].Tier != r.DivineTier || s.Pets[0].Gr < 30 || s.Pets[0].Name != "Seraph Lion" {
		t.Fatalf("cleaned pet: %+v", s.Pets)
	}
	if len(s.Pets[0].Xs) != 5 || len(s.Mounts) != 1 || s.Riding != "sky_griffin" || len(s.Ex) != 0 {
		t.Fatalf("cleaned state: %+v", s)
	}
	s.Pet, s.Ex = "", []Away{{UID: "a", Find: &Find{N: 3}}}
	if v := s.View(); v.Ex[0].Find != nil || s.Ex[0].Find == nil {
		t.Fatal("the view hides finds without touching the state")
	}
}
