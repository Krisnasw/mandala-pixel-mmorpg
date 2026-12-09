package pvp

import (
	"math"
	"slices"
	"sort"
)

// Matchmaking, ported from the client's shared match module (RANKED, BG, pairRanked, pickRanked2,
// pickBattleground and their helpers). Pure: callers pass the time.

// Rated duel and 2v2 constants (the client's RANKED).
const (
	RankedCountdownMs = 5000
	RankedMaxMs       = 180_000
	RankedWinHonor    = 20
	RankedLoseHonor   = 5
	RankedApartTiles  = 8 // RANKED.apart: how far apart the fighters start (the client does not say how it is laid out)
)

// Shrine Clash constants (the client's BG) and the match timings.
const (
	BGMinPerTeam  = 1
	BGMaxPerTeam  = 3
	BGFillWaitMs  = 45_000
	BGCountdownMs = 10_000
	BGDurationMs  = 6 * 60_000
	BGTarget      = 40
	BGKillPoints  = 2
	BGHoldEveryMs = 5000
	BGShrineR     = 5 // tiles
	BGRespawnMs   = 5000
	BGWinHonor    = 60
	BGLoseHonor   = 20
	BGWinGold     = 200
	BGBaseTiles   = 20    // the bases sit this far left and right of the arena's centre (BG_BASES)
	MatchEndMs    = 6000  // MATCH_END_MS: the result stays up this long
	ReadyMs       = 20000 // READY_MS: time to accept a found match
)

// Match modes (the client's MATCH_MODES).
const (
	Ranked  = "ranked"
	Ranked2 = "ranked2"
	BG      = "bg"
)

// Entry is one player in a line. Group is the party id, 0 for a lone player.
type Entry struct {
	ID, Group     int64
	Rating, Level int
	Since         int64
}

// RatingWindow is uO: how far apart two ratings may be after waiting this long.
func RatingWindow(waited int64) int { return min(1000, 100+50*int(max(0, waited)/10000)) }

// LevelWindow is f0e: how far apart two levels may be (anything after three minutes).
func LevelWindow(waited int64) float64 {
	if waited >= 180_000 {
		return math.Inf(1)
	}
	return float64(10 + 10*int(max(0, waited)/20000))
}

func avgLevel(es []Entry) float64 {
	sum := 0
	for _, e := range es {
		sum += e.Level
	}
	return float64(sum) / math.Max(1, float64(len(es)))
}

// levelsClose is yV: the teams' average levels differ by no more than the narrowest window among them.
func levelsClose(a, b []Entry, now int64) bool {
	w := math.Inf(1)
	for _, e := range slices.Concat(a, b) {
		w = math.Min(w, LevelWindow(now-e.Since))
	}
	return math.Abs(avgLevel(a)-avgLevel(b)) <= w
}

// PairRanked is zIe: neighbours by rating whose rating and level windows allow it, as id pairs.
func PairRanked(es []Entry, now int64) [][2]int64 {
	t := slices.Clone(es)
	sort.SliceStable(t, func(i, j int) bool {
		if t[i].Rating != t[j].Rating {
			return t[i].Rating < t[j].Rating
		}
		return t[i].Since < t[j].Since
	})
	var out [][2]int64
	for r := 0; r+1 < len(t); {
		s, o := t[r], t[r+1]
		if abs(s.Rating-o.Rating) <= min(RatingWindow(now-s.Since), RatingWindow(now-o.Since)) &&
			levelsClose([]Entry{s}, []Entry{o}, now) {
			out = append(out, [2]int64{s.ID, o.ID})
			r += 2
		} else {
			r++
		}
	}
	return out
}

type group struct {
	ids    []int64
	rating int
	since  int64
}

// groups is p0e: players of one party stay together; a lone player is a group of one. Oldest first.
func groups(es []Entry) []group {
	var order []int64
	by := map[int64]*group{}
	for _, e := range es {
		k := e.Group
		if k == 0 {
			k = -e.ID - 1
		}
		g := by[k]
		if g == nil {
			g = &group{since: e.Since}
			by[k] = g
			order = append(order, k)
		}
		g.ids = append(g.ids, e.ID)
		g.rating += e.Rating
		g.since = min(g.since, e.Since)
	}
	out := make([]group, 0, len(order))
	for _, k := range order {
		out = append(out, *by[k])
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].since != out[j].since {
			return out[i].since < out[j].since
		}
		return out[i].ids[0] < out[j].ids[0]
	})
	return out
}

// split is UIe: of the chosen groups, the way to put exactly n players on the first team (which always
// holds the first group) with the closest rating totals that ok accepts.
func split(gs []group, n int, ok func([2][]int64) bool) ([2][]int64, bool) {
	var best [2][]int64
	found := false
	bestDiff := math.Inf(1)
	for s := 0; s < 1<<len(gs); s++ {
		count, a, b := 0, 0, 0
		for i, g := range gs {
			if s&(1<<i) != 0 {
				count += len(g.ids)
				a += g.rating
			} else {
				b += g.rating
			}
		}
		if count != n || s&1 == 0 || math.Abs(float64(a-b)) >= bestDiff {
			continue
		}
		var u [2][]int64
		for i, g := range gs {
			side := 1
			if s&(1<<i) != 0 {
				side = 0
			}
			u[side] = append(u[side], g.ids...)
		}
		if ok(u) {
			bestDiff, best, found = math.Abs(float64(a-b)), u, true
		}
	}
	return best, found
}

// fill is g0e: choose groups (oldest first) that make up exactly 2n players and split them into two teams of n.
func fill(gs []group, n int, ok func([2][]int64) bool) ([2][]int64, bool) {
	var chosen []group
	var rec func(s, have int) ([2][]int64, bool)
	rec = func(s, have int) ([2][]int64, bool) {
		if have == 2*n {
			return split(chosen, n, ok)
		}
		if s >= len(gs) {
			return [2][]int64{}, false
		}
		if len(gs[s].ids) <= n && have+len(gs[s].ids) <= 2*n {
			chosen = append(chosen, gs[s])
			t, found := rec(s+1, have+len(gs[s].ids))
			chosen = chosen[:len(chosen)-1]
			if found {
				return t, true
			}
		}
		return rec(s+1, have)
	}
	return rec(0, 0)
}

func lookup(es []Entry) func(ids []int64) []Entry {
	m := map[int64]Entry{}
	for _, e := range es {
		m[e.ID] = e
	}
	return func(ids []int64) []Entry {
		out := make([]Entry, len(ids))
		for i, id := range ids {
			out[i] = m[id]
		}
		return out
	}
}

// PickRanked2 is $Ie: two teams of two (parties of at most two stay together) whose average ratings and
// levels fit their waiting windows.
func PickRanked2(es []Entry, now int64) ([2][]int64, bool) {
	get := lookup(es)
	var gs []group
	for _, g := range groups(es) {
		if len(g.ids) <= 2 {
			gs = append(gs, g)
		}
	}
	gs = gs[:min(len(gs), 12)]
	avg := func(es []Entry) float64 {
		sum := 0
		for _, e := range es {
			sum += e.Rating
		}
		return float64(sum) / float64(len(es))
	}
	return fill(gs, 2, func(t [2][]int64) bool {
		a, b := get(t[0]), get(t[1])
		w := math.MaxInt
		for _, e := range slices.Concat(a, b) {
			w = min(w, RatingWindow(now-e.Since))
		}
		return math.Abs(avg(a)-avg(b)) <= float64(w) && levelsClose(a, b, now)
	})
}

// PickBattleground is qIe: the biggest teams (3 down to 1 a side) the line can fill; smaller ones only
// once the oldest player has waited BGFillWaitMs.
func PickBattleground(es []Entry, now int64) ([2][]int64, bool) {
	gs := groups(es)
	if len(gs) == 0 {
		return [2][]int64{}, false
	}
	gs = gs[:min(len(gs), 12)]
	get := lookup(es)
	ok := func(t [2][]int64) bool { return levelsClose(get(t[0]), get(t[1]), now) }
	for n := BGMaxPerTeam; n >= BGMinPerTeam && !(n < BGMaxPerTeam && now-gs[0].since < BGFillWaitMs); n-- {
		if t, found := fill(gs, n, ok); found {
			return t, true
		}
	}
	return [2][]int64{}, false
}

// ShrineHolder is VIe: the team alone on the shrine, -1 when it is empty or contested.
func ShrineHolder(n [2]int) int {
	switch {
	case n[0] > 0 && n[1] == 0:
		return 0
	case n[1] > 0 && n[0] == 0:
		return 1
	}
	return -1
}

func abs(a int) int {
	if a < 0 {
		return -a
	}
	return a
}
