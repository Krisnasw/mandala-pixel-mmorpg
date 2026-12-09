package skill_test

import (
	"encoding/json"
	"math"
	"os"
	"testing"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/data"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/skill"
)

func rules(t *testing.T) *skill.Rules {
	t.Helper()
	var g struct {
		Skills *skill.Rules `json:"skills"`
	}
	if err := json.Unmarshal(data.GameJSON, &g); err != nil {
		t.Fatal(err)
	}
	if err := g.Skills.Init(); err != nil {
		t.Fatal(err)
	}
	return g.Skills
}

func TestCanLearnMatchesClient(t *testing.T) {
	r := rules(t)
	b, err := os.ReadFile("../../../data/testdata/client_vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Learn []struct {
			Job   string      `json:"job"`
			Level int         `json:"level"`
			Stage int         `json:"stage"`
			Build skill.Build `json:"build"`
			ID    string      `json:"id"`
			Why   string      `json:"why"`
		} `json:"learn"`
	}
	if err := json.Unmarshal(b, &v); err != nil || len(v.Learn) == 0 {
		t.Fatalf("no learn vectors: %v", err)
	}
	allowed := 0
	for i, c := range v.Learn {
		c.Build.Normalize()
		if got := r.CanLearn(c.Job, c.Level, c.Stage, c.Build, c.ID); got != c.Why {
			t.Fatalf("case %d (%s L%d s%d %s): got %q, client says %q", i, c.Job, c.Level, c.Stage, c.ID, got, c.Why)
		}
		if c.Why == "" {
			allowed++
		}
	}
	if allowed == 0 {
		t.Fatal("vectors have no allowed case")
	}
}

func TestLearnSpendsPointsAndReset(t *testing.T) {
	r := rules(t)
	b := skill.NewBuild()
	first := r.Classes["knight"][0]
	if why := r.CanLearn("knight", 1, 1, b, first.ID); why != "" {
		t.Fatalf("a new knight must be able to learn %s: %s", first.ID, why)
	}
	free := r.Free(b, 1, 1, 1)
	skill.Learn(&b, first.ID)
	if b.Skills[first.ID] != 1 || r.Free(b, 1, 1, 1) != free-1 {
		t.Fatal("learning takes one rank and one point")
	}
	skill.Learn(&b, "talent.1.2")
	if b.Skills["talent.1"] != 2 {
		t.Fatal("a talent stores its choice in its slot")
	}
	r.Reset(&b)
	if len(b.Skills) != 1 || b.Skills["talent.1"] != 2 || r.Free(b, 1, 1, 1) != free {
		t.Fatalf("reset refunds skills and keeps talents: %v", b.Skills)
	}
}

func abilities(t *testing.T) *skill.AbilityRules {
	t.Helper()
	var g struct {
		Abilities *skill.AbilityRules `json:"abilities"`
	}
	if err := json.Unmarshal(data.GameJSON, &g); err != nil {
		t.Fatal(err)
	}
	if err := g.Abilities.Init(); err != nil {
		t.Fatal(err)
	}
	return g.Abilities
}

// The client's pC on every evolution: the fields the server applies must match.
func TestEffectiveMatchesClient(t *testing.T) {
	r, ab := rules(t), abilities(t)
	b, err := os.ReadFile("../../../data/testdata/client_vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Effective []struct {
			ID    string        `json:"id"`
			Build skill.Build   `json:"build"`
			Want  skill.Ability `json:"want"`
		} `json:"effective"`
	}
	if err := json.Unmarshal(b, &v); err != nil || len(v.Effective) == 0 {
		t.Fatalf("no effective vectors: %v", err)
	}
	near := func(a, b float64) bool { return math.Abs(a-b) < 1e-9 }
	for i, c := range v.Effective {
		c.Build.Normalize()
		got, want := r.Effective(ab.Get(c.ID), c.Build), c.Want
		ok := near(got.CdMs, want.CdMs) && near(got.Cost, want.Cost) && near(got.CastMs, want.CastMs) &&
			near(got.Range, want.Range) && near(got.Radius, want.Radius) && near(got.Heal, want.Heal) && near(got.Dist, want.Dist)
		if (got.Hit == nil) != (want.Hit == nil) {
			ok = false
		} else if got.Hit != nil {
			g, w := got.Hit, want.Hit
			ok = ok && near(g.Mul, w.Mul) && near(g.Aoe, w.Aoe) && near(g.AoeSelf, w.AoeSelf) && near(g.Splash, w.Splash) &&
				g.MaxTargets == w.MaxTargets && g.Chain == w.Chain && near(g.CritAdd, w.CritAdd)
		}
		if (got.Field == nil) != (want.Field == nil) {
			ok = false
		} else if got.Field != nil {
			ok = ok && near(got.Field.R, want.Field.R)
		}
		if !ok {
			gj, _ := json.Marshal(got)
			wj, _ := json.Marshal(want)
			t.Fatalf("case %d %s %v:\n got  %s\n want %s", i, c.ID, c.Build.Skills, gj, wj)
		}
	}
}

func TestAscensionPathScaling(t *testing.T) {
	a := skill.Asc{Level: 70, Milestones: []int{70, 100, 130}}
	p := &skill.Path{Mul: map[string]float64{"atk": 1.04}, Add: map[string]float64{"crit": 1}}
	stats := map[string]*float64{"atk": new(float64), "crit": new(float64)}
	*stats["atk"], *stats["crit"] = 1000, 5
	a.Apply(p, 69, func(k string) *float64 { return stats[k] })
	if *stats["atk"] != 1000 {
		t.Fatal("no path bonus below the ascension level")
	}
	a.Apply(p, 100, func(k string) *float64 { return stats[k] })
	if *stats["atk"] != 1082 || *stats["crit"] != 7 { // 1000 × 1.04², 5 + 2
		t.Fatalf("two milestones: atk %v crit %v", *stats["atk"], *stats["crit"])
	}
	if a.UltScale(130) != 1.4 || a.UltScale(70) != 1 {
		t.Fatalf("ult scale %v %v", a.UltScale(130), a.UltScale(70))
	}
}

func TestMasteryMatchesClient(t *testing.T) {
	a := skill.Asc{Level: 70, Milestones: []int{70, 100, 130, 160, 190},
		MasteryStats: []string{"atk", "crit", "critDmg", "healPower"},
		MasteryPer:   map[string]float64{"atk": 0.5, "crit": 0.2, "critDmg": 1, "healPower": 0.5}}
	for lv, want := range map[int]int{80: 10, 100: 20, 130: 30, 160: 40, 190: 50, 250: 50} { // the client's T8
		if got := a.MasteryCap(lv); got != want {
			t.Fatalf("cap at %d: %d want %d", lv, got, want)
		}
	}
	if a.MasteryPoints(85, 2) != 17 || a.MasteryPoints(60, 0) != 0 {
		t.Fatal("points: one per level past 70, plus extra")
	}
	s := map[string]float64{"atk": 1000, "crit": 74.5, "critDmg": 1.5, "healPower": 1}
	st := map[string]*float64{}
	for k := range s {
		v := s[k]
		st[k] = &v
	}
	a.ApplyMastery(map[string]int{"atk": 10, "crit": 5, "critDmg": 4, "healPower": 2}, func(k string) *float64 { return st[k] })
	if *st["atk"] != 1050 || *st["crit"] != 75 || *st["critDmg"] != 1.54 || *st["healPower"] != 1.01 {
		t.Fatalf("mastery: atk %v crit %v critDmg %v heal %v", *st["atk"], *st["crit"], *st["critDmg"], *st["healPower"])
	}
	if skill.MasteryResetGold(0) != 5000 || skill.MasteryResetGold(7) != 35000 {
		t.Fatal("reset price")
	}
}

func TestAwakenMatchesClient(t *testing.T) {
	r, ab := rules(t), abilities(t)
	b, err := os.ReadFile("../../../data/testdata/client_vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Awaken []struct {
			ID    string          `json:"id"`
			Build skill.Build     `json:"build"`
			Want  json.RawMessage `json:"want"`
		} `json:"awaken"`
	}
	if err := json.Unmarshal(b, &v); err != nil || len(v.Awaken) == 0 {
		t.Fatalf("no awaken vectors: %v", err)
	}
	// Compare through JSON in the server's own shape: decode the client's result into an Ability too.
	norm := func(a skill.Ability) string {
		a.Grant = nil
		out, _ := json.Marshal(a)
		return string(out)
	}
	for i, c := range v.Awaken {
		c.Build.Normalize()
		var want skill.Ability
		if err := json.Unmarshal(c.Want, &want); err != nil {
			t.Fatal(err)
		}
		got := ab.Awaken(r.Effective(ab.Get(c.ID), c.Build))
		if g, w := norm(got), norm(want); g != w {
			t.Fatalf("case %d %s (%s):\n got %s\nwant %s", i, c.ID, ab.AwakenKind(ab.Get(c.ID)), g, w)
		}
	}
	for lv, want := range map[int]int64{1: 253, 70: 29750, 100: 50000, 150: 93750, 200: 150000} { // the client's coe
		if got := skill.AwakenGold(lv); got != want {
			t.Fatalf("awaken gold at %d: %d want %d", lv, got, want)
		}
	}
}

func TestComboSteps(t *testing.T) {
	c := skill.Combos{WindowMs: 2000}
	x := &skill.Combo{Steps: []string{"a", "b", "a"}}
	i := c.Next(x, 0, 0, 0, "a")
	i = c.Next(x, i, 0, 1500, "b")
	if i != 2 {
		t.Fatalf("two steps in time: %d", i)
	}
	if c.Next(x, i, 1500, 3600, "a") != 1 { // too late: "a" starts a new combo
		t.Fatal("a late step starts over")
	}
	if c.Next(x, i, 1500, 3000, "a") != 3 {
		t.Fatal("the third step completes it")
	}
	if c.Next(x, 1, 0, 100, "z") != 0 {
		t.Fatal("a wrong skill breaks it")
	}
}
