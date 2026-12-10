// Package companion is the pet and mount rules, ported from the client bundle (tables exported by
// tools/extract-data.mjs as game.json "comp"): a pet's bonus, grade, tiers and EXP, and what a summoned
// pet and a ridden mount add to the stats. The functions are pure; the client's function names are in comments.
package companion

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"slices"
)

// Rand is the source of randomness.
type Rand interface {
	Float64() float64
}

// PetDef is one kind of pet (the client's PETS entry, without its art).
type PetDef struct {
	ID     string  `json:"id"`
	Name   string  `json:"name"`
	Stat   string  `json:"stat"`
	Base   float64 `json:"base"` // bonus at level 1
	Top    float64 `json:"top"`  // bonus at level 20 and up
	Pct    bool    `json:"pct"`  // a percentage of the stat, not a flat amount
	Also   string  `json:"also"` // a second stat that gets the same bonus
	Divine bool    `json:"divine"`
}

// MountDef is one mount (MOUNTS).
type MountDef struct {
	ID    string  `json:"id"`
	Name  string  `json:"name"`
	Speed float64 `json:"speed"` // movement multiplier
	Level int     `json:"level"` // only shows how fine it is: anyone can ride
	Fly   bool    `json:"fly"`   // crosses water and trees
}

// Grade is one band of a pet's grade roll (PET_GRADES).
type Grade struct {
	G  string `json:"g"`
	Lo int    `json:"lo"`
	Hi int    `json:"hi"`
	W  int    `json:"w"` // weight in percent
}

// DropRow is one row of the world boss pet table (WORLD_BOSS_PET_DROP): up to level UpTo, Pct[tier] percent.
type DropRow struct {
	UpTo int       `json:"upTo"`
	Pct  []float64 `json:"pct"`
}

// Rules are the exported tables and constants.
type Rules struct {
	Pets         map[string]*PetDef   `json:"pets"`
	Mounts       map[string]*MountDef `json:"mounts"`
	TierMuls     []float64            `json:"tierMuls"` // PET_TIER_MULS
	FlatTop      map[string][]float64 `json:"flatTop"`  // PET_FLAT_TOP: the grade bonus at grade 100, level 60
	Grades       []Grade              `json:"grades"`   // PET_GRADES
	TierNeed     []int                `json:"tierNeed"` // PET_TIER_NEED: tier exp to reach the next tier
	FeedExp      []int                `json:"feedExp"`  // PET_FEED_EXP by the eaten pet's tier
	OffKind      float64              `json:"offKind"`  // PET_OFFKIND_SHARE
	ExpShare     float64              `json:"expShare"` // PET_EXP_SHARE: part of a kill's EXP the summoned pet gets
	MaxPets      int                  `json:"maxPets"`  // MAX_PETS
	MaxLevel     int                  `json:"maxLevel"` // PET_MAX_LEVEL
	TierCap      int                  `json:"tierCap"`  // MYTHIC_TIER: the highest tier of a normal pet
	DivineTier   int                  `json:"divineTier"`
	MaxTier      int                  `json:"maxTier"`
	RegradeAP    int                  `json:"regradeAp"` // PET_REGRADE_AP
	ExpBonus     map[string]float64   `json:"expBonus"`  // PET_EXP_BONUS: extra EXP for its owner
	NameRe       string               `json:"nameRe"`    // PET_NAME
	NoMountKinds []string             `json:"noMountKinds"`
	ExHours      []int                `json:"exHours"`
	ExSlots      int                  `json:"exSlots"`
	ExSlot3      int                  `json:"exSlot3"` // the level that opens a third expedition slot
	WbDrop       []DropRow            `json:"wbDrop"`
	WbReach      int                  `json:"wbReach"`
	WbRar        []int                `json:"wbRar"` // item rarity of a pet whistle by tier
	SlotStats    []string             `json:"slotStats"`
	ExpNext      []int                `json:"expNext"`      // petExpToNext by level
	Skills       map[string]*Skill    `json:"skills"`       // PET_SKILLS by pet kind
	Order        []string             `json:"order"`        // the pet kinds in the client's order: a skill event carries the index
	GroundMounts []string             `json:"groundMounts"` // GROUND_MOUNTS: reins a dungeon boss may carry
	GroundDrop   float64              `json:"groundDrop"`   // GROUND_MOUNT_DROP
	FlyDrops     []FlyDrop            `json:"flyDrops"`     // FLYING_MOUNT_DROPS

	name *regexp.Regexp
}

// Skill is one pet skill (a PET_SKILLS entry): what it does, how often, and when it is worth casting.
type Skill struct {
	Name   string  `json:"name"`
	Kind   string  `json:"kind"` // strike, area, chain, aura, pull, heal, partyheal, shield, revive
	CdMs   int64   `json:"cdMs"`
	Mul    float64 `json:"mul"`    // share of the owner's attack (or health, for heal and shield) before the pet's power
	Magic  bool    `json:"magic"`  // uses the magic attack
	Status string  `json:"status"` // put on what it hits
	Radius float64 `json:"radius"`
	Below  float64 `json:"below"`  // heal and shield only fire under this share of health
	Always bool    `json:"always"` // fires whatever the health
}

// FlyDrop is a flying mount's reins: from world bosses of Level and up (chance World) and the raid (chance Raid).
type FlyDrop struct {
	Base  string  `json:"base"`
	Level int     `json:"level"`
	World float64 `json:"world"`
	Raid  float64 `json:"raid"`
}

// Init checks the tables and compiles the name rule.
func (r *Rules) Init() error {
	re, err := regexp.Compile(r.NameRe)
	if err != nil || len(r.Pets) == 0 || len(r.Mounts) == 0 || len(r.TierMuls) <= r.MaxTier || len(r.Grades) == 0 ||
		len(r.TierNeed) < r.TierCap || len(r.FeedExp) <= r.MaxTier || len(r.ExpNext) <= r.MaxLevel || len(r.ExHours) == 0 ||
		len(r.WbDrop) == 0 || len(r.WbRar) <= r.MaxTier || len(r.SlotStats) == 0 {
		return fmt.Errorf("companion rules: tables missing")
	}
	r.name = re
	return nil
}

// Slot is one extra stat of a pet: its stat and grade, sent as [stat, grade].
type Slot struct {
	Stat string
	Gr   int
}

func (s Slot) MarshalJSON() ([]byte, error) { return json.Marshal([2]any{s.Stat, s.Gr}) }

func (s *Slot) UnmarshalJSON(b []byte) error {
	var v [2]json.RawMessage
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	if err := json.Unmarshal(v[0], &s.Stat); err != nil {
		return err
	}
	return json.Unmarshal(v[1], &s.Gr)
}

// Pet is one owned pet, in the client's shape.
type Pet struct {
	UID   string `json:"uid"`
	Kind  string `json:"kind"`
	Name  string `json:"name"`
	Level int    `json:"level"`
	Exp   int    `json:"exp"`
	Tier  int    `json:"tier"`
	Tx    int    `json:"tx"` // tier exp
	Gr    int    `json:"gr"` // grade roll 30..100
	Xs    []Slot `json:"xs,omitempty"`
}

// Away is a pet on an expedition. Find is decided when it leaves and hidden from the client.
type Away struct {
	UID  string `json:"uid"`
	Zone string `json:"zone"`
	H    int    `json:"h"`
	At   int64  `json:"at"`
	End  int64  `json:"end"`
	Find *Find  `json:"find,omitempty"`
}

// Item is a base and a quantity.
type Item struct {
	Base string `json:"base"`
	Qty  int    `json:"qty"`
}

// Find is what an expedition brings back; O is the story kind (fight, forage, rare) the client tells.
type Find struct {
	O     string `json:"o"`
	S     int    `json:"s"`
	F     int    `json:"f"`
	N     int    `json:"n"`
	Mob   string `json:"mob"`
	Item  string `json:"item"`
	Items []Item `json:"items"`
	Pexp  int    `json:"pexp"`
}

// Log is one finished expedition, newest first.
type Log struct {
	At   int64  `json:"at"`
	Name string `json:"name"`
	Zone string `json:"zone"`
	Find
	Up int `json:"up"`
}

// State is a character's companions, in the shape of the client's hud.comp.
type State struct {
	Pets   []Pet    `json:"pets"`
	Pet    string   `json:"pet"`
	Mounts []string `json:"mounts"`
	Riding string   `json:"riding"`
	Ex     []Away   `json:"ex"`
	Exl    []Log    `json:"exl"`
}

func (s *State) ByUID(uid string) *Pet {
	for i := range s.Pets {
		if s.Pets[i].UID == uid {
			return &s.Pets[i]
		}
	}
	return nil
}

// Summoned is the pet that follows the player, if any.
func (s *State) Summoned() *Pet {
	if s.Pet == "" {
		return nil
	}
	return s.ByUID(s.Pet)
}

// AwayAt is the index of the expedition of pet uid, or -1.
func (s *State) AwayAt(uid string) int {
	return slices.IndexFunc(s.Ex, func(a Away) bool { return a.UID == uid })
}

// View is the state as the client gets it: expeditions without their hidden finds.
func (s State) View() State {
	s.Ex = slices.Clone(s.Ex)
	for i := range s.Ex {
		s.Ex[i].Find = nil
	}
	return s
}

// ValidName is the client's PET_NAME rule.
func (r *Rules) ValidName(s string) bool { return r.name.MatchString(s) }

// Cap is the highest tier a pet kind can reach (IC).
func (r *Rules) Cap(kind string) int {
	if d := r.Pets[kind]; d != nil && d.Divine {
		return r.DivineTier
	}
	return r.TierCap
}

func (r *Rules) clampTier(t int) int { return max(0, min(r.MaxTier, t)) }

// Slots is how many stats a pet of a tier carries: its own and one more per tier (x5).
func (r *Rules) Slots(tier int) int { return r.clampTier(tier) + 1 }

// Bonus is the pet's own stat bonus (t3): a percentage or flat amount, by level and tier.
func (r *Rules) Bonus(d *PetDef, level, tier int) float64 {
	return math.Round((d.Base+(d.Top-d.Base)*float64(min(level, 20)-1)/19)*r.TierMuls[r.clampTier(tier)]*10) / 10
}

// Flat is the grade's flat bonus to a stat (K8 and GC): the table value at grade 100 and level 60, scaled.
func (r *Rules) Flat(stat string, tier, gr, level int) float64 {
	t := r.FlatTop[stat][r.clampTier(tier)] * float64(gr) * float64(min(level, r.MaxLevel)) / float64(100*r.MaxLevel)
	if stat == "crit" || stat == "dodge" {
		return math.Round(t*10) / 10
	}
	return math.Round(t)
}

// RollGrade is rollGrade (kW): a weighted band, then a value in it.
func (r *Rules) RollGrade(rng Rand) int {
	a := rng.Float64() * 100
	for _, g := range r.Grades {
		if a < float64(g.W) {
			return g.Lo + int(math.Floor(rng.Float64()*float64(g.Hi-g.Lo+1)))
		}
		a -= float64(g.W)
	}
	return 30
}

// FillSlots gives a pet the extra stats its tier carries (fillPetSlots, rie).
func (r *Rules) FillSlots(p *Pet, rng Rand) {
	own := ""
	if d := r.Pets[p.Kind]; d != nil {
		own = d.Stat
	}
	for len(p.Xs) < r.Slots(p.Tier)-1 {
		var free []string
		for _, s := range r.SlotStats {
			if s != own && !slices.ContainsFunc(p.Xs, func(x Slot) bool { return x.Stat == s }) {
				free = append(free, s)
			}
		}
		if len(free) == 0 {
			return
		}
		p.Xs = append(p.Xs, Slot{free[int(math.Floor(rng.Float64()*float64(len(free))))], r.RollGrade(rng)})
	}
}

// New is a fresh pet of a kind at a tier (the client's whistle: level 1, a rolled grade).
func (r *Rules) New(uid, kind string, tier int, rng Rand) Pet {
	tier = min(tier, r.Cap(kind))
	if r.Pets[kind].Divine {
		tier = r.DivineTier
	}
	p := Pet{UID: uid, Kind: kind, Name: r.Pets[kind].Name, Level: 1, Tier: tier, Gr: r.RollGrade(rng)}
	r.FillSlots(&p, rng)
	return p
}

// Fed is the tier exp eating pet food gives target (feedExp, yW).
func (r *Rules) Fed(target, food *Pet) int {
	f := 1.0
	if food.Kind != target.Kind {
		f = r.OffKind
	}
	return int(math.Round(float64(r.FeedExp[r.clampTier(food.Tier)]) * f))
}

// AddTierExp adds tier exp, rising tiers up to cap (addTierExp, wW).
func (r *Rules) AddTierExp(tier, tx, add, cap int) (int, int) {
	tx += add
	for tier < cap && tx >= r.TierNeed[tier] {
		tx -= r.TierNeed[tier]
		tier++
	}
	if tier >= cap {
		tx = 0
	}
	return tier, tx
}

// GainExp adds pet EXP and levels the pet up; it returns the levels gained.
func (r *Rules) GainExp(p *Pet, n int) int {
	if p.Level >= r.MaxLevel || n <= 0 {
		return 0
	}
	up := 0
	for p.Exp += n; p.Level < r.MaxLevel && p.Exp >= r.ExpNext[p.Level]; up++ {
		p.Exp -= r.ExpNext[p.Level]
		p.Level++
	}
	if p.Level >= r.MaxLevel {
		p.Exp = 0
	}
	return up
}

// Quality is how much an expedition finds (K8e in the client): better, higher, well-graded pets find more.
func (r *Rules) Quality(p *Pet) float64 {
	lv := float64(min(r.MaxLevel, max(1, p.Level)))
	g := float64(max(0, min(100, p.Gr)-30))
	return math.Round((1+0.1*float64(r.clampTier(p.Tier))+(lv-1)/200+g/700)*1000) / 1000
}

// Apply adds a summoned pet's bonuses and a mount's speed to the stats (applyCompanions, SW). field
// returns the stat to change, or nil for a stat the server does not track.
func (r *Rules) Apply(s *State, field func(stat string) *float64, moveMul *float64) {
	if p := s.Summoned(); p != nil && r.Pets[p.Kind] != nil && s.AwayAt(p.UID) < 0 {
		d := r.Pets[p.Kind]
		b := r.Bonus(d, p.Level, p.Tier)
		for _, st := range []string{d.Stat, d.Also} {
			if f := field(st); f != nil {
				if d.Pct {
					*f = math.Round(*f * (1 + b/100))
				} else {
					*f = math.Round((*f+b)*10) / 10
				}
			}
		}
		add := func(stat string, v float64) {
			if f := field(stat); f != nil {
				if stat == "crit" || stat == "dodge" {
					*f = math.Round((*f+v)*10) / 10
				} else {
					*f += v
				}
			}
		}
		add(d.Stat, r.Flat(d.Stat, p.Tier, p.Gr, p.Level))
		for _, x := range p.Xs {
			add(x.Stat, r.Flat(x.Stat, p.Tier, x.Gr, p.Level))
		}
	}
	if m := r.Mounts[s.Riding]; m != nil {
		*moveMul = math.Round(*moveMul*m.Speed*1000) / 1000
	}
}

// ExpMul is what the summoned pet multiplies its owner's EXP by (petExpMul, YPe).
func (r *Rules) ExpMul(s *State) float64 {
	if p := s.Summoned(); p != nil {
		return 1 + r.ExpBonus[p.Kind]
	}
	return 1
}

// Clean makes a stored state safe to use (cleanCompanions, KPe): unknown kinds and mounts go, numbers are clamped.
func (r *Rules) Clean(s *State, rng Rand) {
	pets := s.Pets
	s.Pets = []Pet{}
	for _, p := range pets {
		if r.Pets[p.Kind] == nil || p.UID == "" || len(p.UID) > 40 || len(s.Pets) >= r.MaxPets || s.ByUID(p.UID) != nil {
			continue
		}
		p.Level = max(1, min(r.MaxLevel, p.Level))
		p.Tier = max(0, min(r.Cap(p.Kind), p.Tier))
		if r.Pets[p.Kind].Divine {
			p.Tier = r.DivineTier
		}
		p.Exp = max(0, p.Exp)
		if p.Level >= r.MaxLevel {
			p.Exp = 0
		} else {
			p.Exp = min(p.Exp, r.ExpNext[p.Level]-1)
		}
		p.Tx = max(0, p.Tx)
		if p.Tier >= r.Cap(p.Kind) {
			p.Tx = 0
		} else {
			p.Tx = min(p.Tx, r.TierNeed[p.Tier]-1)
		}
		if p.Gr < 30 || p.Gr > 100 {
			p.Gr = r.RollGrade(rng)
		}
		if !r.ValidName(p.Name) {
			p.Name = r.Pets[p.Kind].Name
		}
		xs := p.Xs
		p.Xs = nil
		for _, x := range xs {
			if len(p.Xs) < r.Slots(p.Tier)-1 && slices.Contains(r.SlotStats, x.Stat) && x.Stat != r.Pets[p.Kind].Stat &&
				!slices.ContainsFunc(p.Xs, func(o Slot) bool { return o.Stat == x.Stat }) && x.Gr >= 30 && x.Gr <= 100 {
				p.Xs = append(p.Xs, x)
			}
		}
		r.FillSlots(&p, rng)
		s.Pets = append(s.Pets, p)
	}
	if s.ByUID(s.Pet) == nil {
		s.Pet = ""
	}
	mounts := s.Mounts
	s.Mounts = []string{}
	for _, m := range mounts {
		if r.Mounts[m] != nil && !slices.Contains(s.Mounts, m) {
			s.Mounts = append(s.Mounts, m)
		}
	}
	if !slices.Contains(s.Mounts, s.Riding) {
		s.Riding = ""
	}
	ex := s.Ex
	s.Ex = []Away{}
	for _, a := range ex {
		if s.ByUID(a.UID) != nil && s.AwayAt(a.UID) < 0 && a.UID != s.Pet {
			s.Ex = append(s.Ex, a)
		}
	}
	if s.Exl == nil {
		s.Exl = []Log{}
	}
}

// RollWorldBossPet is the world boss pet whistle for a boss of level lv (rollWorldBossPet, gBe): one roll over
// the tiers from the top down against the boss level's percentages, then a pet kind from `pool`, the whistles
// whose level band reaches the boss. It returns the item base and its rarity, or "" for no pet.
func (r *Rules) RollWorldBossPet(rng Rand, lv int, pool []string) (string, int) {
	pct := r.WbDrop[len(r.WbDrop)-1].Pct
	for _, row := range r.WbDrop {
		if lv <= row.UpTo {
			pct = row.Pct
			break
		}
	}
	n := rng.Float64() * 100
	for t := min(4, len(pct)-1); t >= 0; t-- {
		if n < pct[t] {
			if len(pool) == 0 {
				return "", 0
			}
			kind := pool[int(math.Floor(rng.Float64()*float64(len(pool))))][len("pet_"):]
			return WhistleBase(r, kind, t), r.WbRar[t]
		}
		n -= pct[t]
	}
	return "", 0
}

// WhistleBase is the item of a pet kind at a tier (I5): tier 0 and Divine pets use the plain whistle.
func WhistleBase(r *Rules, kind string, tier int) string {
	if tier > 0 && !r.Pets[kind].Divine {
		return fmt.Sprintf("pet_%s_t%d", kind, tier)
	}
	return "pet_" + kind
}

// Power is how strong a pet's skill is (petSkillPower, M5): +1% a level, scaled by tier.
func (r *Rules) Power(p *Pet) float64 {
	return math.Round((1+0.01*float64(p.Level-1))*r.TierMuls[r.clampTier(p.Tier)]*1000) / 1000
}

// KindIndex is the pet kind's place in the client's PETS table, the id a skill event carries (-1 if unknown).
func (r *Rules) KindIndex(kind string) int { return slices.Index(r.Order, kind) }

// WorldMount is the reins a world boss of level lv drops for one player, if any: one roll per flier whose level it reaches.
func (r *Rules) WorldMount(rng Rand, lv int) string {
	for _, f := range r.FlyDrops {
		if lv >= f.Level && rng.Float64() < f.World {
			return f.Base
		}
	}
	return ""
}

// GroundMount is the reins a dungeon boss may carry: GROUND_MOUNT_DROP, a random ground mount.
func (r *Rules) GroundMount(rng Rand) string {
	if len(r.GroundMounts) == 0 || rng.Float64() >= r.GroundDrop {
		return ""
	}
	return r.GroundMounts[int(math.Floor(rng.Float64()*float64(len(r.GroundMounts))))]
}
