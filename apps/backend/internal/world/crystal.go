package world

import (
	"errors"
	"fmt"
	"strings"
)

// Red crystals ({t:"obj", op:"gather", key} on a "crystal" object, the client's Diamonds.gather): the Depths hold
// crystal areas (objects of kind "crystal", ten to an area). A gather pays Red Diamonds (shop.go shopState.RD)
// up to a daily cap and the crystal grows back for that player after a while; the client keeps the regrowth
// timers from the "crystals" message and the day's count from life.dm.
// shortcut: no guild territory, so nobody holds a Depths: the double pay and the +20 a held Depths adds to the
// cap never apply; the gather is instant, the client's channel bar ("rdChan") is not enforced.

const (
	crystalRD       = 5          // RD a crystal pays (the client's "rdGot": +5)
	crystalDayCap   = 50         // K9e: RD a day before any Depths is held
	crystalRegrowMs = 3 * 60_000 // zU: rdRespawnMin's default
	crystalPrefix   = "crystal:"
)

var (
	errCrystalGrowing = errors.New("This red crystal is still growing back")
	errNoDepths       = errors.New("Red crystals grow only in the Depths")
)

// dmState is today's gather count (life.dm): the UTC day and the Red Diamonds gathered on it.
type dmState struct {
	Day int64 `json:"day"`
	G   int64 `json:"g"`
}

func (w *World) gatherCrystal(p *Player, id string) error {
	now := w.nowMs()
	switch {
	case !w.deps.Data.IsDepths(p.zone.def.ID):
		return errNoDepths
	case !w.nearNPC(p, id):
		return errNotNear
	case p.nodeCd[id] > now:
		return errCrystalGrowing
	}
	if d := day(now); p.life.DM.Day != d {
		p.life.DM.Day, p.life.DM.G = d, 0
	}
	n := min(crystalRD, crystalDayCap-p.life.DM.G)
	if n <= 0 {
		return fmt.Errorf("You have gathered today's Red Diamonds (%d). More tomorrow.", crystalDayCap)
	}
	p.life.DM.G += n
	p.shop.RD += n
	p.nodeCd[id] = now + crystalRegrowMs
	w.sendCrystals(p)
	w.send(p.conn, map[string]any{"t": "rd", "n": p.shop.RD, "d": n, "why": "gather"})
	w.sys(p, "", fmt.Sprintf("+%d Red Diamonds. %d more today.", n, crystalDayCap-p.life.DM.G))
	w.sendLife(p)
	w.save(p.char.ID, p.progress())
	return nil
}

// sendCrystals tells the client which crystals are still growing back and for how long ([id, 0, ms left]); it
// replaces the client's whole list, so grown-back ones leave it. Nothing is sent while none ever grew.
func (w *World) sendCrystals(p *Player) {
	now := w.nowMs()
	list := [][]any{}
	for id, at := range p.nodeCd {
		if strings.HasPrefix(id, crystalPrefix) && at > now {
			list = append(list, []any{id, 0, at - now})
		}
	}
	if len(list) > 0 || p.crystalSent {
		p.crystalSent = len(list) > 0
		w.send(p.conn, map[string]any{"t": "crystals", "list": list})
	}
}
