package world

import (
	"errors"
	"fmt"
	"slices"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
)

// The season pass: 30 levels over a 42-day season, experience from activities (the client's SEASON_GAIN),
// every level claimed once for its reward. A new season starts the pass again. Other features credit it
// with w.seasonGain(p, kind) (raid, rift, mission); dungeon clears, world bosses, one-time quests and the
// first login of a day already do.

var (
	errSeasonLevel = errors.New("Unknown season level")
	errSeasonNot   = errors.New("You have not reached that season level")
	errClaimed     = errors.New("Already claimed")
)

// seasonState is the client's life.season.
type seasonState struct {
	ID      int   `json:"id"`
	XP      int   `json:"xp"`
	Claimed []int `json:"claimed"`
}

// seasonSync starts the pass over when the season it belongs to is over.
func (w *World) seasonSync(p *Player) {
	s := &p.life.Season
	if id := w.deps.Data.Life.Season.ID(w.nowMs()); s.ID != id {
		*s = seasonState{ID: id, Claimed: []int{}}
	}
	if s.Claimed == nil {
		s.Claimed = []int{}
	}
}

// seasonGain credits an activity's season experience (the client's SEASON_GAIN) and tells of a new level.
func (w *World) seasonGain(p *Player, kind string) {
	r := &w.deps.Data.Life.Season
	w.seasonSync(p)
	s := &p.life.Season
	before := r.Level(s.XP)
	s.XP = min(r.Levels*r.XP, s.XP+r.Gain[kind])
	if lv := r.Level(s.XP); lv > before {
		w.sys(p, "", fmt.Sprintf("Season level %d reached. Claim it in the Life panel.", lv))
	}
	w.sendLife(p)
	w.save(p.char.ID, p.progress())
}

// seasonLogin credits the first login of each UTC day.
func (w *World) seasonLogin(p *Player) {
	if d := day(w.nowMs()); p.life.SeasonLogin != d {
		p.life.SeasonLogin = d
		w.seasonGain(p, "login")
	}
}

// seasonClaim hands out the reward of one reached level, once (the client's "claim").
func (w *World) seasonClaim(p *Player, level int) error {
	r := &w.deps.Data.Life.Season
	w.seasonSync(p)
	s := &p.life.Season
	switch {
	case level < 1 || level > r.Levels:
		return errSeasonLevel
	case r.Level(s.XP) < level:
		return errSeasonNot
	case slices.Contains(s.Claimed, level):
		return errClaimed
	}
	rw := r.Rewards[level-1]
	trial := p.bag.Clone()
	if rw.Item != nil {
		if _, lost := w.deps.Data.Items.Add(&trial, []item.Item{plainItem(rw.Item.Base, rw.Item.N)}, newUID); lost > 0 {
			return item.ErrBagFull
		}
	}
	p.bag = trial
	p.char.Gold += rw.Gold
	if rw.Aura != "" && !slices.Contains(p.life.Auras, rw.Aura) {
		p.life.Auras = append(p.life.Auras, rw.Aura)
	}
	if rw.Title != "" && !slices.Contains(p.life.Titles, rw.Title) {
		p.life.Titles = append(p.life.Titles, rw.Title)
	}
	s.Claimed = append(s.Claimed, level)
	w.sendInv(p)
	w.sendLife(p)
	w.save(p.char.ID, p.progress())
	return nil
}
