package profession

import (
	"encoding/json"
	"fmt"
)

// Yield is an item and an amount, exported by the client as the array [base, n].
type Yield struct {
	Base string
	N    int
}

func (y *Yield) UnmarshalJSON(b []byte) error {
	var a []json.RawMessage
	if err := json.Unmarshal(b, &a); err != nil || len(a) != 2 {
		return fmt.Errorf("yield: want [base, n]")
	}
	if err := json.Unmarshal(a[0], &y.Base); err != nil {
		return err
	}
	return json.Unmarshal(a[1], &y.N)
}

// Seed is a garden seed (qb): the harvest it grows into.
type Seed struct {
	Name   string `json:"name"`
	Yields Yield  `json:"yields"`
}

// Furniture is one piece of home furniture (Vb).
type Furniture struct {
	Name  string `json:"name"`
	Price int64  `json:"price"`
	Bed   bool   `json:"bed"`
}

// HomeRules are the client's housing tables: the furniture and seeds, the floor furniture may stand on
// (T_), the furniture cap (cce), the garden plots (tq, _qe) and the growing and resting times (ix, gDe, nq).
type HomeRules struct {
	Seeds map[string]Seed      `json:"seeds"`
	Furn  map[string]Furniture `json:"furn"`
	Rect  struct {
		X0, Y0, X1, Y1 int
	} `json:"rect"`
	Max       int     `json:"max"`
	Plots     int     `json:"plots"`
	PlotTiles [][]int `json:"plotTiles"`
	GrowMs    int64   `json:"growMs"`
	RestMs    int64   `json:"restMs"`
	RestEvery int64   `json:"restEvery"`
}

// InRect reports whether a tile is on the floor furniture may stand on.
func (h *HomeRules) InRect(tx, ty int) bool {
	return tx >= h.Rect.X0 && tx <= h.Rect.X1 && ty >= h.Rect.Y0 && ty <= h.Rect.Y1
}

// OnPlot reports whether a tile is a garden plot.
func (h *HomeRules) OnPlot(tx, ty int) bool {
	for _, t := range h.PlotTiles {
		if len(t) == 2 && t[0] == tx && t[1] == ty {
			return true
		}
	}
	return false
}

// SeasonReward is what a season level gives (C_): gold, an item, a weapon glow, a title.
type SeasonReward struct {
	Gold  int64  `json:"gold"`
	Item  *Yield `json:"item"`
	Aura  string `json:"aura"`
	Title string `json:"title"`
}

// SeasonRules are the client's season pass tables (bDe, Zu, Bp, rq, C_).
type SeasonRules struct {
	Gain    map[string]int `json:"gain"`
	Levels  int            `json:"levels"`
	XP      int            `json:"xp"`      // experience per level
	Ms      int64          `json:"ms"`      // season length
	Rewards []SeasonReward `json:"rewards"` // level 1..Levels
}

// ID is the season a moment falls in (hce): seasons count from 1 since the epoch.
func (s *SeasonRules) ID(now int64) int { return int(now/s.Ms) + 1 }

// Level is the season level an experience total reaches (rw).
func (s *SeasonRules) Level(xp int) int { return min(s.Levels, xp/s.XP) }
