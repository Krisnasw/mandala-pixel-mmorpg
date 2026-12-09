// Package pvp ports the client's open-PvP rules: who may attack whom (its oz and lz), the zone rule (rB,
// sz), honour for a kill and the bounty streak. Pure: no I/O, no clock; callers pass the time.
package pvp

import "math"

// Constants named after the client's (apps/client/src/app.js).
const (
	DamageMul     = 0.6         // FCe: damage dealt to a player is scaled by this
	RepeatMs      = 10 * 60_000 // hT: the same victim pays no honour again within this time
	HonorPerKill  = 10          // qCe
	HonorLevelGap = 10          // ele: a victim this many levels below the killer is a weak victim
	StatusMul     = 0.5         // XR: power (pow and damage-over-time statuses) and duration against a player
	BountyStreak  = 5           // streak: kills in a row that put a bounty on the killer
	BountyHonor   = 30          // eCe: honour for ending a bounty
	TagMs         = 10_000      // JPe: both sides of a hit are "tagged" this long
	RatingK       = 24          // ale: the rating swing of ratingDelta
)

// Rule is what a zone allows (the client's rB).
type Rule string

const (
	Safe Rule = "safe"
	Duel Rule = "duel" // duels only; not implemented by the backend yet
	Open Rule = "open" // the Depths
)

// RuleOf is rB: a zone with a depth is open, a zone on the duel list allows duels, any other is safe.
func RuleOf(depth, duelZone bool) Rule {
	switch {
	case depth:
		return Open
	case duelZone:
		return Duel
	}
	return Safe
}

// RuleAt is sz: the sanctuary of an open zone is safe.
func RuleAt(rule Rule, inSanctuary bool) Rule {
	if rule == Open && inSanctuary {
		return Safe
	}
	return rule
}

// Mode is how a player meets other players (the client's oB).
type Mode string

const (
	Peaceful Mode = "peaceful"
	Prepared Mode = "prepared"
	Predator Mode = "predator"
)

// CleanMode is iz: anything unknown is prepared.
func CleanMode(s string) Mode {
	switch m := Mode(s); m {
	case Peaceful, Prepared, Predator:
		return m
	}
	return Prepared
}

// ModeBlock is lz: why a player in this mode may not attack a target, "" when it may.
func ModeBlock(m Mode, targetHostile bool) string {
	switch {
	case m == Peaceful:
		return "You are in peaceful mode"
	case m == Prepared && !targetHostile:
		return "That player is not hostile (you are in prepared mode)"
	}
	return ""
}

// Fighter is one side of an attack, as oz reads it. Zero party and guild mean none.
type Fighter struct {
	ID          int64
	Party       int64
	Guild       int64
	TagUntil    int64 // ms; tagged while now is before it
	ShieldUntil int64 // ms; protected while now is before it
	InTown      bool  // the client's dT at the fighter's place
	InSanctuary bool  // the client's sB at the fighter's place
}

// Block is oz outside the arena and duels: why e may not attack a ("" when it may). rule is the zone's
// rule (RuleOf), now in ms.
func Block(e, a Fighter, rule Rule, now int64) string {
	switch {
	case e.ID == a.ID:
		return "You cannot attack yourself"
	case e.Party != 0 && e.Party == a.Party:
		return "You cannot attack a member of your party"
	case rule == Safe:
		return "Fighting other players is not allowed here"
	case e.InTown || a.InTown:
		return "Fighting is not allowed in town"
	case rule != Open:
		return "Only duels are allowed here"
	case e.Guild != 0 && e.Guild == a.Guild:
		return "You cannot attack a member of your guild"
	}
	eTag, aTag := e.TagUntil > now, a.TagUntil > now
	switch {
	case a.InSanctuary && !aTag:
		return "That player is in the sanctuary"
	case e.InSanctuary && !eTag && !aTag:
		return "You cannot fight from the sanctuary"
	case now < a.ShieldUntil:
		return "That player is protected for a moment"
	}
	return ""
}

// WeakVictim is VCe: a victim at least HonorLevelGap levels below the killer pays no honour.
func WeakVictim(killerLevel, victimLevel int) bool { return victimLevel <= killerLevel-HonorLevelGap }

// RatingDelta is eBe: the rating a winner gains over a loser (at least 1).
func RatingDelta(winner, loser int) int {
	expected := 1 / (1 + math.Pow(10, float64(loser-winner)/400))
	return max(1, int(math.Round(RatingK*(1-expected))))
}

// KillHonor is the honour a kill is worth: HonorPerKill, nothing for a weak victim or the same victim
// again within RepeatMs (lastKill is when the killer last killed this victim, 0 for never).
func KillHonor(killerLevel, victimLevel int, lastKill, now int64) int {
	if WeakVictim(killerLevel, victimLevel) || (lastKill != 0 && now-lastKill < RepeatMs) {
		return 0
	}
	return HonorPerKill
}

// Streak is the kill streak after a kill and whether it just put a bounty on the killer.
func Streak(streak int) (next int, bounty bool) {
	next = streak + 1
	return next, next == BountyStreak
}
