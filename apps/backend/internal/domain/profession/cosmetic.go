package profession

import (
	"math"
	"slices"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
)

// Cosmetics are the looks tables of the life panel: dyes (Vu), boss outfit pieces (bT), aura glows (Lm) and
// the Blessing of Eldoria (Gd).
type Cosmetics struct {
	Dyes   []Dye               `json:"dyes"`
	Pieces []Piece             `json:"pieces"`
	Auras  map[string]AuraSkin `json:"auras"`
	Bless  Bless               `json:"bless"`
	Boss   map[string]string   `json:"bossFamily"` // Pla: boss id -> outfit family it drops
}

type Dye struct {
	ID   string `json:"id"`
	Gold int64  `json:"gold"` // sold by merchants for gold, or...
	AP   int64  `json:"ap"`   // ...for activity points (rare dyes)
}

type Piece struct {
	ID     string `json:"id"`
	Slot   string `json:"slot"`
	Family string `json:"family"`
	Name   string `json:"name"`
}

type AuraSkin struct {
	Price int64 `json:"price"` // 0: not for sale
}

type Bless struct {
	Cost int64   `json:"cost"` // activity points
	Ms   int64   `json:"ms"`   // time one purchase adds
	Cap  int64   `json:"cap"`
	Exp  float64 `json:"exp"` // bonus fractions
	Gold float64 `json:"gold"`
	Drop float64 `json:"drop"`
}

// BlessFullMs is the client's ode: a blessing within this of the cap counts as full.
const BlessFullMs = 60_000

// DyeIndex is the 1-based index the appearance stores (the client's dle); 0 for none.
func (c *Cosmetics) DyeIndex(id string) int {
	return slices.IndexFunc(c.Dyes, func(d Dye) bool { return d.ID == id }) + 1
}

// PieceIndex is the 1-based index the appearance stores (the client's bT position); 0 for none.
func (c *Cosmetics) PieceIndex(id string) int {
	return slices.IndexFunc(c.Pieces, func(p Piece) bool { return p.ID == id }) + 1
}

// Extend is the blessing after buying once more (the client's ide): the time it becomes, what the cap
// swallows, and whether it is already full.
func (b Bless) Extend(left int64) (after, lost int64, full bool) {
	after = min(b.Cap, left+b.Ms)
	return after, left + b.Ms - after, left >= b.Cap-BlessFullMs
}

// Reroll limits and prices (Lb, oOe, QB, XU).
const (
	RerollMax    = 5
	rerollApBase = 100
	RerollLockAP = 200
	rerollGrowth = 1.25
)

// RerollCost is the gold and activity points of the next reroll with `locks` sub-stats locked (the client's
// rde): gold grows by a quarter per reroll already done.
func RerollCost(ilvl, done, locks int) (gold int64, ap int64) {
	a := max(1, ilvl)
	g := 10000.0
	if a > 10 {
		g = 100000 * float64((a+9)/10-1)
	}
	gold = int64(math.Floor(g*math.Pow(rerollGrowth, float64(max(0, done))) + 0.5))
	return gold, int64(rerollApBase*((a+9)/10) + RerollLockAP*max(0, locks))
}

// RerollLocks checks the locks the way the client's sde does; "" when the reroll may go ahead.
func RerollLocks(it item.Item, locks []int) string {
	if len(it.Aff) == 0 {
		return "This item has no sub-stats to reroll"
	}
	if it.RR >= RerollMax {
		return "This item has been rerolled 5 times, the most it can be"
	}
	for i, l := range locks {
		if l < 0 || l >= len(it.Aff) || slices.Contains(locks[:i], l) {
			return "Invalid locks"
		}
	}
	if len(locks) >= len(it.Aff) {
		return "At least one sub-stat must stay unlocked"
	}
	return ""
}

// Reroll rolls the unlocked sub-stats again as a fresh drop of this item level and rarity would: any stat
// not locked, none twice (the client's y3 loop).
func Reroll(r *item.Rules, it item.Item, locks []int, rng item.Rand) item.Item {
	kept := map[string]bool{}
	for _, l := range locks {
		kept[it.Aff[l].Stat] = true
	}
	var pool []string
	for _, s := range r.StatKeys {
		if !kept[s] {
			pool = append(pool, s)
		}
	}
	lo, hi := r.AffRange[it.Rar][0], r.AffRange[it.Rar][1]
	aff := slices.Clone(it.Aff)
	for i := range aff {
		if slices.Contains(locks, i) {
			continue
		}
		j := int(math.Floor(rng.Float64() * float64(len(pool))))
		stat := pool[j]
		pool = slices.Delete(pool, j, j+1)
		a := r.Aff[stat]
		aff[i] = item.Affix{Stat: stat, Val: r.Round(stat, (a[0]+a[1]*float64(it.Ilvl))*(lo+rng.Float64()*(hi-lo)))}
	}
	it.Aff, it.RR = aff, it.RR+1
	return it
}
