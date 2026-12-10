// Package journal is the player journal ported from the client bundle: daily, weekly and monthly missions
// with their chests, the login streak, counters and achievements, the codex, the weekly guild goals, the
// guild daily missions and the omen of the day. Tables come from game.json ("journal"); the client function
// each piece mirrors is named in a comment. Pure: time and randomness are passed in.
package journal

import (
	"encoding/json"
	"math"
	"slices"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
)

const dayMs = 86_400_000 // jd

var Periods = [3]string{"daily", "weekly", "monthly"} // Rb

// Kind is one mission kind (jb): the targets by period, its reward weight and what it needs.
type Kind struct {
	Kind  string  `json:"kind"`
	N     [3]int  `json:"n"`
	W     float64 `json:"w"`
	Item  string  `json:"item"`
	Lv    int     `json:"lv"`
	Need  string  `json:"need"`
	Group string  `json:"group"`
	Hard  bool    `json:"hard"`
}

type Ach struct {
	ID      string             `json:"id"`
	Name    string             `json:"name"`
	Counter string             `json:"counter"`
	N       int64              `json:"n"`
	Bonus   map[string]float64 `json:"bonus"` // set when the achievement unlocks a title
}

type Tier struct {
	Tier  int    `json:"tier"`
	Diff  string `json:"diff"`
	Level int    `json:"level"`
}

// LoginItem is the client's [base, qty] pair.
type LoginItem struct {
	Base string
	Qty  int
}

func (l *LoginItem) UnmarshalJSON(b []byte) error {
	var a [2]json.RawMessage
	if err := json.Unmarshal(b, &a); err != nil {
		return err
	}
	if err := json.Unmarshal(a[0], &l.Base); err != nil {
		return err
	}
	return json.Unmarshal(a[1], &l.Qty)
}

type LoginReward struct {
	Gold  int         `json:"gold"`
	Items []LoginItem `json:"items"`
}

// Goal is a weekly guild goal (T0e).
type Goal struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	N    int    `json:"n"`
	Text string `json:"text"`
}

// GuildMission is a guild daily mission (Qz).
type GuildMission struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"`
	N     int    `json:"n"`
	Name  string `json:"name"`
	Group string `json:"group"`
	Hard  bool   `json:"hard"`
}

type Omen struct {
	ID   string `json:"id"`
	When string `json:"when"` // always, night or day
}

// Rules is game.json's "journal" table set.
type Rules struct {
	Kinds       []Kind         `json:"kinds"`
	Per         map[string]int `json:"per"`    // J5: missions offered per period
	Gold        map[string]int `json:"gold"`   // Nde
	Stones      map[string]int `json:"stones"` // Ede
	Exp         map[string]int `json:"exp"`    // Mme
	Tiers       []Tier         `json:"tiers"`  // cb
	Login       []LoginReward  `json:"login"`  // V3
	Ach         []Ach          `json:"ach"`
	Counters    []string       `json:"counters"`
	MaxCounters []string       `json:"maxCounters"` // counters that keep the highest value, not a sum
	GoalPool    []Goal         `json:"goalPool"`
	GoalReward  struct {
		GuildExp int64 `json:"guildExp"`
		Gold     int64 `json:"gold"`
		Stones   int   `json:"stones"`
	} `json:"goalReward"`
	GoalsPerWeek int                           `json:"goalsPerWeek"`
	GMPool       []GuildMission                `json:"gmPool"`
	GMPerDay     int                           `json:"gmPerDay"`
	GMPoints     int                           `json:"gmPoints"`
	Entries      int                           `json:"entries"` // Dm: dungeon instance entries per UTC day
	CodexSets    map[string][]string           `json:"codexSets"`
	CodexBonus   map[string]map[string]float64 `json:"codexBonus"`
	Omens        []Omen                        `json:"omens"`
	OmenFx       map[string]float64            `json:"omenFx"`

	kind   map[string]*Kind
	ach    map[string]*Ach
	missID map[string]MissionDef
}

// MissionDef is one offered mission (n$): "d_kill", its kind, period and target.
type MissionDef struct {
	ID, Kind, Period string
	N                int
}

func (r *Rules) UnmarshalJSON(b []byte) error {
	type plain Rules
	if err := json.Unmarshal(b, (*plain)(r)); err != nil {
		return err
	}
	r.kind, r.ach, r.missID = map[string]*Kind{}, map[string]*Ach{}, map[string]MissionDef{}
	for i := range r.Kinds {
		k := &r.Kinds[i]
		r.kind[k.Kind] = k
		for pi, p := range Periods {
			if k.N[pi] > 0 {
				id := p[:1] + "_" + k.Kind
				r.missID[id] = MissionDef{ID: id, Kind: k.Kind, Period: p, N: k.N[pi]}
			}
		}
	}
	for i := range r.Ach {
		r.ach[r.Ach[i].ID] = &r.Ach[i]
	}
	return nil
}

func (r *Rules) Mission(id string) (MissionDef, bool) { m, ok := r.missID[id]; return m, ok }
func (r *Rules) Achievement(id string) *Ach           { return r.ach[id] }

// Day is the client's Wl; Week its Ec (weeks run Monday to Sunday UTC); Month its s9.
func Day(ms int64) int64  { return ms / dayMs }
func Week(ms int64) int64 { return (Day(ms) + 3) / 7 }
func Month(ms int64) int64 {
	t := time.UnixMilli(ms).UTC()
	return int64(t.Year()*12 + int(t.Month()) - 1)
}

// PeriodOf is Mde: the index of the period now falls in.
func PeriodOf(period string, ms int64) int64 {
	switch period {
	case "daily":
		return Day(ms)
	case "weekly":
		return Week(ms)
	}
	return Month(ms)
}

// PeriodEnd is l_: when the period with this index ends.
func PeriodEnd(period string, at int64) int64 {
	switch period {
	case "daily":
		return (at + 1) * dayMs
	case "weekly":
		return ((at+1)*7 - 3) * dayMs
	}
	return time.Date(int(at+1)/12, time.Month((at+1)%12+1), 1, 0, 0, 0, 0, time.UTC).UnixMilli()
}

// lcg is the client's small generator: n = n*1664525 + 1013904223 (mod 2^32), scaled to [0,1).
type lcg uint32

func (n *lcg) next() float64 {
	*n = *n*1664525 + 1013904223
	return float64(*n) / 4294967296
}

// pick is the shared selection of i$ and Zz: draw until count entries stand, never two of a group nor two hard.
func pick[T any](pool []T, count int, rnd func() float64, group func(T) string, hard func(T) bool) []T {
	pool, out, seen, anyHard := slices.Clone(pool), []T{}, map[string]bool{}, false
	for len(out) < count && len(pool) > 0 {
		i := int(math.Floor(rnd() * float64(len(pool))))
		u := pool[i]
		pool = slices.Delete(pool, i, i+1)
		if g := group(u); g != "" && seen[g] || hard(u) && anyHard {
			continue
		}
		if g := group(u); g != "" {
			seen[g] = true
		}
		anyHard = anyHard || hard(u)
		out = append(out, u)
	}
	return out
}

// Missions is dailyMissions, weeklyMissions or monthlyMissions (i$): the ids offered for period index at.
// offered says whether a kind may be drawn (the client's Sde on the player, plus what this server can count).
func (r *Rules) Missions(period string, at int64, offered func(Kind) bool) []string {
	seedMul := map[string][2]int64{"daily": {7, 1}, "weekly": {13, 5}, "monthly": {31, 11}}[period]
	seed := lcg(uint32(uint64(at*seedMul[0]+seedMul[1]) * 2654435761))
	pi := slices.Index(Periods[:], period)
	var pool []MissionDef
	for _, k := range r.Kinds {
		if k.N[pi] > 0 && offered(k) {
			pool = append(pool, r.missID[period[:1]+"_"+k.Kind])
		}
	}
	got := pick(pool, r.Per[period], seed.next,
		func(m MissionDef) string { return r.kind[m.Kind].Group }, func(m MissionDef) bool { return r.kind[m.Kind].Hard })
	ids := make([]string, len(got))
	for i, m := range got {
		ids[i] = m.ID
	}
	return ids
}

// Reward is gold, experience and items.
type Reward struct {
	Gold  int64
	Exp   int64
	Items []item.Item
}

func rnd(x float64) float64 { return math.Floor(x + 0.5) } // JavaScript's Math.round

func stack(base string, qty int) item.Item {
	return item.Item{Base: base, Ilvl: 1, Aff: []item.Affix{}, Qty: qty}
}

// armItems is t9: armament materials, from level 30.
func armItems(period string, level int) []item.Item {
	switch {
	case level < 30:
		return nil
	case period == "daily":
		return []item.Item{stack("arm_shard", 1)}
	case period == "weekly" && level >= 60:
		return []item.Item{stack("arm_core", 1)}
	case period == "weekly":
		return []item.Item{stack("arm_shard", 3)}
	case level >= 100:
		return []item.Item{stack("arm_relic", 1)}
	case level >= 60:
		return []item.Item{stack("arm_core", 3)}
	}
	return []item.Item{stack("arm_shard", 8)}
}

// EssenceTier is i9: the essence tier a level has reached, 0 below level 25.
func (r *Rules) EssenceTier(level int) int {
	if level < 25 {
		return 0
	}
	t := 1
	for _, c := range r.Tiers {
		if level >= c.Level && (c.Diff == "nightmare" || level >= 50) {
			t = c.Tier
		}
	}
	return t
}

func expCurve(level int) float64 { return rnd(8 * math.Pow(float64(max(1, level)), 1.2)) } // j3

// MissionReward is u_: what a finished mission of a kind pays at a level.
func (r *Rules) MissionReward(period string, level int, kind string) Reward {
	k := r.kind[kind]
	rw := Reward{Gold: int64(rnd(float64(r.Gold[period]) * k.W * float64(level))), Exp: int64(rnd(float64(r.Exp[period]) * expCurve(level)))}
	arm, tier := armItems(period, level), r.EssenceTier(level)
	rw.Items = []item.Item{stack(item.StoneItem, r.Stones[period])}
	switch {
	case k.Item == "scroll" && period == "daily":
		rw.Items = []item.Item{stack("scroll_random", 1)}
	case k.Item == "scroll":
		rw.Items = []item.Item{stack("scroll_advanced", map[string]int{"weekly": 1, "monthly": 2}[period])}
	case k.Item == "essence" && period != "daily" && tier > 0:
		rw.Items = []item.Item{stack("essence_"+itoa(tier), map[string]int{"weekly": 1, "monthly": 2}[period])}
	case (k.Item == "arm" || k.Item == "essence") && len(arm) > 0:
		rw.Items = arm
	}
	return rw
}

// ChestReward is m_: the chest for finishing every mission of a period.
func (r *Rules) ChestReward(period string, level int) Reward {
	switch period {
	case "daily":
		items := []item.Item{stack(item.StoneItem, 3)}
		if level >= 30 {
			items = append(items, stack("arm_shard", 1))
		}
		return Reward{Gold: int64(40 * level), Items: items}
	case "weekly":
		return Reward{Gold: int64(350 * level), Items: append([]item.Item{stack(item.StoneItem, 6), stack("scroll_advanced", 1)}, armItems("weekly", level)...)}
	}
	items := append([]item.Item{stack(item.StoneItem, 15), stack("scroll_rare", 1)}, armItems("monthly", level)...)
	if t := r.EssenceTier(level); t > 0 {
		items = append(items, stack("essence_"+itoa(t), 3))
	}
	return Reward{Gold: int64(1500 * level), Items: items}
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

// LoginGold is l$: the gold of streak day i (0-based) at a level.
func (r *Rules) LoginGold(i, level int) int64 {
	return int64(rnd(float64(r.Login[i].Gold) * (1 + float64(level)/20)))
}

// WeeklyGoals is yLe: the guild's goals of a week. The client sorts three kinds with a coin-flip
// comparator, so the order below replays V8's binary-insertion sort, comparator call for call.
func (r *Rules) WeeklyGoals(guild, week int64) []Goal {
	// JavaScript multiplies in doubles: past 2^53 the product is rounded, which the second generator reaches.
	n := uint32(uint64(float64(guild)*2654435761 + float64(week)*40503)) // < 2^53 for real ids
	next := func() uint32 {
		f := float64(float64(n)*1103515245) + 12345
		n = uint32(uint64(math.Mod(f, 4294967296)))
		return n >> 8
	}
	kinds := []string{"kills", "dungeons", "quests", "bosses"}
	cmp := func() float64 { return float64(next()&1) - 0.5 }
	kinds = v8Sort(kinds, cmp)
	out := []Goal{}
	for _, k := range kinds[:min(r.GoalsPerWeek, len(kinds))] {
		var of []Goal
		for _, g := range r.GoalPool {
			if g.Kind == k {
				of = append(of, g)
			}
		}
		out = append(out, of[int(next())%len(of)])
	}
	return out
}

// v8Sort sorts a short array like V8's Array.prototype.sort (plain binary insertion, checked against the
// bundle's own answers), so a comparator with side effects is called in the same order as the client's.
// The comparator takes no operands: the client's ignores them.
func v8Sort[T any](a []T, cmp func() float64) []T {
	a = slices.Clone(a)
	for start := 1; start < len(a); start++ {
		pivot, l, h := a[start], 0, start
		for l < h {
			mid := l + (h-l)>>1
			if cmp() < 0 { // cmp(pivot, a[mid])
				h = mid
			} else {
				l = mid + 1
			}
		}
		copy(a[l+1:start+1], a[l:start])
		a[l] = pivot
	}
	return a
}

// GuildMissions is Zz: the guild's daily missions for a day.
func (r *Rules) GuildMissions(guild, day int64) []GuildMission {
	seed := lcg(uint32(guild*2654435761) ^ uint32(day*40503+17))
	return pick(r.GMPool, r.GMPerDay, seed.next,
		func(m GuildMission) string { return m.Group }, func(m GuildMission) bool { return m.Hard })
}

// OmenAt is r8e: the omen of the UTC day containing ms. Each block of len(omens) days plays every omen once
// in a shuffled order, and a block never starts with the omen that ended the last one (caa, ZSe).
func (r *Rules) OmenAt(ms int64) Omen {
	n, d := int64(len(r.Omens)), Day(ms)
	blk := d / n
	perm := r.omenOrder(blk)
	if perm[0] == r.omenOrder(blk - 1)[n-1] {
		perm[0], perm[1] = perm[1], perm[0]
	}
	return r.Omens[perm[d-blk*n]]
}

func mix(e int32) uint32 { // QSe
	e = e ^ 61 ^ int32(uint32(e)>>16)
	e *= 9
	e ^= int32(uint32(e) >> 4)
	e *= 668265261
	return uint32(e ^ int32(uint32(e)>>15))
}

func (r *Rules) omenOrder(block int64) []int {
	n := len(r.Omens)
	t := make([]int, n)
	for i := range t {
		t[i] = i
	}
	h := mix(int32(uint32(block*7919 + 17)))
	for i := n - 1; i > 0; i-- {
		h = mix(int32(h + uint32(i)))
		s := int(h % uint32(i+1))
		t[i], t[s] = t[s], t[i]
	}
	return t
}

// NextOmen is n8e: when the current omen ends.
func NextOmen(ms int64) int64 { return (Day(ms) + 1) * dayMs }

// IsNight is Y_: the world clock is wall time on a one-hour cycle, dark in the first and last fifth.
func IsNight(ms int64) bool {
	const hour = 3_600_000
	f := float64((ms%hour+hour)%hour) / hour
	return f >= 0.8 || f < 0.2
}

// Active is jne/YS: whether the omen's effect is in force at ms.
func (o Omen) Active(ms int64) bool { return o.When == "always" || (o.When == "night") == IsNight(ms) }
