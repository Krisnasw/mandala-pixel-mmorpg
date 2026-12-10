package world

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
)

// fakeSeason keeps ladder scores and territories in memory, and records the seasons it was asked to pay.
type fakeSeason struct {
	mu     sync.Mutex
	scores map[[3]any]int64 // [season, ladder, character]
	terr   map[string]entities.Territory
	paid   []string
	letter func(ladder string, rank int) entities.Mail
	fail   bool
}

func newFakeSeason() *fakeSeason {
	return &fakeSeason{scores: map[[3]any]int64{}, terr: map[string]entities.Territory{}}
}

func (f *fakeSeason) LadderScore(_ context.Context, season, ladder string, id, n int64, max bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	k := [3]any{season, ladder, id}
	if max {
		f.scores[k] = max64(f.scores[k], n)
	} else {
		f.scores[k] += n
	}
	return nil
}

func max64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func (f *fakeSeason) LadderTop(_ context.Context, season, ladder string, me int64, limit int) ([]entities.RankRow, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var rows []entities.RankRow
	for k, v := range f.scores {
		if k[0] == season && k[1] == ladder {
			rows = append(rows, entities.RankRow{ID: k[2].(int64), Name: "P", Job: "knight", Stage: 1, V: v})
		}
	}
	slices.SortFunc(rows, func(a, b entities.RankRow) int {
		if a.V != b.V {
			return int(b.V - a.V)
		}
		return int(a.ID - b.ID)
	})
	var out []entities.RankRow
	for i := range rows {
		rows[i].Rank, rows[i].Total = int64(i+1), int64(len(rows))
		if i < limit || rows[i].ID == me {
			out = append(out, rows[i])
		}
	}
	return out, nil
}

func (f *fakeSeason) Territories(context.Context) ([]entities.Territory, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []entities.Territory
	for _, t := range f.terr {
		out = append(out, t)
	}
	return out, nil
}

func (f *fakeSeason) SaveTerritory(_ context.Context, t entities.Territory) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.terr[t.Zone] = t
	return nil
}

func (f *fakeSeason) Close(_ context.Context, season string, _ []string, _ int, letter func(string, int) entities.Mail) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail {
		return 0, errors.New("db down")
	}
	f.paid, f.letter = append(f.paid, season), letter
	return 0, nil
}

func (f *fakeSeason) score(season, ladder string, id int64) int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.scores[[3]any{season, ladder, id}]
}

func seasonWorld(t *testing.T) (*World, *fakeSeason, *testClock, *Player, *fakeConn) {
	t.Helper()
	w, _, c := setup(t)
	clock := &testClock{now: time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)}
	w.deps.Now = clock.Now
	st := newFakeSeason()
	w.deps.Season, w.deps.SeasonPay = st, st
	conn := &fakeConn{}
	return w, st, clock, w.Join(conn, c), conn
}

func TestSeasonMonthMath(t *testing.T) {
	now := time.Date(2026, 1, 31, 23, 0, 0, 0, time.UTC).UnixMilli()
	if seasonOf(now) != "2026-01" || seasonBefore("2026-01") != "2025-12" || seasonBefore("2026-03") != "2026-02" {
		t.Fatal("seasons are UTC months and the one before January is December")
	}
	if seasonEnds(now) != time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC).UnixMilli() {
		t.Fatal("a season ends at the first of the next month")
	}
}

func TestLadderScoresAndView(t *testing.T) {
	w, st, _, p, conn := seasonWorld(t)
	id := p.char.ID
	w.mu.Lock()
	w.addHonor(p, 30)
	w.addHonor(p, 20)
	w.ladderScore(id, "rift", 12)
	w.ladderScore(id, "rift", 7) // a max ladder keeps the best floor
	w.ladderScore(id, "bogus", 5)
	w.ladderClear(p, "normal") // Normal clears do not count
	w.ladderClear(p, "hard")
	w.mu.Unlock()
	w.saves.Wait()
	if st.score("2026-11", "honor", id) != 50 || st.score("2026-11", "rift", id) != 12 ||
		st.score("2026-11", "dungeon", id) != 1 || st.score("2026-11", "bogus", id) != 0 || p.pvp.Honor != 50 {
		t.Fatalf("scores %v honor %d", st.scores, p.pvp.Honor)
	}
	_ = st.LadderScore(context.Background(), "2026-11", "honor", 9, 80, false)
	_ = st.LadderScore(context.Background(), "2026-10", "honor", 9, 999, false) // last season: not shown

	w.Handle(p, Input{T: "season", Op: "view", Ladder: "honor"})
	w.saves.Wait()
	m := conn.last("season")
	rows := m["rows"].([]any)
	if m["season"] != "2026-11" || m["ladder"] != "honor" || len(rows) != 2 || rows[0].(map[string]any)["id"] != 9.0 ||
		rows[0].(map[string]any)["score"] != 80.0 {
		t.Fatalf("this season's board, best first: %v", m)
	}
	me := m["me"].(map[string]any)
	if me["rank"] != 2.0 || me["score"] != 50.0 || m["ends"] != float64(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC).UnixMilli()) {
		t.Fatalf("my rank and the season's end: %v", m)
	}
	w.Handle(p, Input{T: "season", Op: "view", Ladder: "nope"})
	w.saves.Wait()
	if conn.last("season")["ladder"] != "honor" {
		t.Fatal("an unknown ladder is ignored")
	}
}

func TestSeasonRolloverPaysOnceAndRetries(t *testing.T) {
	w, st, clock, _, _ := seasonWorld(t)
	tick := func() {
		w.mu.Lock()
		w.tickLadder(w.nowMs())
		w.mu.Unlock()
		w.saves.Wait()
	}
	tick() // November: October is paid (nothing in it, the usecase claims it)
	tick() // within the minute: not asked again
	if !slices.Equal(st.paid, []string{"2026-10"}) {
		t.Fatalf("October is paid once: %v", st.paid)
	}
	clock.Set(time.Date(2026, 12, 1, 0, 0, 5, 0, time.UTC))
	st.fail = true
	tick()
	if len(st.paid) != 1 {
		t.Fatal("a failed payment is not recorded")
	}
	st.fail = false
	clock.Add(2 * time.Minute)
	tick()
	tick()
	clock.Add(time.Hour)
	tick()
	if !slices.Equal(st.paid, []string{"2026-10", "2026-11"}) {
		t.Fatalf("the retry paid November, once: %v", st.paid)
	}
	first, fourth := st.letter("honor", 1), st.letter("honor", 4)
	var items []item.Item
	_ = json.Unmarshal(first.Items, &items)
	if first.Gold != 100000 || len(items) != 2 || items[0].Base != "scroll_rare" || items[1].Bd != 1 || first.Subject == "" {
		t.Fatalf("first place: gold, a rare scroll and a bound Divine pet: %+v %v", first, items)
	}
	if fourth.Gold != 15000 || string(fourth.Items) != "[]" {
		t.Fatalf("fourth place: gold only: %+v", fourth)
	}
	var second []item.Item
	_ = json.Unmarshal(st.letter("rift", 2).Items, &second)
	if len(second) != 2 || second[1].Base == items[1].Base && second[1].Rar == items[1].Rar {
		t.Fatalf("second place gets a lower tier pet: %v vs %v", second, items)
	}
}
