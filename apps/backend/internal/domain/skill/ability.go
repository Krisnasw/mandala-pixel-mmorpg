package skill

import (
	"fmt"
	"math"
	"slices"
)

// Ability is one castable skill as the client defines it (its vc/ABILITIES list), reduced to the fields
// the server applies. Status effects, displacement and visual fields are the client's business for now.
type Ability struct {
	ID            string        `json:"id"`
	Kind          string        `json:"kind"`    // skill, rune, fusion, ult
	El            string        `json:"el"`      // runes: element
	Unlock        int           `json:"unlock"`  // runes: rune level needed
	Proc          *Proc         `json:"proc"`    // runes that fire on their own (not castable)
	Els           []string      `json:"els"`     // fusions: the two rune elements
	Elem          string        `json:"elem"`    // a skill's own element (smite: light)
	Special       string        `json:"special"` // cleanse, cleanseAll, ...
	Job           string        `json:"job"`
	Cost          float64       `json:"cost"`
	CostAll       bool          `json:"costAll"`
	CdMs          float64       `json:"cdMs"`
	CastMs        float64       `json:"castMs"`
	Range         float64       `json:"range"`
	Target        string        `json:"target"` // enemy, self, ally, deadAlly
	Hit           *Hit          `json:"hit"`
	Heal          float64       `json:"heal"`
	HealOn        string        `json:"healOn"`
	HealSelf      bool          `json:"healSelf"`
	HpScale       bool          `json:"hpScale"`
	Field         *Field        `json:"field"`
	Radius        float64       `json:"radius"`
	Taunt         bool          `json:"taunt"`
	Move          string        `json:"move"` // blink, back, behind, toTarget, toAlly
	Disp          *Disp         `json:"disp"`
	Barrier       float64       `json:"barrier"`
	BarrierGrowth *float64      `json:"barrierGrowth"`
	Dist          float64       `json:"dist"`
	Status        []StatusApply `json:"status"`
	Grant         *struct {
		Level int `json:"level"`
		Stage int `json:"stage"`
	} `json:"grant"`
}

type Hit struct {
	Mul          float64 `json:"mul"`
	Magic        bool    `json:"magic"`
	Hits         int     `json:"hits"`
	Aoe          float64 `json:"aoe"`
	AoeSelf      float64 `json:"aoeSelf"`
	Cone         float64 `json:"cone"` // half-angle in radians
	MaxTargets   int     `json:"maxTargets"`
	Chain        int     `json:"chain"`
	Splash       float64 `json:"splash"`
	SplashMul    float64 `json:"splashMul"`
	CritAdd      float64 `json:"critAdd"`
	ExecuteBelow float64 `json:"executeBelow"`
	ExecuteMul   float64 `json:"executeMul"`
}

// Proc is when a class rune fires by itself: after a basic attack (chance), after the signature skill,
// or after a combo finisher.
type Proc struct {
	On     string  `json:"on"` // attack, skill, finisher
	Chance float64 `json:"chance"`
	Skill  string  `json:"skill"`
}

// Disp displaces the enemies a skill hits.
type Disp struct {
	Kind     string  `json:"kind"` // push, pull
	Dist     float64 `json:"dist"`
	At       string  `json:"at"`       // pull toward "target" instead of the caster
	WallStun bool    `json:"wallStun"` // a push that ends against a wall stuns
}

type Field struct {
	Kind    string        `json:"kind"`
	At      string        `json:"at"` // self, target
	EveryMs float64       `json:"everyMs"`
	Status  []StatusApply `json:"status"`
	R       float64       `json:"r"`
	Ms      float64       `json:"ms"`
	Hit     *Hit          `json:"hit"`
	Heal    float64       `json:"heal"`
}

// StatusApply is one status a skill puts on its targets or its caster.
type StatusApply struct {
	ID       string   `json:"id"`
	On       string   `json:"on"` // enemy, self, ally, allies
	Ms       float64  `json:"ms"` // overrides the status's own duration
	Stacks   int      `json:"stacks"`
	Chance   float64  `json:"chance"` // percent; 0 = always
	Near     float64  `json:"near"`   // only enemies within this of the effect centre
	Pow      *float64 `json:"pow"`
	DurMul   float64  `json:"durMul"`
	Aux      float64  `json:"aux"`
	ElRandom bool     `json:"elRandom"` // elem_weak: a random element
}

// StatusDef is one status as the client defines it (its Fn list); the index is its wire id.
type StatusDef struct {
	ID          string   `json:"id"`
	Debuff      bool     `json:"debuff"`
	Ms          float64  `json:"ms"`
	MaxStacks   int      `json:"maxStacks"`
	Dot         float64  `json:"dot"`        // share of the source's attack per second, per stack
	MoveMul     *float64 `json:"moveMul"`    // 0 roots
	AbsorbMana  float64  `json:"absorbMana"` // share of damage taken paid from mana instead (mana shield)
	AbsorbPool  bool     `json:"absorbPool"` // a barrier: absorbs damage up to a pool
	Stun        bool     `json:"stun"`
	AtkMul      float64  `json:"atkMul"`
	IntervalMul float64  `json:"intervalMul"`
	DefMul      float64  `json:"defMul"`
	Cat         string   `json:"cat"` // control, break, boost, ...
	Pow         float64  `json:"pow"`
	NoBoss      bool     `json:"noBoss"`
}

// Mod is an evolution's effect per rank (the client's E7e cases the server applies).
type Mod struct {
	K      string  `json:"k"`
	Pct    float64 `json:"pct"`
	Add    float64 `json:"add"`
	Status string  `json:"status"` // apply: the status added
	Chance float64 `json:"chance"` // apply: percent per rank
}

// AbilityRules is the ability list plus the combat constants that go with it.
type AbilityRules struct {
	RankScale       float64              `json:"rankScale"`       // BC: +12% per skill rank above 1
	GcdMs           float64              `json:"gcdMs"`           // dW
	RagePerHit      float64              `json:"ragePerHit"`      // lPe
	RagePerHitTaken float64              `json:"ragePerHitTaken"` // uPe
	CombatTimeoutMs float64              `json:"combatTimeoutMs"` // U8
	ClericHeal      []float64            `json:"clericHeal"`      // iW: cleric heal factor per stage band
	StageLevels     []int                `json:"stageLevels"`     // Am: level each stage band starts at
	RuneShop        map[string]RuneOffer `json:"runeShop"`        // Tx
	Asc             Asc                  `json:"asc"`
	Auras           Auras                `json:"auras"`
	Elements        []string             `json:"elements"` // BPe: the elements elemental weakness picks from
	Combos          Combos               `json:"combos"`
	AwakenKinds     map[string]string    `json:"awakenKinds"` // C7e: skills with their own awakening
	AwakenCost      struct {
		Essence int `json:"essence"` // db: essences of the skill's stage per awakening
	} `json:"awakenCost"`
	FusionLevel     int         `json:"fusionLevel"`     // Wu: character level for fusions
	FusionRuneLevel int         `json:"fusionRuneLevel"` // yc: both runes' level for fusions
	ClassRuneJobs   []string    `json:"classRuneJobs"`   // foe: classes with their own runes, no shared runes or fusions
	RuneMaxLevel    int         `json:"runeMaxLevel"`    // B0
	RuneXpPerCast   int64       `json:"runeXpPerCast"`   // IPe
	RuneLevelScale  float64     `json:"runeLevelScale"`  // OC: +2% per rune level above 1
	RuneXp          []int64     `json:"runeXp"`          // Y4: XP for each rune level
	List            []Ability   `json:"list"`
	Statuses        []StatusDef `json:"statuses"`

	statusIndex map[string]int
	byID        map[string]*Ability
	index       map[string]int // position in the client's list: the id it sends in events
}

func (r *AbilityRules) Init() error {
	if len(r.List) == 0 || r.RankScale == 0 {
		return fmt.Errorf("ability rules: missing tables")
	}
	r.statusIndex = map[string]int{}
	for i, st := range r.Statuses {
		r.statusIndex[st.ID] = i
	}
	r.byID, r.index = map[string]*Ability{}, map[string]int{}
	for i := range r.List {
		r.byID[r.List[i].ID], r.index[r.List[i].ID] = &r.List[i], i
	}
	return nil
}

func (r *AbilityRules) Get(id string) *Ability { return r.byID[id] }

// Status returns a status's wire index and definition.
func (r *AbilityRules) Status(id string) (int, *StatusDef) {
	i, ok := r.statusIndex[id]
	if !ok {
		return -1, nil
	}
	return i, &r.Statuses[i]
}
func (r *AbilityRules) Index(id string) int { return r.index[id] }

func jsRound(v float64) float64 { return math.Floor(v + 0.5) }

// Effective mirrors the client's pC: the ability with every learned evolution of it applied, in the
// client's evolution order.
func (s *Rules) Effective(a *Ability, b Build) Ability { return s.EffectiveWith(a, b, nil) }

// EffectiveWith is Effective with extra evolution ranks on top of learned ones (the third argument of the
// client pC: worn sigils; an evolution that is not learned stays off).
func (s *Rules) EffectiveWith(a *Ability, b Build, extra map[string]int) Ability {
	n := *a
	if a.Kind != "skill" {
		return n
	}
	if a.Hit != nil {
		h := *a.Hit
		n.Hit = &h
	}
	if a.Field != nil {
		f := *a.Field
		if f.Hit != nil {
			fh := *f.Hit
			f.Hit = &fh
		}
		n.Field = &f
	}
	n.Status = slices.Clone(a.Status) // status mods rewrite entries: never touch the shared list
	if n.Field != nil {
		n.Field.Status = slices.Clone(n.Field.Status)
	}
	for _, e := range s.Evolutions {
		if e.Parent != a.ID {
			continue
		}
		if t := min(e.MaxRank, b.Skills[e.ID]); t > 0 {
			applyMod(&n, e.Mod, float64(t+extra[e.ID]))
		}
	}
	return n
}

// applyMod mirrors one step of the client's E7e. Like the client, each step reads the ability as it was
// before this step (e) and writes the result (n); here both are n because each case reads only fields
// it then writes.
func applyMod(n *Ability, m Mod, t float64) {
	r := 1 + m.Pct*t
	round := func(v float64) float64 {
		if v == 0 {
			return 0
		}
		return jsRound(v * r)
	}
	switch m.K {
	case "dmg":
		if n.Hit != nil {
			n.Hit.Mul *= r
		}
		if n.Field != nil && n.Field.Hit != nil {
			n.Field.Hit.Mul *= r
		}
	case "cd":
		n.CdMs = jsRound(n.CdMs * (1 - m.Pct*t))
	case "cost":
		n.Cost = jsRound(n.Cost * (1 - m.Pct*t))
	case "cast":
		if n.CastMs != 0 {
			n.CastMs = jsRound(n.CastMs * (1 - m.Pct*t))
		}
	case "area":
		if n.Hit != nil {
			n.Hit.Aoe, n.Hit.AoeSelf, n.Hit.Splash = round(n.Hit.Aoe), round(n.Hit.AoeSelf), round(n.Hit.Splash)
			if n.Hit.Cone != 0 {
				n.Range = jsRound(n.Range * r)
			}
		}
		if n.Field != nil {
			n.Field.R = jsRound(n.Field.R * r)
		}
		n.Radius = round(n.Radius)
	case "range":
		if n.Range != 0 {
			n.Range = jsRound(n.Range * r)
		}
		d := n.Dist
		if d == 0 {
			d = 160
		}
		n.Dist = jsRound(d * r)
	case "targets":
		if n.Hit != nil {
			if n.Hit.MaxTargets != 0 {
				n.Hit.MaxTargets += int(m.Add * t)
			}
			if n.Hit.Chain != 0 {
				n.Hit.Chain += int(m.Add * t)
			}
		}
	case "crit":
		if n.Hit != nil {
			n.Hit.CritAdd += m.Add * t
		}
	case "heal":
		n.Heal *= r
		n.Barrier *= r
		if n.Field != nil {
			n.Field.Heal *= r
		}
	case "dur":
		durMul := func(l []StatusApply) {
			for i := range l {
				l[i].DurMul = or1(l[i].DurMul) * r
			}
		}
		durMul(n.Status)
		if n.Field != nil {
			n.Field.Ms = jsRound(n.Field.Ms * r)
			durMul(n.Field.Status)
		}
	case "apply":
		n.Status = append(n.Status, StatusApply{ID: m.Status, On: "enemy", Chance: math.Min(100, m.Chance*t)})
	case "buff":
		n.Status = boostStatuses(n.Status, m.Pct*t, 0, 1)
	case "aux":
		n.Status = boostStatuses(n.Status, 0, m.Pct*t, 1)
	}
}

// Rank is the rank a character casts an ability at: learned ranks, or for granted arts the client's O0
// (level and stage reached, +1 per stage above the one that grants it, at most 5).
func Rank(a *Ability, b Build, level, stage int) int {
	if a.Grant != nil {
		if level >= a.Grant.Level && stage >= a.Grant.Stage {
			return min(5, 1+stage-a.Grant.Stage)
		}
		return 0
	}
	return b.Skills[a.ID]
}

// HealFactor mirrors the client's cW: clerics heal less per point as they reach later level bands.
func (r *AbilityRules) HealFactor(job string, level int) float64 {
	if job != "cleric" || len(r.ClericHeal) == 0 {
		return 1
	}
	t := 0
	for _, l := range r.StageLevels {
		if l <= level {
			t++
		}
	}
	return r.ClericHeal[min(len(r.ClericHeal), max(1, t))-1]
}

// BarrierShare mirrors the client's DC: the barrier's share of the scaling stat at a rank multiplier.
func (a *Ability) BarrierShare(rankMul float64) float64 {
	g := 1.0
	if a.BarrierGrowth != nil {
		g = *a.BarrierGrowth
	}
	return a.Barrier * (1 + g*(rankMul-1))
}

// RuneOffer is one rune at the rune merchant.
type RuneOffer struct {
	Price int64 `json:"price"`
	Level int   `json:"level"`
	Sold  *bool `json:"sold"` // false: bosses only
}

// RuneMul mirrors the client's yta for runes: +RuneLevelScale per level above 1 (unowned counts as 1).
func (r *AbilityRules) RuneMul(b Build, el string, gear float64) float64 {
	lv := b.Runes.Lv[el]
	if lv == 0 {
		lv = 1
	}
	return 1 + r.RuneLevelScale*(float64(lv)+gear-1)
}

// GainRuneXp mirrors the client's w0e: XP toward the next levels, up to the cap; returns levels gained.
func (r *AbilityRules) GainRuneXp(b *Build, el string, xp int64) int {
	lv := b.Runes.Lv[el]
	if lv == 0 {
		lv = 1
	}
	s, n := b.Runes.Xp[el]+xp, 0
	for lv < r.RuneMaxLevel && lv < len(r.RuneXp) && s >= r.RuneXp[lv] {
		s -= r.RuneXp[lv]
		lv++
		n++
	}
	b.Runes.Lv[el] = lv
	if lv >= r.RuneMaxLevel {
		s = 0
	}
	b.Runes.Xp[el] = s
	return n
}

// SharedRunes reports whether a class casts the shared rune book and fusions (the client's !bl).
func (r *AbilityRules) SharedRunes(job string) bool { return !slices.Contains(r.ClassRuneJobs, job) }

// FusionMul mirrors the client's yta for fusions: scaled by the weaker of the two runes.
func (r *AbilityRules) FusionMul(b Build, els []string, gear float64) float64 {
	lo := math.Inf(1)
	for _, el := range els {
		lo = math.Min(lo, r.RuneMul(b, el, gear))
	}
	return lo
}

// RankMul mirrors the client's tooltip (yta): +RankScale per rank above 1.
func (r *AbilityRules) RankMul(rank int) float64 { return 1 + r.RankScale*float64(max(1, rank)-1) }

// Auras are the client's y5: one class aura can be on at a time, held in the build as "aura.on" =
// list index + 1.
type Auras struct {
	List   []Aura  `json:"list"`
	Range  float64 `json:"range"`  // aW: who is "near you"
	TickMs int64   `json:"tickMs"` // PPe
}

type Aura struct {
	ID        string      `json:"id"`
	Rotate    bool        `json:"rotate"`    // enemy statuses pick a new element each tick
	CleanseMs int64       `json:"cleanseMs"` // purity: lift one harmful effect this often
	Job       string      `json:"job"`
	Level     int         `json:"level"`
	Stage     int         `json:"stage"`
	Party     []AuraApply `json:"party"`
	Enemy     []AuraApply `json:"enemy"`
}

type AuraApply struct {
	ID  string  `json:"id"`
	Pow float64 `json:"pow"`
}

// AuraKey is the build key the client keeps the active aura under (V4).
const AuraKey = "aura.on"

// Locked mirrors the client's sW: why a class can't turn this aura on, or "".
func (a *Aura) Locked(job string, level, stage int) string {
	switch {
	case a.Job != job:
		return "Not an aura of this class"
	case level < a.Level:
		return fmt.Sprintf("Requires level %d", a.Level)
	case stage < a.Stage:
		return fmt.Sprintf("Requires stage %d: finish its class quest", a.Stage)
	}
	return ""
}

// Combos are the client's toe: from Level, a class's three skills in order, each within WindowMs of the
// last, release a finisher.
type Combos struct {
	List     []Combo `json:"list"`
	Level    int     `json:"level"`
	WindowMs int64   `json:"windowMs"`
}

type Combo struct {
	Job   string   `json:"job"`
	Name  string   `json:"name"`
	Steps []string `json:"steps"`
	Mul   float64  `json:"mul"`
	Magic bool     `json:"magic"`
	R     float64  `json:"r"`
}

// For finds a class's combo, or nil.
func (c *Combos) For(job string) *Combo {
	i := slices.IndexFunc(c.List, func(x Combo) bool { return x.Job == job })
	if i < 0 {
		return nil
	}
	return &c.List[i]
}

// Next mirrors the client's combo progress: i steps done at time at, skill id cast at now. It returns
// the new step count; reaching len(Steps) means the finisher fires (and the caller starts over at 0).
func (c *Combos) Next(x *Combo, i int, at, now int64, id string) int {
	if i > 0 && i < len(x.Steps) && now-at <= c.WindowMs && x.Steps[i] == id {
		return i + 1
	}
	if x.Steps[0] == id {
		return 1
	}
	return 0
}
