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
