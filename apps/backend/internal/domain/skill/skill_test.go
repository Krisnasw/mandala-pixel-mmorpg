package skill_test

import (
	"encoding/json"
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
