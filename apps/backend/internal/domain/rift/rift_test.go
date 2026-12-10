package rift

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
		Rift *Rules `json:"rift"`
	}
	if err := json.Unmarshal(b, &g); err != nil || g.Rift == nil {
		t.Fatal("game.json has no rift", err)
	}
	return g.Rift
}

type exg struct{ Exp, Gold int64 }

// The client's own answers (tools/extract-data.mjs) must come out the same here.
func TestClientVectors(t *testing.T) {
	r := load(t)
	b, err := os.ReadFile("../../../data/testdata/client_vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Rift struct {
			Rift []struct {
				L, K int
				V    exg
			}
			Drift []struct {
				L, K int
				M    []string
				V    exg
			}
			Pay []struct {
				L, W int
				V    Reward
			}
		}
	}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	if len(v.Rift.Rift) == 0 || len(v.Rift.Drift) == 0 || len(v.Rift.Pay) == 0 {
		t.Fatal("no rift vectors")
	}
	for _, c := range v.Rift.Rift {
		if e, g := r.Milestone(c.K, c.L); e != c.V.Exp || g != c.V.Gold {
			t.Errorf("rift milestone %d at level %d: got %d/%d want %d/%d", c.K, c.L, e, g, c.V.Exp, c.V.Gold)
		}
	}
	for _, c := range v.Rift.Drift {
		if e, g := r.DriftMilestone(c.K, c.L, c.M); e != c.V.Exp || g != c.V.Gold {
			t.Errorf("drift milestone %d at level %d %v: got %d/%d want %d/%d", c.K, c.L, c.M, e, g, c.V.Exp, c.V.Gold)
		}
	}
	for _, c := range v.Rift.Pay {
		got := r.DriftPay(c.W, c.L)
		if got.Gold != c.V.Gold || !slices.Equal(got.Items, c.V.Items) {
			t.Errorf("drift pay %d waves at level %d: got %+v want %+v", c.W, c.L, got, c.V)
		}
	}
}

func TestFloorsAndPaidBits(t *testing.T) {
	r := load(t)
	if len(r.Floors) != r.TopFloor || r.Floor(0) != nil || r.Floor(201) != nil {
		t.Fatal("the tower has 200 floors")
	}
	if f := r.Floor(5); f.G != 10 || f.Mul.HP != 0.5 || len(f.Types) != 1 {
		t.Errorf("floor 5 brings the tenth floor's guardian at half strength: %+v", f)
	}
	if f := r.Floor(10); f.G != 10 || f.Mul.HP != 1 || f.Ess != 3 {
		t.Errorf("floor 10 is the guardian in full: %+v", f)
	}
	if f := r.Floor(7); f.G != 0 || len(f.Types) != 2 || f.Ess != 1 {
		t.Errorf("an ordinary floor: %+v", f)
	}
	if Count(1, 1) != 4 || Count(36, 1) != 16 || Count(200, 5) != 16 || Count(3, 3) != 9 {
		t.Error("monster count")
	}
	paid := ""
	for _, n := range []int{1, 4, 5, 200} {
		paid = r.MarkPaid(paid, n)
	}
	if !r.Paid(paid, 4) || r.Paid(paid, 2) || !r.Paid(paid, 200) || r.PaidCount(paid) != 4 || r.MarkPaid(paid, 201) != paid {
		t.Errorf("paid bits: %q", paid)
	}
	if got := r.Unpaid(paid, 6); !slices.Equal(got, []int{2, 3, 6}) {
		t.Errorf("unpaid: %v", got)
	}
	if r.SkipFloor(0) != 0 || r.SkipFloor(9) != 0 || r.SkipFloor(37) != 30 || r.SkipFloor(999) != 200 {
		t.Error("skip floor")
	}
}

func TestWeekAndMods(t *testing.T) {
	r := load(t)
	monday := (int64(19_700)/7*7 + 4) * 86_400_000 // 1970-01-01 was a Thursday: day 4 is a Monday, so is 4+7k
	if Week(monday) == Week(monday-1) || Week(monday) != Week(monday+6*86_400_000) {
		t.Error("the week starts on Monday 00:00 UTC")
	}
	if WeekEnd(monday) != monday+7*86_400_000 {
		t.Error("week end")
	}
	for d := int64(0); d < 60; d++ {
		m := r.Mods(d)
		if len(m) != 2 || m[0] == m[1] {
			t.Fatalf("day %d: %v", d, m)
		}
	}
	if r.WaveCount(5, nil) != 1 || r.WaveCount(3, nil) != 5 || r.WaveCount(14, []string{"horde"}) != 10 || r.WaveMs([]string{"swift"}) != 300000 {
		t.Error("waves")
	}
	if WaveLevel(1, 1) != 1 || WaveLevel(100, 15) != 108 {
		t.Error("wave level")
	}
	got := Nearest([]string{"a", "b", "c", "d"}, func(s string) int { return map[string]int{"a": 10, "b": 30, "c": 20, "d": 20}[s] }, 20, 3)
	if !slices.Equal(got, []string{"c", "d", "a"}) {
		t.Errorf("nearest keeps list order on ties: %v", got)
	}
}
