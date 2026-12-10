package world

import (
	"encoding/json"
	"errors"
	"math"
	"slices"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/gamedata"
)

const (
	// shortcut: the client walks to within 96 px of a waykeeper before asking to travel, so attuning and
	// travelling accept 128 px; tighten if the client's own attune radius turns up.
	waykeeperReach = 128
	combatLockMs   = 5_000 // "not in combat": no hit given or taken for this long
	homeZone       = StartZone
)

var (
	errInCombat     = errors.New("You can't travel while in combat")
	errNoWaykeeper  = errors.New("Find a waykeeper first")
	errNotAttuned   = errors.New("You have not attuned that waypoint yet")
	errAlreadyThere = errors.New("You are already here")
)

// waypointID is the client's id for a zone's waypoint stone (its Gm).
func waypointID(zone string) string { return "wp:" + zone }

func loadDiscovered(ch Character) []string {
	var d []string
	if len(ch.Discovered) > 0 {
		_ = json.Unmarshal(ch.Discovered, &d)
	}
	if !slices.Contains(d, waypointID(homeZone)) {
		d = append([]string{waypointID(homeZone)}, d...)
	}
	return d
}

// entryPoint is where a character (re)enters: its saved place when that is a walkable spot of a field
// zone, else the start zone's spawn.
func (w *World) entryPoint(ch Character) (*zone, float64, float64) {
	if z, x, y, ok := w.proEntry(ch); ok { // a prologue under way resumes in its private zone
		return z, x, y
	}
	if z, x, y, ok := w.runEntry(ch); ok { // back into its dungeon, raid or rift run when it lives on
		return z, x, y
	}
	if dg := w.deps.Data.DungeonByZone(ch.Zone); dg != nil { // else at the gate
		if host, g, ok := w.deps.Data.GateOf(dg.ID); ok {
			if z := w.zone(host); z != nil {
				return z, gamedata.TileCenter(g.TX), gamedata.TileCenter(g.TY + 1)
			}
		}
	}
	if ch.HasPos && ch.Zone != arenaZone && ch.Zone != homeMap && ch.Zone != w.deps.Data.Raid.Zone && ch.Zone != proZoneID && w.deps.Data.CanEnter(ch.Zone, ch.Level) == "" {
		if z := w.zone(ch.Zone); z != nil && !z.def.Blocked(ch.X, ch.Y) {
			return z, ch.X, ch.Y
		}
	}
	z := w.zone(StartZone)
	return z, gamedata.TileCenter(z.def.Spawn.TX), gamedata.TileCenter(z.def.Spawn.TY)
}

// transfer moves a player to another zone (or another spot of the same one) and sends a new welcome,
// which the client treats as a zone change. Others see it leave and arrive through their snapshots.
func (w *World) transfer(p *Player, zoneID string, x, y float64) {
	if z := w.zone(zoneID); z != nil {
		w.transferTo(p, z, x, y)
	}
}

// transferTo moves a player into a zone instance (a field zone or a dungeon run's copy).
func (w *World) transferTo(p *Player, z *zone, x, y float64) {
	if p.run != nil && p.run.z != z { // any way out of a run ends the player's part in it
		w.instLeft(p)
		cue := "dng"
		if p.run.raid != nil {
			cue = "raid"
		}
		p.run = nil
		w.send(p.conn, map[string]any{"t": cue, "run": nil})
	}
	old := p.zone
	delete(p.zone.players, p.char.ID)
	p.zone.forget(p.char.ID)
	if p.bounty { // a bounty only stands inside its Depths map
		p.bounty, p.streak = false, 0
		old.sendBounty()
	}
	p.depthTo, p.tagUntil = nil, 0
	p.zone = z
	z.players[p.char.ID] = p
	w.homeMoved(p, old, z)
	p.x, p.y, p.moved = x, y, true
	p.seen = map[int64]bool{}
	p.attacking, p.target = false, 0
	p.onPortal = z.def.PortalAt(x, y) != nil // arriving on a portal must not bounce straight back
	w.compEnters(p, z)
	w.send(p.conn, w.welcome(p))
	w.sendBountyTo(p)
	w.sendCrystals(p)
	w.save(p.char.ID, p.progress())
}

func (p *Player) inCombat(now int64) bool { return now-p.lastCombat < combatLockMs }

// checkPortal walks the player through a portal when it steps onto one; a refusal is said once per step.
func (w *World) checkPortal(p *Player) {
	pt := p.zone.def.PortalAt(p.x, p.y)
	if pt == nil {
		p.onPortal = false
		return
	}
	if p.onPortal {
		return
	}
	p.onPortal = true
	if w.deps.Data.Zones[pt.To] == nil {
		if pt.To == "@exit" && p.run != nil {
			w.leaveRun(p)
		} else if pt.To == "@exit" && p.zone.home != 0 {
			w.homeExit(p)
		} else if pt.To == "@exit" && p.arena && p.match == nil {
			w.outOfArena(p)
		}
		return // or a zone this build does not have
	}
	if why := w.deps.Data.CanEnter(pt.To, p.char.Level); why != "" {
		w.refuse(p, errors.New(why))
		return
	}
	if p.tagUntil > w.nowMs() && p.zone.def.Depth != nil { // the client's pvpNoLeave
		w.refuse(p, errNoLeavePvp)
		return
	}
	if w.deps.Data.IsDepths(pt.To) { // the Depths are open PvP: ask first, travel on "depth enter"
		ask := *pt
		p.depthTo = &ask
		w.send(p.conn, map[string]any{"t": "depthask", "zone": pt.To, "level": w.deps.Data.Zones[w.deps.Data.Zones[pt.To].Depth.Host].Level[0]})
		return
	}
	w.transfer(p, pt.To, gamedata.TileCenter(pt.ToTX), gamedata.TileCenter(pt.ToTY))
}

// attune adds the zone's waypoint once the player has stood beside its waykeeper.
func (w *World) attune(p *Player) {
	id := waypointID(p.zone.def.ID)
	if slices.Contains(p.disc, id) {
		return
	}
	if wk := w.deps.Data.Object(p.zone.def.ID, "waykeeper"); wk != nil && math.Hypot(wk.X-p.x, wk.Y-p.y) <= waykeeperReach {
		p.disc = append(p.disc, id)
		w.send(p.conn, map[string]any{"t": "disc", "list": p.disc})
	}
}

// objectOp applies one "obj" message: waykeeper travel and recall. Gathering, caches and crafting come
// with their milestone.
func (w *World) objectOp(p *Player, in Input) {
	var err error
	switch in.Op {
	case "tp":
		err = w.teleport(p, in.To)
	case "gather":
		err = w.gather(p, in.Key)
	case "open":
		err = w.openCache(p, in.Key)
	case "recall":
		err = w.recall(p)
	default:
		err = errNotUsable
	}
	if err != nil {
		w.refuse(p, err)
	}
}

// teleport is the waykeeper's service: to an attuned zone's waykeeper, for TeleportCost gold.
func (w *World) teleport(p *Player, to string) error {
	d := w.deps.Data
	now := w.nowMs()
	switch {
	case !p.alive():
		return errDead
	case p.inCombat(now):
		return errInCombat
	case to == p.zone.def.ID:
		return errAlreadyThere
	case p.tagUntil > now:
		return errNoLeavePvp
	}
	here := d.Object(p.zone.def.ID, "waykeeper")
	if here == nil || math.Hypot(here.X-p.x, here.Y-p.y) > waykeeperReach {
		return errNoWaykeeper
	}
	if why := d.CanEnter(to, p.char.Level); why != "" {
		return errors.New(why)
	}
	if !slices.Contains(p.disc, waypointID(to)) {
		return errNotAttuned
	}
	there := d.Object(to, "waykeeper")
	if there == nil {
		return errNotAttuned
	}
	cost := d.TeleportCost(to)
	if p.char.Gold < cost {
		return errNoGold
	}
	p.char.Gold -= cost
	w.transfer(p, to, there.X, there.Y+d.Travel.TpArrive)
	return nil
}

// recall returns the player to the town of its zone (Eldoria's plaza from a zone without one).
// shortcut: the client runs the 3 s cast and cancels it on movement or a hit; the server only checks
// combat at the end. Verify the cast server-side if recall is ever abused to escape fights.
func (w *World) recall(p *Player) error {
	if !p.alive() {
		return errDead
	}
	if p.zone.def.Depth != nil {
		return errNoRecallPvp
	}
	if p.inCombat(w.nowMs()) {
		return errInCombat
	}
	if p.arena {
		return errors.New("You cannot recall from the arena")
	}
	z := p.zone.def
	if z.Town == nil || z.Kind == "dungeon" {
		z = w.deps.Data.Zones[homeZone]
	}
	w.transfer(p, z.ID, gamedata.TileCenter(z.Town.TX), gamedata.TileCenter(z.Town.TY))
	return nil
}
