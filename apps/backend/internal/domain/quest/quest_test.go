package quest_test

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/data"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/quest"
)

func rules(t *testing.T) *quest.Rules {
	t.Helper()
	var g struct {
		Quests *quest.Rules `json:"quests"`
	}
	if err := json.Unmarshal(data.GameJSON, &g); err != nil {
		t.Fatal(err)
	}
	if err := g.Quests.Init(); err != nil {
		t.Fatal(err)
	}
	return g.Quests
}

func TestCanAcceptMatchesClient(t *testing.T) {
	r := rules(t)
	b, err := os.ReadFile("../../../data/testdata/client_vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Accept []struct {
			Q     string         `json:"q"`
			St    quest.State    `json:"st"`
			Level int            `json:"level"`
			Rep   map[string]int `json:"rep"`
			Now   int64          `json:"now"`
			Job   string         `json:"job"`
			Why   string         `json:"why"`
		} `json:"accept"`
	}
	if err := json.Unmarshal(b, &v); err != nil || len(v.Accept) == 0 {
		t.Fatalf("no accept vectors: %v", err)
	}
	for i, c := range v.Accept {
		if got := r.CanAccept(r.Def(c.Q), c.St, c.Level, c.Rep, c.Now, c.Job); got != c.Why {
			t.Fatalf("case %d (%s, %s L%d): got %q, client says %q", i, c.Q, c.Job, c.Level, got, c.Why)
		}
	}
}

func TestProgressTurnInAndStage(t *testing.T) {
	r := rules(t)
	s := quest.NewState()
	q := r.Def("main_eldoria") // kill Old Tusk x1, Mosslings x6
	now := int64(1_765_000_000_000)
	r.Accept(&s, q, now)
	kill := func(mob string) []string {
		return r.Advance(&s, func(o *quest.Objective) int {
			if o.Kind == "kill" && o.Mob == mob {
				return 1
			}
			return 0
		})
	}
	for range 10 {
		kill("mossling")
	}
	if s.Active[q.ID].P[1] != 6 || r.Ready(s, q) {
		t.Fatalf("progress caps at n and needs every objective: %v", s.Active[q.ID].P)
	}
	if len(kill("old_tusk")) != 1 || !r.Ready(s, q) {
		t.Fatal("the last kill makes it ready")
	}
	rw := r.TurnIn(&s, q, now)
	if rw.Exp != q.Reward.Exp || s.Active[q.ID] != nil || s.Done[q.ID].N != 1 || s.Hist[0].ID != q.ID {
		t.Fatal("turn-in pays, closes and records the quest")
	}
	s.Done["main_prologue"] = quest.Done{N: 1}
	if why := r.CanAccept(q, s, 50, nil, now, "knight"); why != "Already completed" {
		t.Fatalf("a once quest stays done: %q", why)
	}

	rep := map[string]int{}
	r.AddRep(rep, []quest.Pair{{Key: "crown", N: 20_000}})
	if rep["crown"] != r.RepCap {
		t.Fatal("reputation is capped")
	}

	if quest.Stage("knight", s, 7) != 1 {
		t.Fatal("stage starts at 1")
	}
	s.Done["prog_knight_2"] = quest.Done{N: 1}
	s.Done["prog_knight_4"] = quest.Done{N: 1}
	if quest.Stage("knight", s, 7) != 2 {
		t.Fatal("stage counts consecutive trials only")
	}
}
