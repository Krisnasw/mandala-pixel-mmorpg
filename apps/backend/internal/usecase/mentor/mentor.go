// Package mentor is the mentor and apprentice rules: asking, accepting and ending a bond, the Mentor Points an
// apprentice's levels earn, and buying from the mentor shop together with the saved bag. The client states
// who may bond (a mentor is level 100+, an apprentice 69 or less, two apprentices at most, graduation at 70,
// 24 h wait after an early end); the point amounts are the backend's own (the real game's are server-side).
package mentor

import (
	"context"
	"fmt"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/pkg/fault"
)

const (
	MentorLevel     = 100 // the least level of a mentor
	ApprenticeMax   = 69  // the greatest level of an apprentice
	GraduateLevel   = 70  // an apprentice graduates on reaching it
	Slots           = 2   // apprentices a mentor guides at once
	AsksMax         = 10  // requests one character may have waiting
	MilestoneEvery  = 10  // an apprentice's every 10th level pays the mentor
	MilestonePoints = 1   // shortcut: the backend's own amounts, tune with play
	GraduatePoints  = 5
	CooldownMs      = int64(24 * time.Hour / time.Millisecond)
)

// Rule refusals; the wording is the client's own (its notice table matches these).
var (
	ErrNoPlayer  = fault.Invalid("No such player")
	ErrSelf      = fault.Invalid("You cannot be your own mentor")
	ErrAccount   = fault.Invalid("You cannot mentor a character of your own account")
	ErrLevels    = fault.Invalid(fmt.Sprintf("A mentor must be level %d or higher and the apprentice level %d or lower", MentorLevel, ApprenticeMax))
	ErrNotListed = fault.Invalid("That player is not on your mentor list")
	ErrAsked     = fault.Invalid("You already asked that player")
	ErrPoints    = fault.Invalid("Not enough Mentor Points")
)

// Repos is what this usecase needs from storage; the postgres game repository fills it.
type Repos interface {
	MentorChar(ctx context.Context, id int64) (entities.MentorChar, error)
	MentorCharByName(ctx context.Context, name string) (entities.MentorChar, error)
	MentorLinks(ctx context.Context, id int64) ([]entities.MentorLink, error)
	AddMentorRequest(ctx context.Context, mentor, apprentice, askedBy int64, at time.Time) (bool, error)
	BondMentor(ctx context.Context, mentor, apprentice int64, slots int) (bool, error)
	DropMentorLink(ctx context.Context, a, b int64) (found, accepted bool, err error)
	MentorStats(ctx context.Context, id int64) (entities.MentorStats, error)
	AddMentorStats(ctx context.Context, id int64, points, graduates int) error
	SetMentorCooldown(ctx context.Context, id, until int64) error
	SpendMentorPoints(ctx context.Context, id int64, cost int, sage bool) error
	SaveProgress(ctx context.Context, characterID int64, p entities.CharacterProgress, at time.Time) error
}

// Store is filled by *persistence.Provider[Repos].
type Store interface {
	Transact(ctx context.Context, fn func(ctx context.Context, tx Repos) error) error
}

type UseCase struct {
	store Store
	now   func() time.Time
}

// New builds the usecase. now is injected so tests control time.
func New(s Store, now func() time.Time) *UseCase { return &UseCase{store: s, now: now} }

func (uc *UseCase) nowMs() int64 { return uc.now().UnixMilli() }

// View is what the mentor panel shows.
type View struct {
	Links []entities.MentorLink
	Stats entities.MentorStats
}

func (uc *UseCase) List(ctx context.Context, id int64) (v View, err error) {
	err = uc.store.Transact(ctx, func(ctx context.Context, tx Repos) (err error) {
		if v.Links, err = tx.MentorLinks(ctx, id); err != nil {
			return err
		}
		v.Stats, err = tx.MentorStats(ctx, id)
		return err
	})
	return v, err
}

// Asked is a request made, or a bond made at once because the other had already asked.
type Asked struct {
	Me, Other entities.MentorChar
	AsMentor  bool // me is the mentor
	Bonded    bool
}

func (a Asked) pair() (mentor, apprentice entities.MentorChar) {
	if a.AsMentor {
		return a.Me, a.Other
	}
	return a.Other, a.Me
}

// Pair is the mentor and the apprentice of a request or bond.
func (a Asked) Pair() (mentor, apprentice entities.MentorChar) { return a.pair() }

// Ask asks the player called name to be my mentor (I am level 69 or less) or offers to be theirs (I am 100+).
func (uc *UseCase) Ask(ctx context.Context, me int64, name string) (out Asked, err error) {
	err = uc.store.Transact(ctx, func(ctx context.Context, tx Repos) error {
		self, err := tx.MentorChar(ctx, me)
		if err != nil {
			return err
		}
		other, err := tx.MentorCharByName(ctx, name)
		if err == fault.ErrNotFound {
			return ErrNoPlayer
		} else if err != nil {
			return err
		}
		switch {
		case other.ID == self.ID:
			return ErrSelf
		case other.AccountID == self.AccountID:
			return ErrAccount
		case self.Level >= MentorLevel && other.Level <= ApprenticeMax:
			out.AsMentor = true
		case self.Level <= ApprenticeMax && other.Level >= MentorLevel:
		default:
			return ErrLevels
		}
		out.Me, out.Other = self, other
		links, err := tx.MentorLinks(ctx, me)
		if err != nil {
			return err
		}
		waiting := 0
		for _, l := range links {
			switch {
			case l.ID == other.ID && l.Accepted:
				return fault.Invalid(fmt.Sprintf("%s is already bonded with you", other.Name))
			case l.ID == other.ID && l.Incoming: // they asked first: this is an answer
				out.Bonded = true
			case l.ID == other.ID:
				return ErrAsked
			case !l.Accepted && !l.Incoming:
				waiting++
			}
		}
		if waiting >= AsksMax {
			return fault.Invalid(fmt.Sprintf("You have too many requests waiting (%d)", AsksMax))
		}
		mentor, apprentice := out.pair()
		if err := uc.canBond(ctx, tx, mentor, apprentice, out.AsMentor); err != nil {
			return err
		}
		if out.Bonded {
			return uc.bond(ctx, tx, mentor, apprentice)
		}
		added, err := tx.AddMentorRequest(ctx, mentor.ID, apprentice.ID, me, uc.now())
		if err == nil && !added {
			err = ErrAsked
		}
		return err
	})
	return out, err
}

// canBond checks the apprentice has no mentor and no wait, and the mentor a free slot; meMentor says whose
// wording a refusal takes.
func (uc *UseCase) canBond(ctx context.Context, tx Repos, mentor, apprentice entities.MentorChar, meMentor bool) error {
	al, err := tx.MentorLinks(ctx, apprentice.ID)
	if err != nil {
		return err
	}
	for _, l := range al {
		if l.Accepted && l.Mentor {
			return pick(meMentor, "The apprentice already has a mentor", "You already have a mentor")
		}
	}
	st, err := tx.MentorStats(ctx, apprentice.ID)
	if err != nil {
		return err
	}
	if st.CooldownUntil > uc.nowMs() {
		return pick(meMentor, "The apprentice must wait before taking a new mentor", "You must wait before taking a new mentor")
	}
	ml, err := tx.MentorLinks(ctx, mentor.ID)
	if err != nil {
		return err
	}
	n := 0
	for _, l := range ml {
		if l.Accepted && !l.Mentor {
			n++
		}
	}
	if n >= Slots {
		return pick(meMentor, fmt.Sprintf("You already guide %d apprentices", Slots), fmt.Sprintf("The mentor already guides %d apprentices", Slots))
	}
	return nil
}

func pick(first bool, a, b string) error {
	if first {
		return fault.Invalid(a)
	}
	return fault.Invalid(b)
}

func (uc *UseCase) bond(ctx context.Context, tx Repos, mentor, apprentice entities.MentorChar) error {
	ok, err := tx.BondMentor(ctx, mentor.ID, apprentice.ID, Slots)
	if err == nil && !ok {
		err = ErrNotListed
	}
	return err
}

// Accept answers a request someone made to me.
func (uc *UseCase) Accept(ctx context.Context, me, other int64) (a Asked, err error) {
	err = uc.store.Transact(ctx, func(ctx context.Context, tx Repos) error {
		self, err := tx.MentorChar(ctx, me)
		if err != nil {
			return err
		}
		o, err := tx.MentorChar(ctx, other)
		if err == fault.ErrNotFound {
			return ErrNotListed
		} else if err != nil {
			return err
		}
		links, err := tx.MentorLinks(ctx, me)
		if err != nil {
			return err
		}
		found := false
		for _, l := range links {
			if l.ID == other && l.Incoming && !l.Accepted {
				found, a.AsMentor = true, !l.Mentor
			}
		}
		if !found {
			return ErrNotListed
		}
		a.Me, a.Other, a.Bonded = self, o, true
		mentor, apprentice := a.pair()
		if mentor.Level < MentorLevel || apprentice.Level > ApprenticeMax {
			return ErrLevels
		}
		if err := uc.canBond(ctx, tx, mentor, apprentice, a.AsMentor); err != nil {
			return err
		}
		return uc.bond(ctx, tx, mentor, apprentice)
	})
	return a, err
}

// Ended is a request answered or withdrawn, or a bond ended.
type Ended struct {
	Other   entities.MentorLink
	Bond    bool // it was a bond, not a request
	Waiting bool // the apprentice now waits to take a new mentor
}

// Remove declines or cancels a request, or ends a bond. Ending a bond makes the apprentice wait 24 h.
func (uc *UseCase) Remove(ctx context.Context, me, other int64) (e Ended, err error) {
	err = uc.store.Transact(ctx, func(ctx context.Context, tx Repos) error {
		links, err := tx.MentorLinks(ctx, me)
		if err != nil {
			return err
		}
		found := false
		for _, l := range links {
			if l.ID == other {
				e.Other, found = l, true
			}
		}
		if !found {
			return ErrNotListed
		}
		if _, _, err = tx.DropMentorLink(ctx, me, other); err != nil {
			return err
		}
		e.Bond = e.Other.Accepted
		if e.Bond {
			apprentice := me
			if !e.Other.Mentor {
				apprentice = other
			}
			e.Waiting = true
			return tx.SetMentorCooldown(ctx, apprentice, uc.nowMs()+CooldownMs)
		}
		return nil
	})
	return e, err
}

// Event is points earned by a mentor from an apprentice's levels.
type Event struct {
	Mentor, Apprentice entities.MentorChar
	Level              int
	Points             int
	Graduated          bool
}

// Levelled credits the apprentice's mentor for the levels from+1..to just gained: a point per 10th level
// below 70, and the graduation (the bond ends) on reaching 70. No bond, no events.
func (uc *UseCase) Levelled(ctx context.Context, apprentice int64, from, to int) (evs []Event, err error) {
	if to <= from || from >= GraduateLevel {
		return nil, nil
	}
	err = uc.store.Transact(ctx, func(ctx context.Context, tx Repos) error {
		links, err := tx.MentorLinks(ctx, apprentice)
		if err != nil {
			return err
		}
		var mentorID int64
		for _, l := range links {
			if l.Accepted && l.Mentor {
				mentorID = l.ID
			}
		}
		if mentorID == 0 {
			return nil
		}
		m, err := tx.MentorChar(ctx, mentorID)
		if err != nil {
			return err
		}
		a, err := tx.MentorChar(ctx, apprentice)
		if err != nil {
			return err
		}
		points, grads := 0, 0
		for l := from + 1; l <= min(to, GraduateLevel); l++ {
			switch {
			case l == GraduateLevel:
				evs = append(evs, Event{Mentor: m, Apprentice: a, Level: GraduateLevel, Points: GraduatePoints, Graduated: true})
				points, grads = points+GraduatePoints, 1
			case l%MilestoneEvery == 0:
				evs = append(evs, Event{Mentor: m, Apprentice: a, Level: l, Points: MilestonePoints})
				points += MilestonePoints
			}
		}
		if points == 0 {
			return nil
		}
		if err := tx.AddMentorStats(ctx, mentorID, points, grads); err != nil {
			return err
		}
		if grads > 0 {
			_, _, err = tx.DropMentorLink(ctx, mentorID, apprentice)
		}
		return err
	})
	return evs, err
}

// Buy takes the points of a shop line and saves the character with what it bought, in one transaction.
func (uc *UseCase) Buy(ctx context.Context, id int64, cost int, sage bool, progress entities.CharacterProgress) error {
	return uc.store.Transact(ctx, func(ctx context.Context, tx Repos) error {
		if err := tx.SpendMentorPoints(ctx, id, cost, sage); err != nil {
			if err == fault.ErrConflict {
				return ErrPoints
			}
			return err
		}
		return tx.SaveProgress(ctx, id, progress, uc.now())
	})
}
