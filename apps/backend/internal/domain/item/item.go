// Package item is the item rules, ported from the client bundle so the server's numbers are the ones the
// client shows: rolling an item (the client's y3), monster loot (wBe), gear stats (B2/j5/Sle), the equip
// check (G5) and sell price (wp). The tables come from game.json (Rules); the functions are pure.
// data/testdata/client_vectors.json holds the client's own answers, and the tests replay them.
package item

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Rand is the source of randomness; every roll consumes it in the client's order.
type Rand interface {
	Float64() float64
}

// Def is one catalog entry (the client's Go list).
type Def struct {
	ID     string                `json:"id"`
	Name   string                `json:"name"`
	Kind   string                `json:"kind"` // equip, potion, material, pet, mount, scroll, food, soul, sigil
	Slot   string                `json:"slot"`
	Job    string                `json:"job"`
	Jobs   []string              `json:"jobs"`
	WSlot  *int                  `json:"wslot"` // a class weapon: the weapon index its stats row uses
	Price  float64               `json:"price"`
	Stats  map[string][2]float64 `json:"stats"` // stat -> [base, per item level]
	Stack  int                   `json:"stack"`
	FixRar *int                  `json:"fixRar"`
	Ref    string                `json:"ref"`   // a pet or mount: what it adds to the companions
	PTier  int                   `json:"ptier"` // a pet whistle: the tier its pet joins at
	Unique *struct {
		Rar int    `json:"rar"`
		Set string `json:"set"`
	} `json:"unique"`
	Look map[string]int `json:"look"` // armor or helmet: the appearance indexes it shows (armor|helmet, color)
}

// usableBy mirrors the client's vp.
func (d *Def) usableBy(job string) bool {
	if d.Job != "" && d.Job != job {
		return false
	}
	if d.Jobs != nil {
		for _, j := range d.Jobs {
			if j == job {
				return true
			}
		}
		return false
	}
	return true
}

// StackSize is how many fit in one bag slot.
func (d *Def) StackSize() int { return max(1, d.Stack) }

// LootTable is one row of the client's H5.
type LootTable struct {
	Equip  float64    `json:"equip"`
	Rar    []float64  `json:"rar"`
	Potion float64    `json:"potion"`
	Stone  float64    `json:"stone"`
	Gold   [2]float64 `json:"gold"`
}

// Rules are the item tables exported from the client (names in comments).
type Rules struct {
	List         []*Def                `json:"list"`         // Go
	StatKeys     []string              `json:"stats"`        // Cm: every stat an item can carry
	Aff          map[string][2]float64 `json:"aff"`          // Yh: affix [base, per ilvl]
	AffRange     [][2]float64          `json:"affRange"`     // B5: affix roll range per rarity
	RarMul       []float64             `json:"rarMul"`       // Pz
	AffCount     []int                 `json:"affCount"`     // wT
	SlotMul      map[string]float64    `json:"slotMul"`      // gle
	AffSlotMul   map[string]float64    `json:"affSlotMul"`   // ple
	Round2       []string              `json:"round2"`       // cBe
	UpMul        float64               `json:"upMul"`        // yle
	Divine       int                   `json:"divine"`       // Tc
	SetFrom      int                   `json:"setFrom"`      // Wz
	MaxIlvl      int                   `json:"maxIlvl"`      // Oz
	Slots        []string              `json:"slots"`        // $r
	LootTables   map[string]LootTable  `json:"loot"`         // H5
	GoldMul      float64               `json:"goldMul"`      // x3
	ScrollChance map[string]float64    `json:"scrollChance"` // TT
	EssenceRate  float64               `json:"essenceChance"`
	Essences     struct {
		Always []string `json:"always"`
		Banded []struct {
			ID   string `json:"id"`
			Band [2]int `json:"band"`
		} `json:"banded"`
	} `json:"essences"` // wle
	Potions        []string                            `json:"potions"`        // xT: what the merchant sells
	PotionCdMs     int64                               `json:"potionCdMs"`     // vl
	RageFromPotion float64                             `json:"rageFromPotion"` // Iz
	BagSize        int                                 `json:"bagSize"`        // Bd
	Sets           []string                            `json:"sets"`           // fle
	MerchantRange  float64                             `json:"merchantRange"`  // Dz
	Merchants      map[string][]struct{ X, Y float64 } `json:"merchants"`
	SetDefs        map[string]SetDef                   `json:"setDefs"`          // Ls: class sets and Divine sets
	Classes        []string                            `json:"classes"`          // kr
	DivineLevels   []int                               `json:"divineLevels"`     // T3
	DivineChance   float64                             `json:"divineRaidChance"` // Uz

	byID  map[string]*Def
	equip []*Def // _z: lootable equipment, catalog order
}

// Init indexes the tables; call once after loading.
func (r *Rules) Init() error {
	r.byID = make(map[string]*Def, len(r.List))
	for _, d := range r.List {
		r.byID[d.ID] = d
		if d.Kind == "equip" && d.Unique == nil {
			r.equip = append(r.equip, d)
		}
	}
	for _, id := range []string{"hp_potion", "mana_potion", "upgrade_stone", "scroll_random"} {
		if r.byID[id] == nil {
			return fmt.Errorf("item rules: %s missing", id)
		}
	}
	if len(r.AffRange) <= r.Divine || len(r.RarMul) <= r.Divine || len(r.AffCount) <= r.Divine || len(r.Sets) == 0 {
		return fmt.Errorf("item rules: rarity tables too short")
	}
	return nil
}

func (r *Rules) Def(id string) *Def { return r.byID[id] }

// Affix is one rolled bonus, sent as [stat, value].
type Affix struct {
	Stat string
	Val  float64
}

func (a Affix) MarshalJSON() ([]byte, error) { return json.Marshal([2]any{a.Stat, a.Val}) }

func (a *Affix) UnmarshalJSON(b []byte) error {
	var v [2]json.RawMessage
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	if err := json.Unmarshal(v[0], &a.Stat); err != nil {
		return err
	}
	return json.Unmarshal(v[1], &a.Val)
}

// Item is one item instance, in the shape the client reads (inv entries, eq slots, loot items).
type Item struct {
	UID  string       `json:"uid,omitempty"`
	Base string       `json:"base"`
	Rar  int          `json:"rar"`
	Ilvl int          `json:"ilvl"`
	Aff  []Affix      `json:"aff"`
	Up   int          `json:"up"`
	Qty  int          `json:"qty"`
	Set  string       `json:"set,omitempty"`
	Bd   int          `json:"bd,omitempty"`  // bound: equipped items become bound
	St   int          `json:"st,omitempty"`  // tier: a sigil's (1..6) or a soul's (1..3)
	Sks  []SigilSkill `json:"sks,omitempty"` // sigil: the skills it raises, as [id, n]
	Ss   []Affix      `json:"ss,omitempty"`  // soul sub-stat rolls
	Sl   int          `json:"sl,omitempty"`  // soul slot level, set only on a soul shown as worn
	RR   int          `json:"rr,omitempty"`  // sub-stat rerolls done (max 5)
}

// plain is a non-equipment item (potion, stone, scroll...).
func plain(base string, qty int) Item {
	return Item{Base: base, Ilvl: 1, Aff: []Affix{}, Qty: qty}
}

// Round mirrors the client's Fl: per-stat precision.
func (r *Rules) Round(stat string, v float64) float64 {
	for _, s := range r.Round2 {
		if s == stat {
			return jsRound(v*100) / 100
		}
	}
	if stat == "crit" || stat == "dodge" {
		return jsRound(v*10) / 10
	}
	return jsRound(v)
}

// jsRound is JavaScript's Math.round (halves round toward +∞, unlike math.Round for negatives).
func jsRound(v float64) float64 { return math.Floor(v + 0.5) }

// Roll mirrors the client's y3: an item of base at item level ilvl and rarity rar.
func (r *Rules) Roll(rng Rand, base string, ilvl, rar int) Item {
	d := r.byID[base]
	ilvl = max(1, min(r.MaxIlvl, int(jsRound(float64(ilvl)))))
	if d == nil || d.Kind != "equip" {
		return plain(base, 1)
	}
	if d.Unique != nil {
		rar = d.Unique.Rar
	}
	pool := append([]string(nil), r.StatKeys...)
	aff := []Affix{}
	lo, hi := r.AffRange[rar][0], r.AffRange[rar][1]
	for range r.AffCount[rar] {
		i := int(math.Floor(rng.Float64() * float64(len(pool))))
		stat := pool[i]
		pool = append(pool[:i], pool[i+1:]...)
		a := r.Aff[stat]
		aff = append(aff, Affix{stat, r.Round(stat, (a[0]+a[1]*float64(ilvl))*(lo+rng.Float64()*(hi-lo)))})
	}
	return r.Assemble(base, rar, ilvl, aff)
}

// Assemble builds an item from rolled affixes and gives it its set the way Roll does; the forge uses it
// for the sub-stats it picked itself.
func (r *Rules) Assemble(base string, rar, ilvl int, aff []Affix) Item {
	it := Item{Base: base, Rar: rar, Ilvl: ilvl, Aff: aff, Qty: 1}
	if d := r.byID[base]; d != nil && d.Unique == nil && rar >= r.SetFrom {
		key := base + strconv.Itoa(ilvl) + affKey(aff)
		if rar == r.Divine {
			it.Set = r.divineSet(d, ilvl, key)
		} else {
			it.Set = r.setFor(key)
		}
	}
	return it
}

func affKey(aff []Affix) string {
	parts := make([]string, len(aff))
	for i, a := range aff {
		parts[i] = a.Stat + ":" + strconv.FormatFloat(a.Val, 'f', -1, 64) // JS Number#toString for these ranges
	}
	return strings.Join(parts, ",")
}

// setFor mirrors the client's zz: a set picked by an FNV-1a hash of s (Nz).
func (r *Rules) setFor(s string) string { return r.Sets[nz(s)%uint32(len(r.Sets))] }

// nz mirrors the client's Nz.
func nz(s string) uint32 {
	h := uint32(2166136261)
	for _, c := range s { // ASCII keys: one rune is one UTF-16 unit, as in the client
		h = (h ^ uint32(c)) * 16777619
	}
	return h
}

// Drop is what one kill gives.
type Drop struct {
	Gold  int64
	Items []Item
}

// Loot mirrors the client's wBe: gold (times goldMul), maybe equipment of about the monster's level, a
// potion, an upgrade stone, an essence (elites) and a skill scroll; every chance is times rate. The
// Depths pass 1.1 for both; elsewhere both are 1.
func (r *Rules) Loot(rng Rand, level int, elite bool, job string, rage bool, rate, goldMul float64) Drop {
	kind := "normal"
	if elite {
		kind = "elite"
	}
	t := r.LootTables[kind]
	g := (t.Gold[0] + rng.Float64()*(t.Gold[1]-t.Gold[0])) * float64(level) * goldMul * r.GoldMul
	gold := int64(math.Floor(g))
	if rng.Float64() < g-math.Floor(g) {
		gold++
	}
	var items []Item
	if rng.Float64() < t.Equip*rate {
		var mine []*Def
		for _, d := range r.equip {
			if d.usableBy(job) {
				mine = append(mine, d)
			}
		}
		pool := r.equip
		if rng.Float64() < 0.65 {
			pool = mine
		}
		d := pool[int(math.Floor(rng.Float64()*float64(len(pool))))]
		ilvl := level + int(math.Floor(rng.Float64()*3)) - 1
		items = append(items, r.Roll(rng, d.ID, ilvl, pick(rng, t.Rar)))
	}
	if rng.Float64() < t.Potion*rate {
		base := "mana_potion"
		if rage || rng.Float64() < 0.6 {
			base = "hp_potion"
		}
		items = append(items, plain(base, 1))
	}
	if rng.Float64() < t.Stone*rate {
		items = append(items, plain("upgrade_stone", 1))
	}
	if elite && rng.Float64() < r.EssenceRate*rate {
		pool := r.essencesFor(level)
		items = append(items, plain(pool[int(math.Floor(rng.Float64()*float64(len(pool))))], 1))
	}
	if rng.Float64() < r.ScrollChance[kind]*rate {
		items = append(items, plain("scroll_random", 1))
	}
	return Drop{Gold: gold, Items: items}
}

func (r *Rules) essencesFor(level int) []string {
	out := append([]string(nil), r.Essences.Always...)
	for _, e := range r.Essences.Banded {
		if level >= e.Band[0] && level <= e.Band[1] {
			out = append(out, e.ID)
		}
	}
	return out
}

// pick mirrors the client's Fz: an index drawn by weight.
func pick(rng Rand, weights []float64) int {
	total := 0.0
	for _, w := range weights {
		total += w
	}
	n := rng.Float64() * total
	for i, w := range weights {
		if n -= w; n < 0 {
			return i
		}
	}
	return 0
}

// Stats mirrors the client's j5: an item's base stats (B2) plus its affixes.
func (r *Rules) Stats(it Item) map[string]float64 { return r.StatsMul(it, 1) }

// StatsMul is Stats with the slot's armament multiplier on the base stats (j5's second argument).
func (r *Rules) StatsMul(it Item, armMul float64) map[string]float64 {
	out := map[string]float64{}
	d := r.byID[it.Base]
	if d == nil || d.Kind != "equip" {
		return out
	}
	slotMul := 1.0
	if m, ok := r.SlotMul[d.Slot]; ok && d.Slot != "" {
		slotMul = m
	}
	mul := r.RarMul[it.Rar] * (1 + r.UpMul*float64(it.Up)) * armMul * slotMul
	for _, s := range r.StatKeys {
		if v, ok := d.Stats[s]; ok {
			out[s] = r.Round(s, (v[0]+v[1]*float64(it.Ilvl))*mul)
		}
	}
	affMul := 1.0
	if m, ok := r.AffSlotMul[d.Slot]; ok {
		affMul = m
	}
	for _, a := range it.Aff {
		out[a.Stat] = r.Round(a.Stat, out[a.Stat]+a.Val*affMul)
	}
	return out
}

// GearStats mirrors the client's Sle: the sum over every equipped slot.
func (r *Rules) GearStats(eq map[string]Item) map[string]float64 { return r.GearStatsMul(eq, nil) }

// GearStatsMul is GearStats with armament multipliers by slot (Sle's second argument).
func (r *Rules) GearStatsMul(eq map[string]Item, armMul map[string]float64) map[string]float64 {
	out := map[string]float64{}
	for _, slot := range r.Slots {
		it, ok := eq[slot]
		if !ok {
			continue
		}
		m, ok := armMul[slot]
		if !ok {
			m = 1
		}
		s := r.StatsMul(it, m)
		for _, k := range r.StatKeys {
			if s[k] != 0 {
				out[k] = r.Round(k, out[k]+s[k])
			}
		}
	}
	return out
}

// RequiredLevel mirrors the client's k3.
func RequiredLevel(it Item) int { return max(1, it.Ilvl-2) }

// CanEquip mirrors the client's G5: "" when the character may equip it, else the player-facing reason.
// jobName turns a class id into its display name.
func (r *Rules) CanEquip(it Item, job string, level int, jobName func(string) string) string {
	d := r.byID[it.Base]
	if d == nil || d.Kind != "equip" {
		return "Not equipment"
	}
	if d.Job != "" && d.Job != job {
		return "Only for " + jobName(d.Job) + "s"
	}
	if d.Jobs != nil && !d.usableBy(job) {
		names := make([]string, len(d.Jobs))
		for i, j := range d.Jobs {
			names[i] = jobName(j)
		}
		return "Only for " + strings.Join(names, " and ") + "s"
	}
	if level < RequiredLevel(it) {
		return "Requires level " + strconv.Itoa(RequiredLevel(it))
	}
	return ""
}

// SellPrice mirrors the client's wp: what the merchant pays for one of it.
func (r *Rules) SellPrice(it Item) int64 {
	d := r.byID[it.Base]
	if d == nil {
		return 0
	}
	if d.Kind != "equip" {
		return max(1, int64(math.Floor(d.Price*0.25)))
	}
	return int64(jsRound((d.Price + float64(it.Ilvl)*3) * math.Pow(r.RarMul[it.Rar], 2) * (1 + 0.2*float64(it.Up))))
}

// StarterKit is a new character's gear: its class weapon for the chosen weapon index, and 3 health
// potions (the client's ABe).
func (r *Rules) StarterKit(job string, weapon int) (weaponItem Item, ok bool, potions Item) {
	for _, d := range r.List {
		if d.Kind == "equip" && d.Job == job && d.WSlot != nil && *d.WSlot == weapon && d.Unique == nil {
			return Item{Base: d.ID, Ilvl: 1, Aff: []Affix{}, Qty: 1, Bd: 1}, true, plain("hp_potion", 3)
		}
	}
	return Item{}, false, plain("hp_potion", 3)
}
