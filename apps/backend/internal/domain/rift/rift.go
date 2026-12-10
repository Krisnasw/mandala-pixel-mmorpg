// Package rift holds the rules of the Endless Rift (weekly floors) and the Daily Rift (15 waves a day), ported
// from the client's rift module (RIFT_* exports) and its Daily Rift constants. Data (floor table, monster
// lists, constants) comes from game.json "rift" (tools/extract-data.mjs); pure: no I/O, no clock.
package rift

import (
	"encoding/json"
	"math"
	"slices"
)

// Stack is a base id and a quantity, written [base, qty] in the client's tables.
type Stack struct {
	Base string
	Qty  int
}

func (s *Stack) UnmarshalJSON(b []byte) error {
	var a [2]json.RawMessage
	if err := json.Unmarshal(b, &a); err != nil {
		return err
	}
	if err := json.Unmarshal(a[0], &s.Base); err != nil {
		return err
	}
	return json.Unmarshal(a[1], &s.Qty)
}

// Floor is one floor of the tower: the level of its monsters, the guardian it brings (0 none, else the
// tenth floor it belongs to), its Soul Essence, the guardian's strength and the monster types (eLe).
type Floor struct {
	Lv    int      `json:"lv"`
	G     int      `json:"g"`
	Ess   int      `json:"ess"`
	Types []string `json:"types"`
	Mul   struct {
		HP  float64 `json:"hp"`
		Atk float64 `json:"atk"`
		Def float64 `json:"def"`
	} `json:"mul"`
}

// Reward is gold and items.
type Reward struct {
	Gold  int64   `json:"gold"`
	Items []Stack `json:"items"`
}

// Drift is the Daily Rift's constants.
type Drift struct {
	MinLevel  int      `json:"minLevel"`  // Sp
	Waves     int      `json:"waves"`     // xl
	WaveMs    int64    `json:"waveMs"`    // dOe
	SwiftMs   int64    `json:"swiftMs"`   // hde
	BossEvery int      `json:"bossEvery"` // cOe
	Group     int      `json:"group"`     // sp: waves per EXP and gold milestone
	Mods      []string `json:"mods"`      // the modifiers, in the client's order
	Top       []Reward `json:"top"`       // bde: extra for the top three of the day
}

// Rules is the whole module.
type Rules struct {
	MinLevel   int      `json:"minLevel"`   // Jb
	TopFloor   int      `json:"topFloor"`   // so
	FloorMs    int64    `json:"floorMs"`    // xV
	BreakMs    int64    `json:"breakMs"`    // YIe
	Top        int      `json:"top"`        // XIe: rows of the weekly ladder
	PartyMax   int      `json:"partyMax"`   // J_
	Checkpoint int      `json:"checkpoint"` // the skip step
	BossEvery  int      `json:"bossEvery"`  // cO
	Types      []string `json:"types"`      // QIe: ordinary monsters a floor may use
	Bosses     []string `json:"bosses"`     // ZIe: guardians
	Floors     []Floor  `json:"floors"`     // 1..TopFloor
	Gold       struct {
		Lo, Hi, Mul float64
	} `json:"gold"` // the normal monster's gold range and the global gold multiplier (H5, x3)
	Drift Drift `json:"drift"`
}

// jsRound is JavaScript's Math.round (halves go up).
func jsRound(x float64) float64 { return math.Floor(x + 0.5) }

// Week is the client's Q0: weeks run Monday to Sunday UTC.
func Week(nowMs int64) int64 { return (nowMs/86_400_000 + 3) / 7 }

// WeekEnd is when the week of nowMs ends (the client's Tna).
func WeekEnd(nowMs int64) int64 { return (Week(nowMs)+1)*7*86_400_000 - 3*86_400_000 }

// Day is the UTC day number.
func Day(nowMs int64) int64 { return nowMs / 86_400_000 }

// Floor returns floor f (1-based), nil outside the tower.
func (r *Rules) Floor(f int) *Floor {
	if f < 1 || f > len(r.Floors) {
		return nil
	}
	return &r.Floors[f-1]
}

// Boss is whether floor f has a guardian (hO).
func (r *Rules) Boss(f int) bool { return f > 0 && f%r.BossEvery == 0 }

// Count is how many ordinary monsters a floor holds for a party of that size (MV).
func Count(floor, party int) int {
	return min(16, 4+min(floor, 36)/3+2*max(0, party-1))
}

// ArmMat is the armament material a tenth floor pays (ok).
func ArmMat(f int) string {
	switch {
	case f >= 140:
		return "arm_relic"
	case f >= 70:
		return "arm_core"
	}
	return "arm_shard"
}

// SkipFloor is the highest checkpoint at or below a record (_V).
func (r *Rules) SkipFloor(rec int) int {
	return max(0, min(r.TopFloor, rec)) / r.Checkpoint * r.Checkpoint
}

// bit reads and sets floor n (1-based) in a hex string, four floors per digit (Z_, rLe).
func bit(s string, n, limit int) bool {
	if n < 1 || n > limit {
		return false
	}
	i := (n - 1) >> 2
	if i >= len(s) {
		return false
	}
	return hexVal(s[i])&(1<<((n-1)&3)) != 0
}

func hexVal(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	}
	return 0
}

func setBit(s string, n, limit int) string {
	if n < 1 || n > limit {
		return s
	}
	i := (n - 1) >> 2
	for len(s) <= i {
		s += "0"
	}
	return s[:i] + string("0123456789abcdef"[hexVal(s[i])|1<<((n-1)&3)]) + s[i+1:]
}

// Paid is whether floor n was paid this week (Z_).
func (r *Rules) Paid(paid string, n int) bool { return bit(paid, n, r.TopFloor) }

// MarkPaid sets floor n in the paid string (rLe).
func (r *Rules) MarkPaid(paid string, n int) string { return setBit(paid, n, r.TopFloor) }

// PaidCount is how many floors the string marks (eA).
func (r *Rules) PaidCount(paid string) int {
	c := 0
	for n := 1; n <= r.TopFloor; n++ {
		if r.Paid(paid, n) {
			c++
		}
	}
	return c
}

// Unpaid lists the floors 1..upto not yet paid (AV).
func (r *Rules) Unpaid(paid string, upto int) []int {
	var out []int
	for n := 1; n <= min(r.TopFloor, max(0, upto)); n++ {
		if !r.Paid(paid, n) {
			out = append(out, n)
		}
	}
	return out
}

// Milestones is how many EXP and gold milestones the tower has (five floors each).
func (r *Rules) Milestones() int { return r.TopFloor / r.Drift.Group }

// MilestoneDone reads milestone k (1-based) in a hex string (f_e).
func (r *Rules) MilestoneDone(ms string, k int) bool { return bit(ms, k, r.Milestones()) }

// MarkMilestone sets milestone k.
func (r *Rules) MarkMilestone(ms string, k int) string { return setBit(ms, k, r.Milestones()) }

func j3(l float64) float64 { return jsRound(8 * math.Pow(l, 1.2)) }

// levelMul is the client's $4: monsters of higher levels pay a little more.
func levelMul(l int) float64 {
	return jsRound((1+0.35*math.Max(0, math.Min(1, float64(l-5)/85)))*1000) / 1000
}

// fade is the client's qR: a monster far below the player pays less, none from 30 levels below.
func fade(player, monster int) float64 {
	d := float64(player - monster)
	if d <= 2 {
		return 1
	}
	return math.Max(0, jsRound((30-d)/28*1000)/1000)
}

// goldPer is the gold of one ordinary monster of a level (Nre).
func (r *Rules) goldPer(l int) float64 {
	return (r.Gold.Lo + r.Gold.Hi) / 2 * float64(max(1, l)) * r.Gold.Mul * levelMul(l)
}

// expPer is the EXP of one ordinary monster of a level for a player of a level (u_e).
func expPer(monster, player int) float64 {
	return j3(float64(max(1, monster))) * levelMul(monster) * fade(player, monster)
}

// FloorExp is the EXP of clearing floor f at a player level (TV): a guardian floor pays four times.
func (r *Rules) FloorExp(f, level int) float64 {
	lv := r.Floors[f-1].Lv
	e := jsRound(3*j3(float64(max(1, min(level, lv))))) * (1 + float64(min(f, 100))*0.06)
	if r.Boss(f) {
		e *= 4
	}
	return jsRound(e)
}

// Milestone is the EXP and gold of climbing floors 5(k-1)+1..5k (d_e); skipped floors pay none.
func (r *Rules) Milestone(k, level int) (exp, gold int64) {
	g := r.Drift.Group
	if k < 1 || k > r.Milestones() {
		return 0, 0
	}
	var e, gd float64
	for f := (k-1)*g + 1; f <= k*g; f++ {
		e += r.FloorExp(f, level)
		n := 0
		switch {
		case r.Boss(f) && f%10 == 0:
			n = 10
		case r.Boss(f):
			n = 5
		default:
			n = Count(f, 1)
		}
		gd += float64(n) * r.goldPer(r.Floors[f-1].Lv)
	}
	return int64(jsRound(e)), int64(jsRound(gd))
}

// ---- Daily Rift ----

// WaveLevel is the level of the monsters of a wave for a player level (fde).
func WaveLevel(level, wave int) int {
	return max(1, min(220, int(jsRound(float64(level)-3+float64(wave)*0.7))))
}

// DriftBoss is whether a wave is a boss wave (a$).
func (r *Rules) DriftBoss(wave int) bool { return wave%r.Drift.BossEvery == 0 }

// WaveCount is how many monsters a wave holds under the day's modifiers (pde); a boss wave has one.
func (r *Rules) WaveCount(wave int, mods []string) int {
	if r.DriftBoss(wave) {
		return 1
	}
	n := 4 + wave/3
	if slices.Contains(mods, "horde") {
		n += 2
	}
	return min(12, n)
}

// WaveMs is the time to clear one wave (t$).
func (r *Rules) WaveMs(mods []string) int64 {
	if slices.Contains(mods, "swift") {
		return r.Drift.SwiftMs
	}
	return r.Drift.WaveMs
}

// DriftMilestones is the number of EXP and gold milestones of a run (OF).
func (r *Rules) DriftMilestones() int { return r.Drift.Waves / r.Drift.Group }

// DriftMilestone is the EXP and gold of waves 5(k-1)+1..5k (c_e); a boss wave counts as ten monsters.
func (r *Rules) DriftMilestone(k, level int, mods []string) (exp, gold int64) {
	g := r.Drift.Group
	if k < 1 || k > r.DriftMilestones() {
		return 0, 0
	}
	var e, gd float64
	for w := (k-1)*g + 1; w <= k*g; w++ {
		lv := WaveLevel(level, w)
		n := 10
		if !r.DriftBoss(w) {
			n = r.WaveCount(w, mods)
		}
		e += float64(n) * expPer(lv, level)
		gd += float64(n) * r.goldPer(lv)
	}
	return int64(jsRound(e)), int64(jsRound(gd))
}

// DriftPay is what the waves cleared pay when the run ends (gde).
func (r *Rules) DriftPay(waves, level int) Reward {
	t := max(0, min(r.Drift.Waves, waves))
	n := max(1, level)
	if t == 0 {
		return Reward{Items: []Stack{}}
	}
	third := max(1, t*2/3)
	items := []Stack{{"upgrade_stone", third}, {"soul_essence", third}}
	if t >= 10 {
		items = append(items, Stack{"scroll_random", 1})
	}
	if n >= 30 && t >= 5 {
		items = append(items, Stack{"arm_shard", t / 5})
	}
	if t >= r.Drift.Waves && n >= 60 {
		core := 1
		if n >= 100 {
			core = 2
		}
		items = append(items, Stack{"arm_core", core})
	}
	return Reward{Gold: int64(8 * n * t), Items: items}
}

// Nearest returns the n entries of list whose level (by lvl) is closest to level, in list order on ties
// (the client's b0e: a stable sort of a copy).
func Nearest(list []string, lvl func(string) int, level, n int) []string {
	out := slices.Clone(list)
	slices.SortStableFunc(out, func(a, b string) int {
		return int(math.Abs(float64(lvl(a)-level)) - math.Abs(float64(lvl(b)-level)))
	})
	return out[:min(n, len(out))]
}

// Mods are the two modifiers of a day, the same for everyone.
func (r *Rules) Mods(day int64) []string {
	n := int64(len(r.Drift.Mods))
	if n < 2 {
		return slices.Clone(r.Drift.Mods)
	}
	a := day % n
	b := (a + 1 + (day/n)%(n-1)) % n
	return []string{r.Drift.Mods[a], r.Drift.Mods[b]}
}
