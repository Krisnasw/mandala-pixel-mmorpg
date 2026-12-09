package skill

import (
	"math"
	"slices"
)

// Asc is the client's ascension: at level 70 a class trial unlocks a path with stat bonuses and an ultimate.
type Asc struct {
	Level      int     `json:"level"`      // yo
	Stage      int     `json:"stage"`      // j4: class stage needed
	Milestones []int   `json:"milestones"` // k2: each one reached scales the path again
	Paths      []Path  `json:"paths"`      // MR
	UltMax     float64 `json:"ultMax"`     // mp
	UltPerHit  float64 `json:"ultPerHit"`  // g7e
	UltPerHurt float64 `json:"ultPerHurt"` // b7e
	UltPerKill float64 `json:"ultPerKill"` // k7e
}

type Path struct {
	ID   string             `json:"id"`
	Job  string             `json:"job"`
	Name string             `json:"name"`
	Ult  string             `json:"ult"`
	Mul  map[string]float64 `json:"mul"`
	Add  map[string]float64 `json:"add"`
}

// Path finds a path of a class, or nil.
func (a *Asc) Path(id, job string) *Path {
	i := slices.IndexFunc(a.Paths, func(p Path) bool { return p.ID == id && p.Job == job })
	if i < 0 {
		return nil
	}
	return &a.Paths[i]
}

// Reached mirrors the client's lb: milestones at or below the level.
func (a *Asc) Reached(level int) int {
	n := 0
	for _, m := range a.Milestones {
		if level >= m {
			n++
		}
	}
	return n
}

// UltScale mirrors the client's w8: +20% ultimate damage per milestone after the first.
func (a *Asc) UltScale(level int) float64 { return 1 + 0.2*math.Max(0, float64(a.Reached(level)-1)) }

// Apply mirrors the client's _R: path multipliers to the power of milestones reached, additions times
// milestones, then the client's rounding. stat maps a stat name to its field.
func (a *Asc) Apply(p *Path, level int, stat func(string) *float64) {
	if p == nil || level < a.Level {
		return
	}
	r := float64(a.Reached(level))
	for k, v := range p.Mul {
		if f := stat(k); f != nil {
			*f *= math.Pow(v, r)
		}
	}
	for k, v := range p.Add {
		if f := stat(k); f != nil {
			*f += v * r
		}
	}
	round := func(k string, unit float64, ceil float64) {
		if f := stat(k); f != nil {
			*f = math.Round(*f*unit) / unit
			if ceil > 0 {
				*f = math.Min(ceil, *f)
			}
		}
	}
	for _, k := range []string{"maxHp", "maxRes", "atk", "matk", "def", "mdef", "atkIntervalMs"} {
		round(k, 1, 0)
	}
	round("crit", 10, 75)
	round("dodge", 10, 40)
	for _, k := range []string{"critDmg", "healPower", "runeCost", "lifesteal"} {
		round(k, 100, 0)
	}
	round("moveMul", 1000, 0)
}
