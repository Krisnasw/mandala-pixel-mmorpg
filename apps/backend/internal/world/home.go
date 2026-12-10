package world

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/gamedata"
)

// Homes. A home is a private copy of the client's "h_home" map, one per owner, made when somebody goes
// in and dropped when the last one leaves. The owner's furniture, garden and rest time live in the life
// state (the client's life.home); visitors see them through {t:"home"} and can change nothing.
// shortcut: only an online owner can be visited and a home closes when its owner logs off; offline homes
// need a character lookup by name, add it when visiting friends who are away matters.

const (
	homeMap      = "h_home"
	homeSteward  = "steward:eldoria"
	bedReach     = 96.0 // how close to a bed you lie down: three tiles
	restedStatus = "rested"
)

var (
	errStewardFar  = errors.New("Speak with the Housing Steward in Eldoria") // the client's stewardTalk
	errNotOnline   = errors.New("That adventurer is not online")
	errNotHome     = errors.New("You are not in a home")
	errPlaceOwn    = errors.New("Furniture is placed in your own home")
	errMoveOwn     = errors.New("Furniture is moved in your own home")
	errNotFurn     = errors.New("That is not furniture")
	errNoFit       = errors.New("It does not fit there")
	errOccupied    = errors.New("Something is already there")
	errNothingHere = errors.New("There is nothing there")
	errPlantOwn    = errors.New("Plant in your own garden")
	errPlot        = errors.New("Unknown plot")
	errPlotUsed    = errors.New("Something already grows there")
	errNotSeed     = errors.New("That is not a seed")
	errHarvestOwn  = errors.New("Harvest your own garden")
	errNoCrop      = errors.New("Nothing grows there")
	errNotRipe     = errors.New("It is not ripe yet")
	errRestOwn     = errors.New("Rest in your own bed")
	errNearBed     = errors.New("Lie down next to your bed")
	errNotTired    = errors.New("You are not tired yet")
	errHomeNow     = errors.New("You cannot go home now")
)

type homeFurn struct {
	Base string `json:"base"`
	TX   int    `json:"tx"`
	TY   int    `json:"ty"`
}

type plot struct {
	Seed string `json:"seed"`
	At   int64  `json:"at"`
}

// homeState is the client's life.home: furniture, the garden plots (null when bare) and the last rest.
type homeState struct {
	Furn   []homeFurn `json:"furn"`
	Garden []*plot    `json:"garden"`
	RestAt int64      `json:"restAt"`
}

// cleanHome drops what the client's kDe would: unknown furniture, tiles off the floor, extra pieces and plots.
func (w *World) cleanHome(h *homeState) {
	r := &w.deps.Data.Life.Home
	furn := []homeFurn{}
	for _, f := range h.Furn {
		if _, ok := r.Furn[f.Base]; ok && r.InRect(f.TX, f.TY) && len(furn) < r.Max {
			furn = append(furn, f)
		}
	}
	h.Furn = furn
	garden := make([]*plot, r.Plots)
	for i := 0; i < min(r.Plots, len(h.Garden)); i++ {
		if g := h.Garden[i]; g != nil {
			if _, ok := r.Seeds[g.Seed]; ok {
				garden[i] = g
			}
		}
	}
	h.Garden = garden
	h.RestAt = max(0, h.RestAt)
}

func homeKey(owner int64) string { return fmt.Sprintf("%s#%d", homeMap, owner) }

// inOwnHome checks the player stands in a home of its own; why is said when it is in somebody else's.
func inOwnHome(p *Player, why error) error {
	switch {
	case p.zone.home == 0:
		return errNotHome
	case p.zone.home != p.char.ID:
		return why
	}
	return nil
}

// homeView is the client's hud.home as one viewer sees it.
func (w *World) homeView(z *zone, viewer *Player) map[string]any {
	owner := w.players[z.home]
	return map[string]any{"t": "home", "owner": owner.char.Name, "mine": owner == viewer,
		"furn": owner.life.Home.Furn, "garden": owner.life.Home.Garden}
}

// sendHome shows everyone in a home its current furniture and garden.
func (w *World) sendHome(z *zone) {
	if w.players[z.home] == nil {
		return
	}
	for _, v := range z.players {
		w.send(v.conn, w.homeView(z, v))
	}
}

// homeChanged tells the owner and its visitors after the home or garden changed, and saves.
func (w *World) homeChanged(p *Player) {
	if z := w.zones[homeKey(p.char.ID)]; z != nil {
		w.sendHome(z)
	}
	w.sendLife(p)
	w.save(p.char.ID, p.progress())
}

// homeMoved runs when a player changes zones: a visitor leaving a home forgets it, an emptied home closes.
func (w *World) homeMoved(p *Player, old, z *zone) {
	if old.home != 0 && z.home == 0 {
		p.homeFrom = nil
		w.send(p.conn, map[string]any{"t": "home", "owner": nil})
	}
	w.homeEmpty(old)
}

func (w *World) homeEmpty(z *zone) {
	if z.home != 0 && len(z.players) == 0 {
		delete(w.zones, homeKey(z.home))
	}
}

// homeClose sends the visitors of a home out when its owner logs off.
func (w *World) homeClose(owner *Player) {
	z := w.zones[homeKey(owner.char.ID)]
	if z == nil {
		return
	}
	for _, v := range slices.Collect(maps.Values(z.players)) {
		if v != owner {
			w.homeExit(v)
		}
	}
}

// homeExit takes a player out of the home it is in, back to where it came from (Eldoria's plaza otherwise).
func (w *World) homeExit(p *Player) {
	ret := p.homeFrom
	if ret == nil {
		t := w.deps.Data.Zones[homeZone].Town
		ret = &returnPoint{homeZone, gamedata.TileCenter(t.TX), gamedata.TileCenter(t.TY)}
	}
	w.transfer(p, ret.zone, ret.x, ret.y)
}

// homeEnter goes into your own home or, with a name, a friend's (the client's "home"), from the steward.
func (w *World) homeEnter(p *Player, name string) error {
	now := w.nowMs()
	switch {
	case !w.nearNPC(p, homeSteward):
		return errStewardFar
	case !p.alive():
		return errDead
	case p.inCombat(now):
		return errInCombat
	case p.arena || p.run != nil || p.duel != nil || p.tagUntil > now:
		return errHomeNow
	}
	owner := p
	if name != "" {
		if owner = w.playerByName(name); owner == nil {
			return errNotOnline
		}
	}
	z := w.zones[homeKey(owner.char.ID)]
	if z == nil {
		def := w.deps.Data.Zones[homeMap]
		if def == nil {
			return errNotUsable
		}
		z = newZone(w, def)
		z.home = owner.char.ID
		w.zones[homeKey(owner.char.ID)] = z
	}
	p.homeFrom = &returnPoint{zone: p.zone.def.ID, x: p.x, y: p.y}
	w.transferTo(p, z, gamedata.TileCenter(z.def.Spawn.TX), gamedata.TileCenter(z.def.Spawn.TY))
	w.sendHome(z)
	return nil
}

func (w *World) homeLeave(p *Player) error {
	if p.zone.home == 0 {
		return errNotHome
	}
	w.homeExit(p)
	return nil
}

// homePlace puts a piece of furniture from the bag on a tile of the floor (the client's "place").
func (w *World) homePlace(p *Player, in Input) error {
	if err := inOwnHome(p, errPlaceOwn); err != nil {
		return err
	}
	r := &w.deps.Data.Life.Home
	it, ok := p.bag.Peek(in.UID)
	if !ok {
		return item.ErrNoItem
	}
	if _, ok := r.Furn[it.Base]; !ok {
		return errNotFurn
	}
	h := &p.life.Home
	switch {
	case !r.InRect(in.TX, in.TY):
		return errNoFit
	case len(h.Furn) >= r.Max:
		return fmt.Errorf("A home holds at most %d pieces", r.Max)
	case r.OnPlot(in.TX, in.TY) || h.furnAt(in.TX, in.TY) >= 0:
		return errOccupied
	}
	if _, err := p.bag.Take(in.UID, 1); err != nil {
		return err
	}
	h.Furn = append(h.Furn, homeFurn{it.Base, in.TX, in.TY})
	w.sendInv(p)
	w.homeChanged(p)
	return nil
}

func (h *homeState) furnAt(tx, ty int) int {
	return slices.IndexFunc(h.Furn, func(f homeFurn) bool { return f.TX == tx && f.TY == ty })
}

// homePickup takes the furniture on a tile back into the bag.
func (w *World) homePickup(p *Player, in Input) error {
	if err := inOwnHome(p, errMoveOwn); err != nil {
		return err
	}
	h := &p.life.Home
	i := h.furnAt(in.TX, in.TY)
	if i < 0 {
		return errNothingHere
	}
	trial := p.bag.Clone()
	if _, lost := w.deps.Data.Items.Add(&trial, []item.Item{plainItem(h.Furn[i].Base, 1)}, newUID); lost > 0 {
		return item.ErrBagFull
	}
	p.bag = trial
	h.Furn = slices.Delete(h.Furn, i, i+1)
	w.sendInv(p)
	w.homeChanged(p)
	return nil
}

func plainItem(base string, qty int) item.Item {
	return item.Item{Base: base, Ilvl: 1, Aff: []item.Affix{}, Qty: qty}
}

// homeRest sleeps in the bed: rested for half an hour, once every 20 hours (the client's REST_MS, REST_EVERY_MS).
func (w *World) homeRest(p *Player) error {
	if err := inOwnHome(p, errRestOwn); err != nil {
		return err
	}
	r := &w.deps.Data.Life.Home
	h := &p.life.Home
	near := slices.ContainsFunc(h.Furn, func(f homeFurn) bool {
		return r.Furn[f.Base].Bed && math.Hypot(gamedata.TileCenter(f.TX)-p.x, gamedata.TileCenter(f.TY)-p.y) <= bedReach
	})
	now := w.nowMs()
	switch {
	case !near:
		return errNearBed
	case h.RestAt > 0 && now-h.RestAt < r.RestEvery:
		return errNotTired
	}
	h.RestAt = now
	if i, d := w.deps.Data.Abilities.Status(restedStatus); d != nil {
		p.fx.add(i, d, now+r.RestMs, 1, 0, 0, p.char.ID, now)
		p.hpDirty = true
	}
	w.sys(p, "", "You wake up rested: stronger for half an hour.")
	w.homeChanged(p)
	return nil
}

// homePlant sets a seed from the bag in a bare plot.
func (w *World) homePlant(p *Player, in Input) error {
	if err := inOwnHome(p, errPlantOwn); err != nil {
		return err
	}
	r := &w.deps.Data.Life.Home
	h := &p.life.Home
	it, ok := p.bag.Peek(in.UID)
	switch {
	case in.Plot < 0 || in.Plot >= len(h.Garden):
		return errPlot
	case h.Garden[in.Plot] != nil:
		return errPlotUsed
	case !ok:
		return item.ErrNoItem
	}
	if _, ok := r.Seeds[it.Base]; !ok {
		return errNotSeed
	}
	if _, err := p.bag.Take(in.UID, 1); err != nil {
		return err
	}
	h.Garden[in.Plot] = &plot{Seed: it.Base, At: w.nowMs()}
	w.sendInv(p)
	w.homeChanged(p)
	return nil
}

// homeHarvest picks a ripe plot: the seed's yield goes to the bag, the plot is bare again.
func (w *World) homeHarvest(p *Player, in Input) error {
	if err := inOwnHome(p, errHarvestOwn); err != nil {
		return err
	}
	r := &w.deps.Data.Life.Home
	h := &p.life.Home
	switch {
	case in.Plot < 0 || in.Plot >= len(h.Garden):
		return errPlot
	case h.Garden[in.Plot] == nil:
		return errNoCrop
	case w.nowMs()-h.Garden[in.Plot].At < r.GrowMs:
		return errNotRipe
	}
	y := r.Seeds[h.Garden[in.Plot].Seed].Yields
	trial := p.bag.Clone()
	added, lost := w.deps.Data.Items.Add(&trial, []item.Item{plainItem(y.Base, y.N)}, newUID)
	if lost > 0 {
		return item.ErrBagFull
	}
	p.bag = trial
	h.Garden[in.Plot] = nil
	// shortcut: harvesting gives no profession experience, the client's gather loop is the only source of it.
	w.send(p.conn, map[string]any{"t": "loot", "gold": 0, "items": added})
	w.sendInv(p)
	w.homeChanged(p)
	return nil
}

// homeBuy sells furniture and seeds at the steward, one piece for its price (the client's shop rows).
func (w *World) homeBuy(p *Player, base string) error {
	r := &w.deps.Data.Life.Home
	var price int64
	if f, ok := r.Furn[base]; ok {
		price = f.Price
	} else if _, ok := r.Seeds[base]; ok {
		price = int64(w.deps.Data.Items.Def(base).Price)
	} else {
		return errNotSold
	}
	switch {
	case !w.nearNPC(p, homeSteward):
		return errStewardFar
	case p.char.Gold < price:
		return errNoGold
	}
	trial := p.bag.Clone()
	if _, lost := w.deps.Data.Items.Add(&trial, []item.Item{plainItem(base, 1)}, newUID); lost > 0 {
		return item.ErrBagFull
	}
	p.bag = trial
	p.char.Gold -= price
	w.sendInv(p)
	w.save(p.char.ID, p.progress())
	return nil
}
