package world

import (
	"errors"

	"fmt"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/pvp"
	"math"
)

// Duels ({t:"pvp", op:"duel"|"accept"|"decline"|"forfeit"}): a challenge to a player within DUEL_RANGE,
// a DUEL_COUNTDOWN_MS countdown, then the two may hit each other anywhere (the client's oz lets a duel
// through before any zone rule) without tags or hostility. The duel ends when one would die (left at 1 HP),
// forfeits, leaves, walks further than DUEL_LEASH from the other, or after DUEL_MAX_MS (a draw).

const (
	duelRange     = 300.0  // the client's DUEL_RANGE
	duelLeash     = 700.0  // DUEL_LEASH
	duelCountdown = 3000   // DUEL_COUNTDOWN_MS
	duelMaxMs     = 120000 // DUEL_MAX_MS
	duelGapMs     = 5000   // DUEL_CHALLENGE_GAP_MS
	duelInviteMs  = 15000  // shortcut: the client shows any ms it is sent and has no constant of its own
)

var (
	errDuelBusy  = errors.New("One of you is already in a duel")
	errDuelFar   = errors.New("Too far away to challenge")
	errDuelWait  = errors.New("Wait a moment before challenging again")
	errDuelNone  = errors.New("Nobody has challenged you")
	errNotInDuel = errors.New("You are not in a duel")
)

type duelState struct {
	with          int64
	starts, until int64
}

type duelInvite struct {
	from  int64
	until int64
}

// dueling: a and v are in a duel with each other and its countdown is over.
func (w *World) dueling(a, v *Player, now int64) bool {
	return a.duel != nil && v.duel != nil && a.duel.with == v.char.ID && v.duel.with == a.char.ID && now >= a.duel.starts
}

func (w *World) duelOp(p *Player, in Input) error {
	now := w.nowMs()
	switch in.Op {
	case "duel":
		o := w.players[in.ID]
		switch {
		case o == nil || o == p || o.zone != p.zone || !o.alive() || !p.alive():
			return errNotThere
		case p.duel != nil || o.duel != nil:
			return errDuelBusy
		case math.Hypot(o.x-p.x, o.y-p.y) > duelRange:
			return errDuelFar
		case now-p.lastChallenge < duelGapMs:
			return errDuelWait
		}
		p.lastChallenge = now
		w.duelInvites[o.char.ID] = duelInvite{from: p.char.ID, until: now + duelInviteMs}
		w.send(o.conn, map[string]any{"t": "dinv", "from": p.char.Name, "id": p.char.ID, "ms": duelInviteMs})
		w.sys(p, "", "You challenged "+o.char.Name+" to a duel.")
	case "accept", "decline":
		inv, ok := w.duelInvites[p.char.ID]
		delete(w.duelInvites, p.char.ID)
		o := w.players[inv.from]
		if !ok || now > inv.until || o == nil {
			return errDuelNone
		}
		if in.Op == "decline" {
			w.sys(o, "", p.char.Name+" declined the duel.")
			return nil
		}
		switch {
		case p.duel != nil || o.duel != nil:
			return errDuelBusy
		case o.zone != p.zone || math.Hypot(o.x-p.x, o.y-p.y) > duelRange:
			return errDuelFar
		}
		starts := now + duelCountdown
		for _, pair := range [][2]*Player{{p, o}, {o, p}} {
			pair[0].duel = &duelState{with: pair[1].char.ID, starts: starts, until: starts + duelMaxMs}
			w.send(pair[0].conn, map[string]any{"t": "duel", "with": pair[1].char.Name, "id": pair[1].char.ID,
				"starts": starts, "ends": starts + duelMaxMs})
		}
	case "forfeit":
		if p.duel == nil {
			return errNotInDuel
		}
		if o := w.players[p.duel.with]; o != nil {
			if now >= p.duel.starts {
				w.duelRecord(o, p)
			}
			w.endDuel(o, p, p.char.Name+" forfeits the duel.")
		}
	}
	return nil
}

// endDuel closes a duel with a winner (nil for a draw on both sides); why goes to both.
func (w *World) endDuel(winner, loser *Player, why string) {
	for _, pair := range [][2]*Player{{winner, loser}, {loser, winner}} {
		p, o := pair[0], pair[1]
		if p == nil || p.duel == nil {
			continue
		}
		p.duel = nil
		if p.attacking && p.target == o.char.ID {
			p.attacking = false
		}
		w.send(p.conn, map[string]any{"t": "duel", "id": o.char.ID, "result": why})
	}
}

// duelLost is called when a dueller takes a blow that would kill: the duel ends there instead.
func (w *World) duelLost(loser, winner *Player) {
	loser.hp, loser.hpDirty = 1, true
	w.duelRecord(winner, loser)
	w.endDuel(winner, loser, fmt.Sprintf("%s won the duel against %s.", winner.char.Name, loser.char.Name))
}

// duelRecord counts a decided duel (a win, a forfeit, or leaving) and moves both ratings.
func (w *World) duelRecord(winner, loser *Player) {
	d := pvp.RatingDelta(winner.pvp.Rating, loser.pvp.Rating)
	winner.pvp.Rating, winner.pvp.DuelsWon = winner.pvp.Rating+d, winner.pvp.DuelsWon+1
	loser.pvp.Rating, loser.pvp.DuelsLost = max(0, loser.pvp.Rating-d), loser.pvp.DuelsLost+1
	w.save(winner.char.ID, winner.progress())
	w.save(loser.char.ID, loser.progress())
}

// tickDuels ends duels that ran out of time or whose players drifted apart, and drops stale challenges.
func (w *World) tickDuels(now int64) {
	for id, inv := range w.duelInvites {
		if now > inv.until {
			delete(w.duelInvites, id)
		}
	}
	for _, p := range w.players {
		if p.duel == nil {
			continue
		}
		o := w.players[p.duel.with]
		if o == nil || p.char.ID > o.char.ID { // each duel once, from its lower id
			continue
		}
		switch {
		case !p.alive() || !o.alive():
			w.endDuel(p, o, fmt.Sprintf("The duel between %s and %s is called off.", p.char.Name, o.char.Name))
		case now >= p.duel.until:
			w.endDuel(p, o, fmt.Sprintf("The duel between %s and %s ends in a draw.", p.char.Name, o.char.Name))
		case o.zone != p.zone || math.Hypot(o.x-p.x, o.y-p.y) > duelLeash:
			w.endDuel(p, o, fmt.Sprintf("The duel between %s and %s ends: they moved too far apart.", p.char.Name, o.char.Name))
		}
	}
}

// leaveDuel: a player leaving the game loses the duel.
func (w *World) leaveDuel(p *Player) {
	delete(w.duelInvites, p.char.ID)
	if p.duel == nil {
		return
	}
	if o := w.players[p.duel.with]; o != nil {
		if w.nowMs() >= p.duel.starts {
			w.duelRecord(o, p)
		}
		w.endDuel(o, p, p.char.Name+" left the duel.")
	}
	p.duel = nil
}
