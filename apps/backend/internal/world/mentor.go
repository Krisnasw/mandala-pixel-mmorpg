package world

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/pkg/fault"
	mentoruc "github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/usecase/mentor"
)

// Mentors ({t:"mentor", op}): a level 100+ mentor guides up to two apprentices of level 69 or less. Bonds and
// Mentor Points reach offline characters, so they live in the database (the mentor usecase); calls run off
// the lock (mentorAsync) and what they return is applied under it, like friends. In a shared party on one map
// the apprentice earns +10% EXP from kills (the client's "Mentor bond" text).

const mentorExpPct = 0.10 // the client's mn.asApprentice shows 10%

var (
	errMentorOp   = errors.New("Unknown mentor command")
	errMentorShop = errors.New("Not sold here")
	errMentorOwn  = errors.New("You already own that title")
)

// mentorStore is the mentor usecase.
type mentorStore interface {
	List(ctx context.Context, id int64) (mentoruc.View, error)
	Ask(ctx context.Context, me int64, name string) (mentoruc.Asked, error)
	Accept(ctx context.Context, me, other int64) (mentoruc.Asked, error)
	Remove(ctx context.Context, me, other int64) (mentoruc.Ended, error)
	Levelled(ctx context.Context, apprentice int64, from, to int) ([]mentoruc.Event, error)
	Buy(ctx context.Context, id int64, cost int, sage bool, progress entities.CharacterProgress) error
}

// mentorState is what the world remembers of the last list.
type mentorState struct {
	loaded bool
	stats  entities.MentorStats
	mentor int64   // my mentor, 0 without one
	ids    []int64 // everyone on my list, for presence
}

// mentorAsync runs a store call off the lock; the func it returns (if any) runs under the lock.
func (w *World) mentorAsync(call func(ctx context.Context) func()) {
	if w.deps.Mentor == nil {
		return
	}
	w.saves.Add(1)
	go func() {
		defer w.saves.Done()
		ctx, cancel := context.WithTimeout(context.Background(), saveTimout)
		defer cancel()
		if apply := call(ctx); apply != nil {
			w.mu.Lock()
			defer w.mu.Unlock()
			apply()
		}
	}()
}

// mentorFailed refuses with the rule's own wording, or logs a store failure.
func (w *World) mentorFailed(id int64, what string, err error) {
	var v *fault.ValidationError
	if errors.As(err, &v) {
		if p := w.players[id]; p != nil {
			w.refuse(p, err)
		}
		return
	}
	w.storeFailed(id, what, err)
}

func (w *World) notice(id int64, text string) {
	if p := w.players[id]; p != nil {
		w.sys(p, "", text)
	}
}

// mentorOp handles {t:"mentor", op, id, name, item}.
func (w *World) mentorOp(p *Player, in Input) {
	id, other, st := p.char.ID, in.ID, w.deps.Mentor
	if st == nil {
		w.refuse(p, errNotYet)
		return
	}
	switch in.Op {
	case "list":
		w.refreshMentor(id)
	case "ask":
		name := in.Name
		w.mentorAsync(func(ctx context.Context) func() {
			a, err := st.Ask(ctx, id, name)
			return func() {
				if err != nil {
					w.mentorFailed(id, "mentor ask", err)
					return
				}
				mentor, apprentice := a.Pair()
				switch {
				case a.Bonded:
					w.bonded(mentor, apprentice)
				case a.AsMentor:
					w.notice(id, fmt.Sprintf("Mentor request sent to %s.", a.Other.Name))
					w.notice(a.Other.ID, fmt.Sprintf("%s offers to be your mentor. Open the friends list to answer.", a.Me.Name))
				default:
					w.notice(id, fmt.Sprintf("Mentor request sent to %s.", a.Other.Name))
					w.notice(a.Other.ID, fmt.Sprintf("%s asks you to be their mentor. Open the friends list to answer.", a.Me.Name))
				}
				w.refreshMentor(id)
				w.refreshMentor(a.Other.ID)
			}
		})
	case "accept":
		w.mentorAsync(func(ctx context.Context) func() {
			a, err := st.Accept(ctx, id, other)
			return func() {
				if err != nil {
					w.mentorFailed(id, "mentor accept", err)
					w.refreshMentor(id)
					return
				}
				mentor, apprentice := a.Pair()
				w.bonded(mentor, apprentice)
			}
		})
	case "decline", "remove":
		w.mentorAsync(func(ctx context.Context) func() {
			e, err := st.Remove(ctx, id, other)
			return func() {
				if err != nil {
					w.mentorFailed(id, "mentor "+in.Op, err)
					w.refreshMentor(id)
					return
				}
				me := ""
				if q := w.players[id]; q != nil {
					me = q.char.Name
				}
				if e.Bond {
					text := fmt.Sprintf("The mentorship between %s and %s has ended.", me, e.Other.Name)
					if e.Other.Mentor {
						text = fmt.Sprintf("The mentorship between %s and %s has ended.", e.Other.Name, me)
					}
					w.notice(id, text)
					w.notice(other, text)
				} else if in.Op == "decline" || e.Other.Incoming {
					w.notice(other, fmt.Sprintf("The mentor request with %s was removed.", me))
				}
				w.refreshMentor(id)
				w.refreshMentor(other)
			}
		})
	case "buy":
		if err := w.mentorBuy(p, in.Item); err != nil {
			w.refuse(p, err)
		}
	default:
		w.refuse(p, errMentorOp)
	}
}

func (w *World) bonded(mentor, apprentice entities.MentorChar) {
	text := fmt.Sprintf("%s is now the mentor of %s.", mentor.Name, apprentice.Name)
	for _, id := range []int64{mentor.ID, apprentice.ID} {
		w.notice(id, text)
		w.refreshMentor(id)
	}
}

// refreshMentor sends id the panel ({t:"mentor", v}): the list, the wait before a new mentor and the points.
func (w *World) refreshMentor(id int64) {
	if w.players[id] == nil || w.deps.Mentor == nil {
		return
	}
	w.mentorAsync(func(ctx context.Context) func() {
		v, err := w.deps.Mentor.List(ctx, id)
		if err != nil {
			w.deps.Log.Printf("world: mentor list for %d: %v", id, err)
			return nil
		}
		return func() {
			p := w.players[id]
			if p == nil {
				return
			}
			p.mentor = mentorState{loaded: true, stats: v.Stats, ids: []int64{}}
			list := make([]map[string]any, 0, len(v.Links))
			for _, l := range v.Links {
				state, role := "out", "apprentice"
				switch {
				case l.Accepted:
					state = "bond"
				case l.Incoming:
					state = "in"
				}
				if l.Mentor {
					role = "mentor"
					if l.Accepted {
						p.mentor.mentor = l.ID
					}
				}
				p.mentor.ids = append(p.mentor.ids, l.ID)
				e := map[string]any{"id": l.ID, "name": l.Name, "level": l.Level, "job": l.Job, "state": state,
					"role": role, "online": false}
				if o := w.players[l.ID]; o != nil {
					e["online"], e["level"], e["zone"] = true, o.char.Level, o.zone.def.ID
				}
				list = append(list, e)
			}
			w.send(p.conn, map[string]any{"t": "mentor", "v": map[string]any{"list": list,
				"cooldownUntil": v.Stats.CooldownUntil, "points": v.Stats.Points, "earned": v.Stats.Earned,
				"graduates": v.Stats.Graduates}})
		}
	})
}

// mentorBuy spends Mentor Points on a shop line. The points come off the cached total (it can only lag
// behind the database's, never run ahead), and the bag and the points commit together.
func (w *World) mentorBuy(p *Player, id string) error {
	line := w.deps.Data.Mentor.Line(id)
	switch {
	case line == nil:
		return errMentorShop
	case !p.mentor.loaded:
		return errTryLater
	case line.Title != "" && p.mentor.stats.Sage:
		return errMentorOwn
	case p.mentor.stats.Points < line.Cost:
		return fmt.Errorf("Not enough Mentor Points: %s costs %d.", line.Name, line.Cost)
	}
	if line.Base != "" {
		trial := item.Bag{Inv: slices.Clone(p.bag.Inv), Eq: p.bag.Eq}
		if _, lost := w.deps.Data.Items.Add(&trial, []item.Item{{Base: line.Base, Ilvl: 1, Aff: []item.Affix{}, Qty: line.Qty}}, newUID); lost > 0 {
			return item.ErrBagFull
		}
		p.bag.Inv = trial.Inv
		w.sendInv(p)
		w.sys(p, "", fmt.Sprintf("Bought %s for %d Mentor Points.", line.Name, line.Cost))
	} else {
		p.mentor.stats.Sage = true
		w.count(p, "mentor", 1) // unlocks the Sage Mentor title (saved with the progress below)
		w.sys(p, "", fmt.Sprintf("Title unlocked: %s. Wear it from the journal.", line.Name))
	}
	p.mentor.stats.Points -= line.Cost
	cost, sage, prog, pid := line.Cost, line.Title != "", p.progress(), p.char.ID
	w.persistChar(pid, func(ctx context.Context) func() {
		if err := w.deps.Mentor.Buy(ctx, pid, cost, sage, prog); err != nil {
			w.deps.Log.Printf("world: mentor buy for %d: %v", pid, err)
		}
		return func() { w.refreshMentor(pid) }
	})
	return nil
}

// mentorLevelled credits a mentor for the levels an apprentice just gained (called by gainExp).
func (w *World) mentorLevelled(p *Player, from, to int) {
	if w.deps.Mentor == nil || p.mentor.mentor == 0 && p.mentor.loaded {
		return
	}
	id := p.char.ID
	w.mentorAsync(func(ctx context.Context) func() {
		evs, err := w.deps.Mentor.Levelled(ctx, id, from, to)
		if err != nil {
			w.deps.Log.Printf("world: mentor levels for %d: %v", id, err)
			return nil
		}
		return func() {
			for _, e := range evs {
				if e.Graduated {
					w.notice(e.Mentor.ID, fmt.Sprintf("%s has graduated at level %d. You earned %d Mentor Points.", e.Apprentice.Name, e.Level, e.Points))
					w.notice(id, fmt.Sprintf("You have graduated! Your apprenticeship with %s is complete.", e.Mentor.Name))
				} else {
					w.notice(e.Mentor.ID, fmt.Sprintf("Your apprentice %s reached level %d. You earned %d Mentor Points.", e.Apprentice.Name, e.Level, e.Points))
				}
			}
			if len(evs) > 0 {
				w.refreshMentor(id)
				w.refreshMentor(evs[0].Mentor.ID)
			}
		}
	})
}

// mentorBonus is the extra EXP share an apprentice earns while their mentor is in the same party and map.
func (w *World) mentorBonus(p *Player) float64 {
	if p.mentor.mentor == 0 || p.party == 0 {
		return 0
	}
	if m := w.players[p.mentor.mentor]; m != nil && m.party == p.party && m.zone == p.zone {
		return mentorExpPct
	}
	return 0
}
