// Package progression is EXP and levels, on the client's EXP curve.
package progression

// Curve gives the EXP needed to go from a level to the next; 0 means the level is the cap.
type Curve interface {
	ExpToNext(level int) int64
}

// Result is a character's level and EXP after gaining some.
type Result struct {
	Level   int
	Exp     int64 // EXP into the current level
	Leveled int   // levels gained
}

// Gain adds EXP and carries every full bar into a level. At the cap EXP keeps accumulating but no level
// is gained.
func Gain(level int, exp, gain int64, c Curve) Result {
	r := Result{Level: level, Exp: exp + max(0, gain)}
	for {
		need := c.ExpToNext(r.Level)
		if need <= 0 || r.Exp < need {
			return r
		}
		r.Exp -= need
		r.Level++
		r.Leveled++
	}
}

// KillExp is the EXP for killing a monster: full value, or a tenth (at least 1) when the killer is 10 or
// more levels above it, so farming low zones is not worth it.
func KillExp(killerLevel, monsterLevel int, base int64) int64 {
	if killerLevel-monsterLevel >= 10 {
		return max(1, base/10)
	}
	return base
}
