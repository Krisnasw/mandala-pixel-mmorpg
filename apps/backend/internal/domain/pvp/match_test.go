package pvp

import (
	"slices"
	"testing"
)

func TestWindows(t *testing.T) {
	if RatingWindow(0) != 100 || RatingWindow(25_000) != 200 || RatingWindow(10_000_000) != 1000 {
		t.Error("rating window")
	}
	if LevelWindow(0) != 10 || LevelWindow(40_000) != 30 || LevelWindow(180_000) < 1e9 {
		t.Error("level window")
	}
}

func TestPairRanked(t *testing.T) {
	es := []Entry{{ID: 1, Rating: 1000, Level: 20}, {ID: 2, Rating: 1050, Level: 22}, {ID: 3, Rating: 1900, Level: 20}}
	got := PairRanked(es, 0)
	if len(got) != 1 || got[0] != [2]int64{1, 2} {
		t.Errorf("pairs %v", got)
	}
	if got := PairRanked(es[2:], 0); len(got) != 0 {
		t.Errorf("one player pairs: %v", got)
	}
	far := []Entry{{ID: 1, Rating: 1000, Level: 10}, {ID: 2, Rating: 1000, Level: 40}}
	if len(PairRanked(far, 0)) != 0 || len(PairRanked(far, 180_000)) != 1 {
		t.Error("level window")
	}
}

func TestPickRanked2(t *testing.T) {
	es := []Entry{{ID: 1, Rating: 1000, Level: 20}, {ID: 2, Rating: 1000, Level: 20}, {ID: 3, Rating: 1100, Level: 20}, {ID: 4, Rating: 900, Level: 20}}
	teams, ok := PickRanked2(es, 0)
	if !ok || len(teams[0]) != 2 || len(teams[1]) != 2 || !slices.Contains(teams[0], 1) {
		t.Fatalf("teams %v %v", teams, ok)
	}
	if _, ok := PickRanked2(es[:3], 0); ok {
		t.Error("three players make no 2v2")
	}
	es[0].Group, es[1].Group = 7, 7
	teams, _ = PickRanked2(es, 0)
	if !(slices.Contains(teams[0], 1) && slices.Contains(teams[0], 2)) {
		t.Errorf("party split: %v", teams)
	}
}

func TestPickBattleground(t *testing.T) {
	var es []Entry
	for i := int64(1); i <= 2; i++ {
		es = append(es, Entry{ID: i, Rating: 1000, Level: 20})
	}
	if _, ok := PickBattleground(es, 1000); ok {
		t.Error("a short line waits for fill")
	}
	teams, ok := PickBattleground(es, BGFillWaitMs)
	if !ok || len(teams[0]) != 1 || len(teams[1]) != 1 {
		t.Errorf("1v1 after the wait: %v %v", teams, ok)
	}
	for i := int64(3); i <= 6; i++ {
		es = append(es, Entry{ID: i, Rating: 1000, Level: 20})
	}
	teams, ok = PickBattleground(es, 0)
	if !ok || len(teams[0]) != 3 || len(teams[1]) != 3 {
		t.Errorf("3v3 at once: %v %v", teams, ok)
	}
}

func TestShrineHolder(t *testing.T) {
	for in, want := range map[[2]int]int{{0, 0}: -1, {2, 0}: 0, {0, 1}: 1, {1, 1}: -1} {
		if got := ShrineHolder(in); got != want {
			t.Errorf("%v: %d", in, got)
		}
	}
}
