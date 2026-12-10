package journal

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
)

func load(t *testing.T) *Rules {
	t.Helper()
	b, err := os.ReadFile("../../../data/game.json")
	if err != nil {
		t.Fatal(err)
	}
	var g struct {
		Journal *Rules `json:"journal"`
	}
	if err := json.Unmarshal(b, &g); err != nil || g.Journal == nil {
		t.Fatal("game.json has no journal", err)
	}
	return g.Journal
}

func all(Kind) bool { return true }

type vitems []struct {
	Base string
	Qty  int
}

type vecs struct {
	Journal struct {
		Missions []struct {
			P   string
			At  int64
			L   int
			IDs []string
		}
		Rewards []struct {
			P, K string
			L    int
			V    struct {
				Gold, Exp int64
				Items     vitems
			}
		}
		Chests []struct {
			P string
			L int
			V struct {
				Gold  int64
				Items vitems
			}
		}
		Goals []struct {
			G, W int64
			IDs  []string
		}
		GM []struct {
			G, D int64
			IDs  []string
		}
		Omen []string
	}
}

func loadVecs(t *testing.T) vecs {
	t.Helper()
	b, err := os.ReadFile("../../../data/testdata/client_vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var v vecs
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

// The client's own answers (tools/extract-data.mjs) must come out the same here.
func TestClientVectors(t *testing.T) {
	r, v := load(t), loadVecs(t).Journal
	for _, c := range v.Missions {
		if got := r.Missions(c.P, c.At, func(k Kind) bool { return c.L >= max(1, k.Lv) }); !slices.Equal(got, c.IDs) {
			t.Errorf("missions %s %d: got %v want %v", c.P, c.At, got, c.IDs)
		}
	}
	for _, c := range v.Rewards {
		got := r.MissionReward(c.P, c.L, c.K)
		if got.Gold != c.V.Gold || got.Exp != c.V.Exp || len(got.Items) != len(c.V.Items) {
			t.Fatalf("reward %s %d %s: got %+v want %+v", c.P, c.L, c.K, got, c.V)
		}
		for i, it := range got.Items {
			if it.Base != c.V.Items[i].Base || it.Qty != c.V.Items[i].Qty {
				t.Errorf("reward %s %d %s item %d: got %v want %v", c.P, c.L, c.K, i, it, c.V.Items[i])
			}
		}
	}
	for _, c := range v.Chests {
		got := r.ChestReward(c.P, c.L)
		if got.Gold != c.V.Gold || len(got.Items) != len(c.V.Items) {
			t.Fatalf("chest %s %d: got %+v want %+v", c.P, c.L, got, c.V)
		}
		for i, it := range got.Items {
			if it.Base != c.V.Items[i].Base || it.Qty != c.V.Items[i].Qty {
				t.Errorf("chest %s %d item %d: got %v want %v", c.P, c.L, i, it, c.V.Items[i])
			}
		}
	}
	for _, c := range v.Goals {
		var got []string
		for _, g := range r.WeeklyGoals(c.G, c.W) {
			got = append(got, g.ID)
		}
		if !slices.Equal(got, c.IDs) {
			t.Errorf("goals guild %d week %d: got %v want %v", c.G, c.W, got, c.IDs)
		}
	}
	for _, c := range v.GM {
		var got []string
		for _, m := range r.GuildMissions(c.G, c.D) {
			got = append(got, m.ID)
		}
		if !slices.Equal(got, c.IDs) {
			t.Errorf("guild missions %d day %d: got %v want %v", c.G, c.D, got, c.IDs)
		}
	}
	for i, id := range v.Omen {
		if got := r.OmenAt(int64(19000+i) * dayMs).ID; got != id {
			t.Errorf("omen day %d: got %s want %s", 19000+i, got, id)
		}
	}
}
