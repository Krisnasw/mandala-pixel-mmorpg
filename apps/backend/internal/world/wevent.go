package world

// Clock-driven world events (the client's WorldEvents): every 50 minutes, while someone is online, one event
// opens in a random open-world zone that has a player near its level: an invasion (kill the invaders), a
// meteor shower (break the star fragments) or a treasure goblin (catch it, it runs from players). It lasts
// 10 minutes; progress is the number of event mobs killed, the event is won when all are down and lost at the
// end of the clock (the rest vanish). Everyone who dealt damage to an event mob shares the prize by their
// share of the damage, and a win counts for the journal's "event" mission.
// A running event and the schedule are saved (persist.go): after a restart the remaining mobs come back at fresh
// tiles, or the event is lost when its clock ran out while down.
// shortcut: mob strength and prizes are our own numbers (the client gives none: monsters scale linearly with the
// zone's mid level); a fighter who logged off gets the gold of their share by mail but not the EXP (add a
// pending-EXP column when players ask); the goblin just runs from the nearest player and can be cornered at a wall.

import (
	"context"
	"encoding/json"
	"slices"
	"sort"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/gamedata"
)

const (
	wevEveryMs  = 50 * 60_000 // between two events
	wevLastMs   = 10 * 60_000 // how long one lasts
	wevClearMs  = 30_000      // how long the result stays on the HUD
	wevRetryMs  = 60_000      // when no zone qualified
	wevSendMs   = 5000        // how often the marker tiles are resent
	wevFleeSeen = 300         // the goblin notices a player this close (px)
	wevExpPer   = 3           // prize EXP per goal point, in kill EXPs of one mob
	wevGoldPer  = 15          // prize gold per goal point and zone level
)

type worldEvent struct {
	id         int64
	kind, zone string
	state      string // active, won, lost
	goal, done int
	end        int64
	tx, ty     int
	level      int
	exp        int64 // one mob's base EXP
	dmg        map[int64]int
	mobs       []int64
	sentAt     int64
	clearAt    int64
}

// SetWorldEvents is the ops switch: off stops new events (a running one ends normally).
func (w *World) SetWorldEvents(on bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.wevOff = !on
}

func (w *World) tickWorldEvent(now int64) {
	e := w.wev
	switch {
	case e == nil:
		if w.wevOff || len(w.players) == 0 {
			return
		}
		if w.wevAt == 0 {
			w.wevAt = now + wevEveryMs
		}
		if now >= w.wevAt {
			w.startWorldEvent(now)
		}
	case e.state != "active":
		if now >= e.clearAt {
			w.wev = nil
			w.sendWorldEvent(nil)
		}
	case now >= e.end:
		w.endWorldEvent(false, now)
	case now-e.sentAt >= wevSendMs:
		w.sendWorldEvent(nil)
	}
}

// pickEventZone chooses an open-world zone (not a Depths map, dungeon or the prologue) with an online player
// within five levels below to ten above its level range.
func (w *World) pickEventZone() *gamedata.Zone {
	var ok []*gamedata.Zone
	for _, d := range w.deps.Data.Zones {
		if d.Kind != "field" || d.Depth != nil || len(w.deps.Data.Spawns[d.ID]) == 0 || len(d.Level) < 2 {
			continue
		}
		for _, p := range w.players {
			if p.char.Level >= d.Level[0]-5 && p.char.Level <= d.Level[1]+10 {
				ok = append(ok, d)
				break
			}
		}
	}
	if len(ok) == 0 {
		return nil
	}
	sort.Slice(ok, func(i, j int) bool { return ok[i].ID < ok[j].ID })
	return ok[w.deps.Rand.Int64N(int64(len(ok)))]
}

func (w *World) startWorldEvent(now int64) {
	def := w.pickEventZone()
	if def == nil {
		w.wevAt = now + wevRetryMs
		return
	}
	z := w.zone(def.ID)
	areas := w.deps.Data.Spawns[def.ID]
	centre := areas[w.deps.Rand.Int64N(int64(len(areas)))]
	e := &worldEvent{id: now, kind: []string{"invasion", "meteor", "goblin"}[w.deps.Rand.Int64N(3)], zone: def.ID,
		state: "active", end: now + wevLastMs, tx: centre.TX, ty: centre.TY, dmg: map[int64]int{}, sentAt: now,
		level: (def.Level[0] + def.Level[1]) / 2}
	types := w.eventTypes(e.kind, e.level, areas)
	if len(types) == 0 {
		w.wevAt = now + wevRetryMs
		return
	}
	for _, md := range types {
		e.mobs = append(e.mobs, w.spawnEventMob(z, md, centre))
		e.exp += int64(md.Exp)
	}
	e.goal, e.exp = len(types), e.exp/int64(len(types))
	w.wev, w.wevAt = e, now+wevEveryMs
	w.annGuild(map[string]string{"invasion": "Invaders are marching on ", "meteor": "Star fragments are falling on ",
		"goblin": "A treasure goblin was seen in "}[e.kind]+def.Name+"!", 0)
	w.sendWorldEvent(nil)
}

// eventTypes are the definitions of an event's mobs: the zone's own monsters scaled up, the star fragments or
// the goblin.
func (w *World) eventTypes(kind string, level int, areas []gamedata.SpawnArea) []*gamedata.Monster {
	f := min(6, max(0.2, float64(level)/30)) // star fragments and the goblin are level 30 in the data
	var pool []*gamedata.Monster             // the zone's own plain monsters
	for _, a := range areas {
		if md := w.deps.Data.Monsters[a.Type]; md != nil && md.Boss == nil && !md.Elite {
			pool = append(pool, md)
		}
	}
	var types []*gamedata.Monster
	switch kind {
	case "invasion":
		for range 8 {
			if len(pool) > 0 {
				types = append(types, pool[w.deps.Rand.Int64N(int64(len(pool)))].Scaled(2, 1, 1.5, 1.5, 0))
			}
		}
	case "meteor":
		if md := w.deps.Data.Monsters["star_fragment"]; md != nil {
			for range 6 {
				types = append(types, md.Scaled(f, f, f, 1, level-md.Level))
			}
		}
	default:
		if md := w.deps.Data.Monsters["treasure_goblin"]; md != nil {
			types = append(types, md.Scaled(f, f, f*3, 1, level-md.Level))
		}
	}
	return types
}

func (w *World) spawnEventMob(z *zone, md *gamedata.Monster, area gamedata.SpawnArea) int64 {
	z.nextID++
	m := &monster{id: z.nextID, def: md, area: area, event: true}
	z.spawn(m)
	z.monsters[m.id] = m
	return m.id
}

// ---- saved state ----

// wevRec is the "wevent" row: the schedule (At) and the running event, when there is one.
type wevRec struct {
	At int64  `json:"at"`
	Ev *evRec `json:"ev,omitempty"`
}

type evRec struct {
	ID    int64         `json:"id"`
	Kind  string        `json:"kind"`
	Zone  string        `json:"zone"`
	Goal  int           `json:"goal"`
	Done  int           `json:"done"`
	End   int64         `json:"end"`
	TX    int           `json:"tx"`
	TY    int           `json:"ty"`
	Level int           `json:"level"`
	Exp   int64         `json:"exp"`
	Dmg   map[int64]int `json:"dmg"`
}

// wevRecOf is what syncState writes: nil while there is nothing to remember. A finished event is not kept.
func (w *World) wevRecOf() *wevRec {
	if w.wevAt == 0 {
		return nil
	}
	rec := &wevRec{At: w.wevAt}
	if e := w.wev; e != nil && e.state == "active" {
		rec.Ev = &evRec{e.id, e.kind, e.zone, e.goal, e.done, e.end, e.tx, e.ty, e.level, e.exp, e.dmg}
	}
	return rec
}

// restoreWorldEvent puts the saved schedule back and, when its clock still runs, the event with its
// remaining mobs (goal - done) at fresh tiles. An event whose end passed while down is lost: it just goes.
func (w *World) restoreWorldEvent(data []byte, now int64) {
	var rec wevRec
	if json.Unmarshal(data, &rec) != nil {
		return
	}
	w.wevAt = rec.At
	ev := rec.Ev
	if ev == nil || now >= ev.End || ev.Done >= ev.Goal {
		return
	}
	def, areas := w.deps.Data.Zones[ev.Zone], w.deps.Data.Spawns[ev.Zone]
	if def == nil || len(areas) == 0 {
		return
	}
	centre := areas[0]
	for _, a := range areas {
		if a.TX == ev.TX && a.TY == ev.TY {
			centre = a
		}
	}
	types := w.eventTypes(ev.Kind, ev.Level, areas)
	if len(types) == 0 {
		return
	}
	e := &worldEvent{id: ev.ID, kind: ev.Kind, zone: ev.Zone, state: "active", goal: ev.Goal, done: ev.Done, end: ev.End,
		tx: ev.TX, ty: ev.TY, level: ev.Level, exp: ev.Exp, dmg: ev.Dmg, sentAt: now}
	if e.dmg == nil {
		e.dmg = map[int64]int{}
	}
	z := w.zone(ev.Zone)
	for i := range ev.Goal - ev.Done {
		e.mobs = append(e.mobs, w.spawnEventMob(z, types[i%len(types)], centre))
	}
	w.wev = e
}

// eventHit credits the damage an event mob takes to its dealer (the prize shares).
func (w *World) eventHit(m *monster, by *Player, dmg int) {
	if e := w.wev; m.event && e != nil && e.state == "active" {
		e.dmg[by.char.ID] += min(dmg, max(0, m.hp))
	}
}

// eventKill counts a fallen event mob.
func (w *World) eventKill(m *monster) {
	e := w.wev
	if !m.event || e == nil || e.state != "active" || !slices.Contains(e.mobs, m.id) {
		return
	}
	e.done++
	if e.done >= e.goal {
		w.endWorldEvent(true, w.nowMs())
		return
	}
	w.sendWorldEvent(nil)
}

func (w *World) endWorldEvent(won bool, now int64) {
	e := w.wev
	e.state, e.clearAt = "lost", now+wevClearMs
	if z := w.zones[e.zone]; z != nil {
		for _, id := range e.mobs {
			if m := z.monsters[id]; m != nil && m.alive() { // what is left of it vanishes
				delete(z.monsters, id)
			}
		}
	}
	if won {
		e.state = "won"
		w.payWorldEvent(e)
	}
	w.sendWorldEvent(nil)
}

// payWorldEvent shares the prize by damage dealt: EXP and gold, and the journal's "event" credit.
func (w *World) payWorldEvent(e *worldEvent) {
	total := 0
	for _, d := range e.dmg {
		total += d
	}
	for id, d := range e.dmg {
		if d <= 0 {
			continue
		}
		share := float64(d) / float64(total)
		p := w.players[id]
		if p == nil {
			w.mailEventGold(id, int64(share*float64(e.goal*wevGoldPer*e.level)))
			continue
		}
		w.gainExp(p, int64(share*float64(e.exp)*float64(e.goal*wevExpPer)))
		p.char.Gold += int64(share * float64(e.goal*wevGoldPer*e.level))
		w.sendInv(p)
		w.track(p, "event", 1)
		w.sys(p, "", "World event won: your share of the rewards is yours.")
		w.save(p.char.ID, p.progress())
	}
}

// mailEventGold sends a fighter who logged off the gold of their share; EXP cannot travel by letter.
func (w *World) mailEventGold(id, gold int64) {
	st := w.deps.Social
	if st == nil || gold <= 0 {
		return
	}
	m := entities.Mail{ToID: id, FromName: "World Event", Subject: "World event prize",
		Body: "The event was won after you left. Your share of the gold is attached.", Gold: gold, Items: []byte("[]"), CreatedAt: w.deps.Now()}
	w.persistChar(id, func(ctx context.Context) func() {
		if err := st.SendMail(ctx, m); err != nil {
			w.deps.Log.Printf("world: event mail to %d (%d gold): %v", id, gold, err)
			return nil
		}
		return func() { w.refreshMail(id) }
	})
}

// tickEventMob moves an event mob that the normal rules do not cover; true means it was handled.
func (z *zone) tickEventMob(m *monster, now int64, dt float64) bool {
	if !m.alive() {
		if now >= m.hideAt {
			delete(z.monsters, m.id)
		}
		return true // a corpse stays a moment, and never respawns
	}
	if !m.def.Flee || m.fx.stunned() {
		return false
	}
	if p := z.nearestPlayer(m.x, m.y, wevFleeSeen); p != nil {
		z.flee(m, p.char.ID, dt)
	} else {
		z.idle(m, now, dt)
	}
	return true
}

func (w *World) worldEventMsg() map[string]any {
	e := w.wev
	if e == nil {
		return map[string]any{"t": "wevent", "ev": nil}
	}
	mobs := [][2]int{}
	if z := w.zones[e.zone]; z != nil && e.state == "active" {
		for _, id := range e.mobs {
			if m := z.monsters[id]; m != nil && m.alive() {
				mobs = append(mobs, [2]int{int(m.x) / gamedata.TileSize, int(m.y) / gamedata.TileSize})
			}
		}
	}
	return map[string]any{"t": "wevent", "ev": map[string]any{"id": e.id, "kind": e.kind, "zone": e.zone, "state": e.state,
		"progress": e.done, "goal": e.goal, "endsAt": e.end, "mobs": mobs, "tx": e.tx, "ty": e.ty}}
}

// sendWorldEvent sends the event to one player, or to everyone when p is nil.
func (w *World) sendWorldEvent(p *Player) {
	if p != nil {
		if w.wev != nil {
			w.send(p.conn, w.worldEventMsg())
		}
		return
	}
	if w.wev != nil {
		w.wev.sentAt = w.nowMs()
	}
	msg := w.worldEventMsg()
	for _, o := range w.players {
		w.send(o.conn, msg)
	}
}
