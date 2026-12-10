package journal

import (
	"encoding/json"
	"slices"
)

// Mission is one drawn mission as the client stores it: [id, progress, claimed].
type Mission struct {
	ID   string
	P    int
	Done bool
}

func (m Mission) MarshalJSON() ([]byte, error) { return json.Marshal([]any{m.ID, m.P, m.Done}) }

// UnmarshalJSON leaves ID empty for anything that is not a triple; Clean drops those.
func (m *Mission) UnmarshalJSON(b []byte) error {
	var a []json.RawMessage
	if json.Unmarshal(b, &a) != nil || len(a) != 3 {
		return nil
	}
	_ = json.Unmarshal(a[0], &m.ID)
	_ = json.Unmarshal(a[1], &m.P)
	_ = json.Unmarshal(a[2], &m.Done)
	return nil
}

// Period is the missions of the current day, week or month and whether the chest was opened (r$, s$).
type Period struct {
	At int64     `json:"at"`
	M  []Mission `json:"m"`
	C  bool      `json:"c"`
}

type Login struct {
	Day     int64 `json:"day"`
	Streak  int   `json:"streak"`
	Claimed bool  `json:"claimed"`
}

// Shop is the Mentor shop state; B (titles bought) is client-defined and kept as stored.
type Shop struct {
	B  []string `json:"b"`
	SD int64    `json:"sd"` // day the daily stones were taken; filled from the life state when sent
}

// State is the client's journal object (l9): counters, codex kills, achievements, title, missions, login.
type State struct {
	C  map[string]int64 `json:"c"`
	K  map[string]int   `json:"k"`
	A  []string         `json:"a"`
	Ti string           `json:"ti"`
	D  Period           `json:"d"`
	W  Period           `json:"w"`
	Mo Period           `json:"mo"`
	L  Login            `json:"l"`
	S  Shop             `json:"s"`
}

func emptyPeriod() Period { return Period{At: -1, M: []Mission{}} }

func New() State {
	return State{C: map[string]int64{}, K: map[string]int{}, A: []string{}, D: emptyPeriod(), W: emptyPeriod(),
		Mo: emptyPeriod(), L: Login{Day: -1, Claimed: true}, S: Shop{B: []string{}, SD: -1}}
}

// Of is the period of that name (d_).
func (s *State) Of(period string) *Period {
	switch period {
	case "daily":
		return &s.D
	case "weekly":
		return &s.W
	}
	return &s.Mo
}

// Clean makes a stored state safe to use (yOe): unknown ids and out-of-range numbers are dropped. A state
// that was never stored (all zero) becomes a new one.
func (r *Rules) Clean(s State) State {
	out := New()
	if s.C == nil && s.K == nil && s.A == nil {
		return out
	}
	for _, c := range r.Counters {
		if v := s.C[c]; v > 0 {
			out.C[c] = min(v, 1_000_000_000_000)
		}
	}
	for id, v := range s.K {
		if v > 0 && r.codexMon(id) {
			out.K[id] = min(v, 1_000_000_000)
		}
	}
	for _, a := range s.A {
		if r.ach[a] != nil && !slices.Contains(out.A, a) {
			out.A = append(out.A, a)
		}
	}
	if a := r.ach[s.Ti]; a != nil && a.Bonus != nil && slices.Contains(out.A, s.Ti) {
		out.Ti = s.Ti
	}
	for _, p := range Periods {
		in, o := s.Of(p), out.Of(p)
		o.At, o.C = max(in.At, -1), in.C
		for _, m := range in.M {
			def, ok := r.missID[m.ID]
			if ok && def.Period == p && len(o.M) < r.Per[p] && !slices.ContainsFunc(o.M, func(x Mission) bool { return x.ID == m.ID }) {
				o.M = append(o.M, Mission{m.ID, max(0, min(def.N, m.P)), m.Done})
			}
		}
	}
	out.L = Login{Day: max(s.L.Day, -1), Streak: max(0, min(7, s.L.Streak)), Claimed: s.L.Claimed}
	out.S.B = append(out.S.B, s.S.B...)
	return out
}

func (r *Rules) codexMon(id string) bool {
	for _, set := range r.CodexSets {
		if slices.Contains(set, id) {
			return true
		}
	}
	return false
}

// Roll starts new periods and a new login day when time moved on (wOe) and reports whether anything changed.
func (r *Rules) Roll(s *State, now int64, offered func(Kind) bool) bool {
	changed := false
	for _, p := range Periods {
		if at := PeriodOf(p, now); s.Of(p).At != at {
			m := []Mission{}
			for _, id := range r.Missions(p, at, offered) {
				m = append(m, Mission{ID: id})
			}
			*s.Of(p) = Period{At: at, M: m}
			changed = true
		}
	}
	if day := Day(now); s.L.Day != day {
		streak := 1
		if s.L.Day == day-1 {
			streak = s.L.Streak%7 + 1
		}
		s.L = Login{Day: day, Streak: streak}
		s.Count("login", 1)
		changed = true
	}
	return changed
}

// Count adds to a counter.
func (s *State) Count(counter string, n int64) { s.C[counter] = min(s.C[counter]+n, 1_000_000_000_000) }

// Max raises a counter that keeps the highest value (level, arm, codex) and reports whether it grew.
func (s *State) Max(counter string, v int64) bool {
	if v <= s.C[counter] {
		return false
	}
	s.C[counter] = min(v, 1_000_000_000_000)
	return true
}

// Progress adds n to every unfinished mission of a kind. It reports whether any changed.
func (r *Rules) Progress(s *State, kind string, n int) bool {
	changed := false
	for _, p := range Periods {
		per := s.Of(p)
		for i := range per.M {
			m := &per.M[i]
			if def := r.missID[m.ID]; def.Kind == kind && m.P < def.N {
				m.P, changed = min(def.N, m.P+n), true
			}
		}
	}
	return changed
}

// Finished is K3: every mission of the period is complete.
func (r *Rules) Finished(per *Period) bool {
	return len(per.M) > 0 && !slices.ContainsFunc(per.M, func(m Mission) bool { return m.P < r.missID[m.ID].N })
}

// Unlock records the achievements the counters now reach (vOe) and returns them.
func (r *Rules) Unlock(s *State) []Ach {
	var got []Ach
	for _, a := range r.Ach {
		if !slices.Contains(s.A, a.ID) && s.C[a.Counter] >= a.N {
			s.A = append(s.A, a.ID)
			got = append(got, a)
		}
	}
	return got
}

// CodexNeed is Y5: kills of a monster that fill its codex card.
func CodexNeed(boss, elite bool) int {
	switch {
	case boss:
		return 1
	case elite:
		return 10
	}
	return 100
}

// CodexDone is n9: the region's card is full for every monster; need says what each one takes.
func (r *Rules) CodexDone(s *State, zone string, need func(mon string) int) bool {
	set := r.CodexSets[zone]
	return len(set) > 0 && !slices.ContainsFunc(set, func(m string) bool { return s.K[m] < need(m) })
}

// Bonus is Cde: the worn title's bonus plus each finished codex region's, in percent.
func (r *Rules) Bonus(s *State, need func(mon string) int) map[string]float64 {
	out := map[string]float64{}
	add := func(b map[string]float64) {
		for k, v := range b {
			out[k] = float64(int((out[k]+v)*100+0.5)) / 100
		}
	}
	if a := r.ach[s.Ti]; s.Ti != "" && a != nil {
		add(a.Bonus)
	}
	for zone := range r.CodexSets {
		if r.CodexDone(s, zone, need) {
			add(r.CodexBonus[zone])
		}
	}
	return out
}

// Completed is Pde: how many regions' codex is complete.
func (r *Rules) Completed(s *State, need func(mon string) int) int64 {
	n := int64(0)
	for zone := range r.CodexSets {
		if r.CodexDone(s, zone, need) {
			n++
		}
	}
	return n
}
