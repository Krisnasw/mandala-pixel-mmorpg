// Package market is the auction house's pure rules, ported from the client bundle so the server's price
// limits are the ones the client shows: the item tier (Rq), the minimum price (Wq, zq), the highest price
// (MRe, bke), the rarity flag (sL), the category (eV) and the market tax (bx). data/testdata/client_vectors.json
// holds the client's own answers ("market"), and the tests replay them.
package market

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/profession"
)

const (
	MaxListings = 20          // the client's z_
	PageSize    = 30          // the client's $_
	TaxPct      = 20          // the client's H_: market tax on a sale
	FeePct      = 0           // listing fee: the client's rates ship with no fee
	CeilMult    = 20          // y1.ceilMult: the highest price is this many times the minimum
	MaxPrice    = 100_000_000 // the client's U_
	MaxTier     = 10          // the client's uIe
	NameMax     = 40          // longest search text
	HistoryRows = 50
	FairSales   = 20 // sales that make up a fair-price average
)

// Hours a listing may last (the client's aV).
var Hours = []int{12, 24, 48}

// Sorts the search knows (the client's rV).
var Sorts = []string{"price_asc", "price_desc", "newest", "ending"}

var (
	tierPrice = [...]float64{0, 1, 4, 10, 30, 75, 150, 300, 500, 800, 1200}                                    // mIe: minimum price per tier
	rarMul    = [...]float64{1, 1.5, 2, 3, 5, 8, 14}                                                           // Fq: equipment rarity multiplier
	tierCeil  = [...]float64{0, 2000, 8000, 25000, 75000, 200000, 500000, 1000000, 2000000, 5000000, 10000000} // xRe
	priceStep = [...]float64{20, 60, 200, 600, 1500, 4000, 10000, 30000, 100000}                               // dIe: tier of an unlisted item by its price
	dishTier  = regexp.MustCompile(`^dish_[a-z]+_(\d+)$`)
)

// Rarity thresholds of the client's sL: Epic (Ez), Divine (Tc), and Legendary at item level 50 (bRe, gRe).
const (
	rarEpic, rarDivine, rarLegendary, legendaryIlvl = 5, 6, 4, 50
	petTier, soulStage                              = 2, 3
)

// Rules prices items from the catalog and the gathering tiers.
type Rules struct {
	items *item.Rules
	life  *profession.Rules
	fly   map[string]bool
}

func New(items *item.Rules, life *profession.Rules) *Rules {
	r := &Rules{items: items, life: life, fly: map[string]bool{}}
	for _, ref := range items.MountFly {
		r.fly[ref] = true
	}
	return r
}

func clampTier(n int) int { return max(1, min(MaxTier, n)) } // Q9

// Tier is the client's Rq: equipment by item level, gathered materials by their node tier, dishes by their
// number, everything else by how its catalog price compares to the price steps.
// shortcut: sigils carry no stage in the backend's items, so they count as stage 1 (tier 4).
func (r *Rules) Tier(it item.Item) int {
	d := r.items.Def(it.Base)
	if d == nil {
		return 1
	}
	if d.Kind == "equip" {
		return clampTier(1 + max(0, it.Ilvl)/20)
	}
	if t := r.life.TierOf(d.ID); t > 0 {
		return t
	}
	if m := dishTier.FindStringSubmatch(d.ID); m != nil {
		n, _ := strconv.Atoi(m[1])
		return clampTier(min(10, n))
	}
	if d.Kind == "sigil" {
		return clampTier(1 + 3)
	}
	n := 0
	for _, step := range priceStep {
		if d.Price >= step {
			n++
		}
	}
	return clampTier(1 + n)
}

func (r *Rules) rarityMul(it item.Item, d *item.Def) float64 {
	if d.Kind == "equip" && it.Rar >= 0 && it.Rar < len(rarMul) {
		return rarMul[it.Rar]
	}
	return 1
}

// Floor is the lowest price of one of it (the client's Wq): its tier's price scaled by rarity, but never
// under what a merchant pays.
func (r *Rules) Floor(it item.Item) int64 {
	d := r.items.Def(it.Base)
	if d == nil {
		return 1
	}
	byTier := int64(math.Ceil(tierPrice[r.Tier(it)] * r.rarityMul(it, d)))
	one := it
	one.Qty = 1
	return max(1, byTier, r.items.SellPrice(one))
}

// Ceiling is the highest price of one of it (the client's MRe at CeilMult).
func (r *Rules) Ceiling(it item.Item) int64 {
	d := r.items.Def(it.Base)
	if d == nil {
		return MaxPrice
	}
	byFloor := int64(math.Floor(float64(r.Floor(it)) * CeilMult))
	byTier := int64(math.Floor(tierCeil[r.Tier(it)] * r.rarityMul(it, d)))
	return min(MaxPrice, max(byFloor, byTier))
}

// MinPrice is the lowest price for the stack (the client's zq).
func (r *Rules) MinPrice(it item.Item) int64 { return r.Floor(it) * int64(max(1, it.Qty)) }

// MaxPrice is the highest price for the stack (the client's bke).
func (r *Rules) MaxPrice(it item.Item) int64 {
	return min(MaxPrice, r.Ceiling(it)*int64(max(1, it.Qty)))
}

// CheckPrice returns the refusal for a listing of the stack at price, or "" when the price is allowed. The
// texts are the client's own, so it can translate them.
func (r *Rules) CheckPrice(it item.Item, price int64) string {
	hi := r.MaxPrice(it)
	switch {
	case price < 1:
		return fmt.Sprintf("Price must be between 1 and %d gold", hi)
	case price < r.MinPrice(it):
		return fmt.Sprintf("Minimum price for this item: %d gold", r.MinPrice(it))
	case price > hi:
		return fmt.Sprintf("Highest price for this item: %d gold", hi)
	}
	return ""
}

// Category is the client's eV: an equipment slot, else the item kind; "" for an unknown item.
func (r *Rules) Category(base string) string {
	d := r.items.Def(base)
	switch {
	case d == nil:
		return ""
	case d.Kind == "equip":
		return d.Slot
	}
	return d.Kind
}

// Rare is the client's sL: whether the fair price of the item is a guess (rare gear, flying mounts, high pets).
func (r *Rules) Rare(it item.Item) bool {
	d := r.items.Def(it.Base)
	if d == nil {
		return false
	}
	switch d.Kind {
	case "equip":
		return it.Rar >= rarEpic || it.Rar == rarDivine || (it.Rar >= rarLegendary && it.Ilvl >= legendaryIlvl)
	case "mount":
		return d.Ref != "" && r.fly[d.Ref]
	case "pet":
		return d.PTier >= petTier
	}
	return false
}

// Name is the item's catalog name, "" when unknown.
func (r *Rules) Name(base string) string {
	if d := r.items.Def(base); d != nil {
		return d.Name
	}
	return ""
}

// Label is how the client names an item in a sentence (ju): "+3 Longsword ×2".
func (r *Rules) Label(it item.Item) string {
	name := r.Name(it.Base)
	if name == "" {
		name = it.Base
	}
	if it.Up > 0 {
		name = "+" + strconv.Itoa(it.Up) + " " + name
	}
	if it.Qty > 1 {
		name += " ×" + strconv.Itoa(it.Qty)
	}
	return name
}

// Bases lists the catalog ids matching a search: name contains text (any case) and category cat. nil means
// every base (no filter); an empty non-nil slice means none matches.
func (r *Rules) Bases(text, cat string) []string {
	text = strings.ToLower(strings.TrimSpace(text))
	if text == "" && cat == "" {
		return nil
	}
	out := []string{}
	for _, d := range r.items.List {
		if (cat == "" || r.Category(d.ID) == cat) && (text == "" || strings.Contains(strings.ToLower(d.Name), text)) {
			out = append(out, d.ID)
		}
	}
	return out
}

// ValidHours reports whether a listing may last this long.
func ValidHours(h int) bool {
	for _, v := range Hours {
		if v == h {
			return true
		}
	}
	return false
}

// ValidSort reports whether the search knows the sort.
func ValidSort(s string) bool {
	for _, v := range Sorts {
		if v == s {
			return true
		}
	}
	return false
}

// TrimText limits a search text to NameMax characters.
func TrimText(s string) string {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > NameMax {
		s = string([]rune(s)[:NameMax])
	}
	return s
}

// Tax is the market tax on a sale (the client's nV and bx): the seller gets price - Tax(price).
func Tax(price int64) int64 {
	if price <= 0 {
		return 0
	}
	return price * TaxPct / 100
}
