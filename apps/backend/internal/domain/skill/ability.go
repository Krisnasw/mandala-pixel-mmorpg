package skill

import (
	"fmt"
	"math"
)

// Ability is one castable skill as the client defines it (its vc/ABILITIES list), reduced to the fields
// the server applies. Status effects, displacement and visual fields are the client's business for now.
type Ability struct {
	ID       string        `json:"id"`
	Kind     string        `json:"kind"` // skill, rune, fusion, ult
	Job      string        `json:"job"`
	Cost     float64       `json:"cost"`
	CostAll  bool          `json:"costAll"`
	CdMs     float64       `json:"cdMs"`
	CastMs   float64       `json:"castMs"`
	Range    float64       `json:"range"`
	Target   string        `json:"target"` // enemy, self, ally, deadAlly
	Hit      *Hit          `json:"hit"`
	Heal     float64       `json:"heal"`
	HealOn   string        `json:"healOn"`
	HealSelf bool          `json:"healSelf"`
	HpScale  bool          `json:"hpScale"`
	Field    *Field        `json:"field"`
	Radius   float64       `json:"radius"`
	Taunt    bool          `json:"taunt"`
	Move     string        `json:"move"`
	Dist     float64       `json:"dist"`
	Status   []StatusApply `json:"status"`
	Grant    *struct {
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

type Field struct {
	Status []StatusApply `json:"status"`
	R      float64       `json:"r"`
	Ms     float64       `json:"ms"`
	Hit    *Hit          `json:"hit"`
	Heal   float64       `json:"heal"`
}

// StatusApply is one status a skill puts on its targets or its caster.
type StatusApply struct {
	ID     string   `json:"id"`
	On     string   `json:"on"` // enemy, self, ally, allies
	Ms     float64  `json:"ms"` // overrides the status's own duration
	Stacks int      `json:"stacks"`
	Chance float64  `json:"chance"` // percent; 0 = always
	Near   float64  `json:"near"`   // only enemies within this of the effect centre
	Pow    *float64 `json:"pow"`
	DurMul float64  `json:"durMul"`
}

// StatusDef is one status as the client defines it (its Fn list); the index is its wire id.
type StatusDef struct {
	ID          string   `json:"id"`
	Debuff      bool     `json:"debuff"`
	Ms          float64  `json:"ms"`
	MaxStacks   int      `json:"maxStacks"`
	Dot         float64  `json:"dot"`     // share of the source's attack per second, per stack
	MoveMul     *float64 `json:"moveMul"` // 0 roots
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
	K   string  `json:"k"`
	Pct float64 `json:"pct"`
	Add float64 `json:"add"`
}

// AbilityRules is the ability list plus the combat constants that go with it.
type AbilityRules struct {
	RankScale       float64     `json:"rankScale"`       // BC: +12% per skill rank above 1
	GcdMs           float64     `json:"gcdMs"`           // dW
	RagePerHit      float64     `json:"ragePerHit"`      // lPe
	RagePerHitTaken float64     `json:"ragePerHitTaken"` // uPe
	CombatTimeoutMs float64     `json:"combatTimeoutMs"` // U8
	ClericHeal      []float64   `json:"clericHeal"`      // iW: cleric heal factor per stage band
	StageLevels     []int       `json:"stageLevels"`     // Am: level each stage band starts at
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
func (s *Rules) Effective(a *Ability, b Build) Ability {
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
	for _, e := range s.Evolutions {
		if e.Parent != a.ID {
			continue
		}
		if t := min(e.MaxRank, b.Skills[e.ID]); t > 0 {
			applyMod(&n, e.Mod, float64(t))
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
		if n.Field != nil {
			n.Field.Heal *= r
		}
	}
	// dur, apply, buff, aux change status effects only.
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

// RankMul mirrors the client's tooltip (yta): +RankScale per rank above 1.
func (r *AbilityRules) RankMul(rank int) float64 { return 1 + r.RankScale*float64(max(1, rank)-1) }
