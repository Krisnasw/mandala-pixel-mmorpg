// Package combat is the damage roll. The client has no damage formula (the server decides), so this is
// the backend's own: attack against defence with ±10% spread and crits.
package combat

import "math"

// Rand is the source of randomness (math/rand/v2 in the world, a fixed sequence in tests).
type Rand interface {
	Float64() float64
}

// Flags on a damage entry, as the client reads them from snap.dm.
const (
	FlagCrit = 1
	FlagMiss = 2
	FlagHeal = 4
)

// Attack describes one hit before the roll.
type Attack struct {
	Atk     float64 // attacker's attack stat
	Mul     float64 // skill or pattern multiplier
	CritPct float64 // chance in percent
	CritDmg float64 // crit multiplier
}

// Hit is a rolled hit.
type Hit struct {
	Amount int
	Flags  int
}

// Roll resolves an attack against a defence: atk × mul × [0.9, 1.1) × 100/(100+def), ×critDmg on a
// crit, at least 1.
func Roll(a Attack, def float64, r Rand) Hit {
	raw := a.Atk * a.Mul * (0.9 + r.Float64()*0.2) * 100 / (100 + max(0, def))
	flags := 0
	if r.Float64()*100 < a.CritPct {
		raw *= a.CritDmg
		flags |= FlagCrit
	}
	return Hit{Amount: max(1, int(math.Round(raw))), Flags: flags}
}
