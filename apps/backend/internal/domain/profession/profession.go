// Package profession is the life rules ported from the client bundle: profession levels and energy,
// the gathering haul, cooking and food buffs, the workshop recipes and the forge. The tables come from
// game.json (Rules, exported by tools/extract-data.mjs); the formulas are small and live here with the
// client function they mirror. Everything is pure: randomness and time are passed in.
package profession

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
)

const (
	MaxLevel    = 50         // tw: profession level cap
	EnergyMax   = 200        // Im: gathering energy per UTC day
	FoodMs      = 30 * 60000 // J$: a dish lasts 30 minutes
	CookCost    = 5          // V$: each of the two ingredients of a dish
	dayMs       = 86_400_000 // N_: the energy day
	PickChance  = 0.5        // uce: a requested forge stat holds with this chance
	ProofStep   = 10         // M9: proofs are offered in tens
	ProofMax    = 20         // S9: bonus cap (percent) and slider length (x ProofStep)
	MaxPicks    = 5          // the forge UI allows at most 5 sub-stats
	WorkshopMax = 99         // Rde: most pieces made in one go
)

// Rarity indexes a forged item can come out as (aw), and each one's smithing rank (lce).
var (
	forgeRarities = [5]int{0, 2, 3, 4, 5}
	forgeRank     = map[int]int{0: 0, 2: 1, 3: 2, 4: 3, 5: 4}
	baseRates     = [5]int{35, 25, 20, 15, 5} // uDe
	rateStep      = [5]int{-1, -1, -1, 2, 1}  // mDe: change per two smithing levels
)

// Mat is a material and an amount: the client writes it [base, qty].
type Mat struct {
	Base string
	Qty  int
}

func (m *Mat) UnmarshalJSON(b []byte) error {
	var v [2]json.RawMessage
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	if err := json.Unmarshal(v[0], &m.Base); err != nil {
		return err
	}
	return json.Unmarshal(v[1], &m.Qty)
}

// Recipe is one workshop recipe (Fde): per x mat make one out, and with add also per x add.mat.
type Recipe struct {
	Mat string `json:"mat"`
	Per int    `json:"per"`
	Out string `json:"out"`
	Add *struct {
		Mat string `json:"mat"`
		Per int    `json:"per"`
	} `json:"add"`
}

// Step is one forge level ($b): its item level, material tier, gold and materials.
type Step struct {
	Step int   `json:"step"`
	Ilvl int   `json:"ilvl"`
	Tier int   `json:"tier"`
	Gold int64 `json:"gold"`
	Mats []Mat `json:"mats"`
}

// Food is one dish kind's buff (Kh): the stat it raises and its value per tier 1..10.
type Food struct {
	Stat string    `json:"stat"`
	V    []float64 `json:"v"`
}

// Rules are the life tables exported from the client.
type Rules struct {
	Empty   json.RawMessage     `json:"empty"`   // fce(): the client's default life object, every sub-object present
	Profs   []string            `json:"profs"`   // G9
	Mats    map[string][]string `json:"mats"`    // ci (TIER_MATS): profession -> material of each tier 1..10
	Recipes map[string]Recipe   `json:"recipes"` // Fde
	Forge   []Step              `json:"forge"`   // $b
	Foods   map[string]Food     `json:"foods"`   // Kh
	Proof   string              `json:"proof"`   // Ap: the item offered to the forge
	Home    HomeRules           `json:"home"`
	Season  SeasonRules         `json:"season"`

	Cosmetics Cosmetics `json:"cosmetics"` // dyes, outfit pieces, aura glows, blessing (cosmetic.go)

	profOf, tierOf map[string]string
	tiers          map[string]int
}

// Init indexes the tables (nw, q2); call once after loading.
func (r *Rules) Init() error {
	if len(r.Profs) == 0 || len(r.Forge) == 0 || len(r.Foods) == 0 || len(r.Empty) == 0 {
		return fmt.Errorf("profession rules: missing tables")
	}
	r.profOf, r.tiers = map[string]string{}, map[string]int{}
	for prof, mats := range r.Mats {
		for i, m := range mats {
			r.profOf[m], r.tiers[m] = prof, i+1
		}
	}
	return nil
}

// ProfOf is the profession that gathers a material (nw), "" when none does.
func (r *Rules) ProfOf(mat string) string { return r.profOf[mat] }

// TierOf is a material's tier (q2), 0 when unknown.
func (r *Rules) TierOf(mat string) int { return r.tiers[mat] }

// Mat is the material of a profession's tier (ci[prof][tier-1]); "" when out of range.
func (r *Rules) Mat(prof string, tier int) string {
	m := r.Mats[prof]
	if tier < 1 || tier > len(m) {
		return ""
	}
	return m[tier-1]
}

// Step finds the forge step of an item level (ice).
func (r *Rules) Step(ilvl int) *Step {
	for i := range r.Forge {
		if r.Forge[i].Ilvl == ilvl {
			return &r.Forge[i]
		}
	}
	return nil
}

func jsRound(v float64) float64 { return math.Floor(v + 0.5) }

// XPToNext is the experience a profession level needs (K$).
func XPToNext(lv int) int { return int(jsRound(40 * math.Pow(float64(lv), 1.5))) }

// AddXP adds experience and levels up while the next level is reached and below the cap.
func AddXP(lv, xp, gain int) (int, int) {
	if lv >= MaxLevel {
		return lv, xp
	}
	xp += gain
	for lv < MaxLevel && xp >= XPToNext(lv) {
		xp -= XPToNext(lv)
		lv++
	}
	return lv, xp
}

// GatherXP is the experience of one gather of a tier (j9).
func GatherXP(tier int) int { return 10*tier*tier + 20 }

// ExtraOre is the bonus ore a mining level adds to one gather (X$).
func ExtraOre(lv int) int { return lv / 15 }

// LevelFor is the profession level a tier needs (qu).
func LevelFor(tier int) int {
	if tier <= 1 {
		return 1
	}
	return 5 * (tier - 1)
}

// EnergyCost is the energy one gather of a tier spends (rx).
func EnergyCost(tier int) int { return 2 * max(1, tier) }

// Day is the UTC day number of a time in ms (N_).
func Day(nowMs int64) int64 { return nowMs / dayMs }

// EnergyLeft is the energy a character has now: what it has if it was last spent today, else a full day (sx).
func EnergyLeft(n int, day, nowMs int64) int {
	if day == Day(nowMs) {
		return n
	}
	return EnergyMax
}

// Haul is the gather multiplier for a profession level and a roll in [0,1) (oDe over H9's chances).
func Haul(lv int, roll float64) int {
	a := float64(lv / 2)
	x2, x3, x4 := a*0.02, a*0.015, a*0.005
	switch {
	case roll < x4:
		return 4
	case roll < x4+x3:
		return 3
	case roll < x4+x3+x2:
		return 2
	}
	return 1
}

// WorkshopMakes is how many pieces a recipe can make from the stock of its materials (Rde).
func (rc Recipe) WorkshopMakes(have func(string) int) int {
	n := min(WorkshopMax, have(rc.Mat)/rc.Per)
	if rc.Add != nil {
		n = min(n, have(rc.Add.Mat)/rc.Add.Per)
	}
	return n
}

var dishRe = regexp.MustCompile(`^dish_([a-z]+)_(\d+)$`)

// Dish parses a dish id (Q$): the kind and tier 1..10.
func (r *Rules) Dish(id string) (kind string, tier int, ok bool) {
	m := dishRe.FindStringSubmatch(id)
	if m == nil {
		return "", 0, false
	}
	tier, _ = strconv.Atoi(m[2])
	if _, known := r.Foods[m[1]]; !known || tier < 1 || tier > len(r.Foods[m[1]].V) {
		return "", 0, false
	}
	return m[1], tier, true
}

// DishID is the item id of a dish (tl).
func DishID(kind string, tier int) string { return fmt.Sprintf("dish_%s_%d", kind, tier) }

// CookCosts is what a dish of a tier takes: 5 herbs and 5 fish of the tier (ox).
func (r *Rules) CookCosts(tier int) []Mat {
	return []Mat{{r.Mat("herbalism", tier), CookCost}, {r.Mat("fishing", tier), CookCost}}
}

// Eaten is an active dish: its tier and when it wears off (ms).
type Eaten struct {
	T     int   `json:"t"`
	Until int64 `json:"until"`
}

// Buff is one stat a dish raises; Mul means v is a percent applied to the stat as 1+v/100.
type Buff struct {
	Stat string
	V    float64
	Mul  bool
}

// Buffs are the effects of every dish still active at now (lDe), in kind order.
func (r *Rules) Buffs(food map[string]Eaten, now int64) []Buff {
	var out []Buff
	kinds := make([]string, 0, len(r.Foods))
	for k := range r.Foods {
		kinds = append(kinds, k)
	}
	slices.Sort(kinds)
	for _, k := range kinds {
		e, ok := food[k]
		if !ok || e.Until <= now || e.T < 1 || e.T > len(r.Foods[k].V) {
			continue
		}
		f := r.Foods[k]
		out = append(out, Buff{Stat: f.Stat, V: f.V[e.T-1], Mul: f.Stat == "moveMul"})
	}
	return out
}

// ForgeRates are the odds (percent, one decimal) of Normal, Rare, Epic, Legendary, Mythic at a smithing level (__).
func ForgeRates(smithLv int) []float64 {
	a := (max(1, smithLv) - 1) / 2
	w := make([]float64, len(baseRates))
	sum := 0.0
	for i := range w {
		w[i] = math.Max(0, float64(baseRates[i]+rateStep[i]*a))
		sum += w[i]
	}
	for i := range w {
		w[i] = jsRound(w[i]/sum*1000) / 10
	}
	return w
}

// WithProofs moves bonus percent into Epic, Legendary and Mythic, taken from Normal then Rare (T9).
func WithProofs(rates []float64, bonus float64) []float64 {
	t := slices.Clone(rates)
	n := 0.0
	for _, i := range []int{2, 3, 4} {
		t[i] += bonus
		n += bonus
	}
	for _, i := range []int{0, 1} {
		s := math.Min(t[i], n)
		t[i] -= s
		n -= s
	}
	if n > 0 {
		sum := 0.0
		for _, v := range t {
			sum += v
		}
		for i := range t {
			t[i] = t[i] / sum * 100
		}
	}
	for i := range t {
		t[i] = jsRound(t[i]*10) / 10
	}
	return t
}

// ProofBonus is the odds bonus (percent) of the proofs offered (zde).
func ProofBonus(proofs int) float64 {
	return float64(min(ProofMax, max(0, proofs)/ProofStep))
}

// PickRarity is the rarity a roll in [0,1) lands on (dDe).
func PickRarity(smithLv int, roll float64, bonus float64) int {
	n := ForgeRates(smithLv)
	if bonus != 0 {
		n = WithProofs(n, bonus)
	}
	cum := 0.0
	for i, v := range n {
		if cum += v; roll*100 < cum {
			return forgeRarities[i]
		}
	}
	return forgeRarities[len(n)-1]
}

// Slots is how many sub-stats a forged rarity carries (eq).
func Slots(rar int) int { return max(1, rar) }

// SmithXP is the smithing experience of forging an item (Z$).
func SmithXP(ilvl, rar int) int {
	return int(jsRound(4 * float64(ilvl) * math.Ceil(float64(ilvl)/20) * (1 + 0.25*float64(forgeRank[rar]))))
}

// PickStats chooses the sub-stats of a forged item (hDe): each requested stat holds with PickChance,
// otherwise its slot rolls a stat that is neither taken nor requested later. kept marks the held picks.
func PickStats(keys, req []string, slots int, rng func() float64) (stats []string, kept []bool) {
	for s := 0; s < slots; s++ {
		o := ""
		if s < len(req) {
			o = req[s]
		}
		if o != "" && !slices.Contains(stats, o) && rng() < PickChance {
			stats, kept = append(stats, o), append(kept, true)
			continue
		}
		var later []string
		if s+1 < len(req) {
			later = req[s+1:]
		}
		pool := filter(keys, func(u string) bool { return u != o && !slices.Contains(stats, u) && !slices.Contains(later, u) })
		if len(pool) == 0 {
			pool = filter(keys, func(u string) bool { return !slices.Contains(stats, u) })
		}
		stats, kept = append(stats, pool[int(math.Floor(rng()*float64(len(pool))))]), append(kept, false)
	}
	return stats, kept
}

func filter(in []string, keep func(string) bool) []string {
	var out []string
	for _, s := range in {
		if keep(s) {
			out = append(out, s)
		}
	}
	return out
}

// Affix is the value of one forged sub-stat (fDe): the stat's base plus its per-level growth, scaled by a
// roll inside the rarity's range, rounded like every item stat.
func Affix(r *item.Rules, stat string, ilvl, rar int, rng func() float64) item.Affix {
	a, rg := r.Aff[stat], r.AffRange[rar]
	v := (a[0] + a[1]*float64(ilvl)) * (rg[0] + (rg[1]-rg[0])*(0.5+0.5*rng()))
	return item.Affix{Stat: stat, Val: r.Round(stat, v)}
}

// ValidPicks reports whether req is 1..MaxPicks distinct known gear stats.
func ValidPicks(keys, req []string) bool {
	if len(req) < 1 || len(req) > MaxPicks {
		return false
	}
	for i, s := range req {
		if !slices.Contains(keys, s) || slices.Contains(req[:i], s) {
			return false
		}
	}
	return true
}

// Forgeable lists what a job may forge (aq): equipment that is not unique and fits the job.
func Forgeable(r *item.Rules, base, job string) bool {
	d := r.Def(base)
	if d == nil || d.Kind != "equip" || d.Unique != nil {
		return false
	}
	if d.Job != "" {
		return d.Job == job
	}
	return d.Jobs == nil || slices.Contains(d.Jobs, job)
}

// ZoneTier is the material tier of a zone from its minimum level: one tier per 20 levels, up to 10 (A_, V2).
func ZoneTier(minLevel int) int { return min(10, 1+max(0, minLevel)/20) }
