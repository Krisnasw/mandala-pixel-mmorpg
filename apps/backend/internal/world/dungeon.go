package world

import (
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/movement"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/quest"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/gamedata"
)

// Dungeons ({t:"dng"}). A run is a private copy of the dungeon's zone for one player or one party. Its
// halls are cleared in order (each hall's monsters spawn when it begins and never respawn); the boss room
// stays sealed until the halls are clear, then opens, and the boss fight starts (and the seal closes again
// behind the players) once someone steps inside. A cleared run closes after DUNGEON_CLOSE_MS, an empty one
// after DUNGEON_EMPTY_MS. A player who logs off inside a run comes back into it while it lives, also after a
// restart (persist.go); once it is closed they come back where they entered from.
// shortcut: no lock notes, and the boss's "one item for every player" is a normal elite drop each.

const gateReach = 96.0 // the client's $W: how close to a gate its dialog opens

var (
	errNoDungeon     = errors.New("No such dungeon")
	errNotAtGate     = errors.New("Stand at the dungeon's entrance")
	errInDungeon     = errors.New("You are already in a dungeon")
	errDungeonDiff   = errors.New("That difficulty is not offered here")
	errDungeonFull   = errors.New("The party's run is full")
	errNotDungeonLdr = errors.New("Your party leader opens the dungeon")
	errNoReady       = errors.New("Nobody is waiting for you")
)

type returnPoint struct {
	zone string
	x, y float64
}

type dungeonRun struct {
	id         int64
	def        *gamedata.Dungeon
	m          *gamedata.DungeonMap
	diff       string
	z          *zone
	key        string // its key in World.zones
	party      int64
	size       int // players who entered together: scales monster health
	stage      int
	final      bool   // the boss fight has begun
	state      string // "active" or "cleared"
	startedAt  int64
	clearedAt  int64
	emptySince int64
	sentAt     int64
	nextID     int64
	returns    map[int64]returnPoint
	dry        map[int64]bool // players whose run gives no EXP, gold or loot (no dungeon entry)
	raid       *raidState     // set on a raid: a run of the raid zone with its own waves and rewards (raid.go)
	inst       *instance      // set on an Endless Rift or Daily Rift run (rift.go); def and m are placeholders then
}

type readyCheck struct {
	dungeon *gamedata.Dungeon
	diff    string
	from    *Player
	until   int64
	ok      map[int64]bool
	wait    []int64 // everyone asked, leader included
	floor   int     // the Endless Rift: the floor the climb starts from (dungeon is riftReady)
}

func (r *dungeonRun) last() int { return len(r.def.Stages) - 1 }

// sealed: the boss room is closed while halls remain and again during the boss fight.
func (r *dungeonRun) sealed() bool {
	return r.raid == nil && r.state == "active" && (r.stage < r.last() || r.final)
}

func (r *dungeonRun) locked() bool { return r.state == "active" && r.stage < r.last() }

// left counts the living monsters of the current stage.
func (r *dungeonRun) left() int {
	n := 0
	for _, m := range r.z.monsters {
		if m.stage == r.stage+1 && m.alive() {
			n++
		}
	}
	return n
}

// dungeonOp handles {t:"dng", op, id, diff, yes}.
func (w *World) dungeonOp(p *Player, in Input) {
	var err error
	switch in.Op {
	case "enter":
		err = w.dungeonEnter(p, in.Key, in.Diff)
	case "leave":
		if p.run != nil {
			w.leaveRun(p)
		}
	case "ready":
		err = w.dungeonReady(p, in.Yes)
	default:
		err = errNotYet
	}
	if err != nil {
		w.refuse(p, err)
	}
}

func (w *World) atGate(p *Player, dg *gamedata.Dungeon) bool {
	host, g, ok := w.deps.Data.GateOf(dg.ID)
	return ok && p.zone.def.ID == host && p.zone.run == nil &&
		math.Hypot(gamedata.TileCenter(g.TX)-p.x, gamedata.TileCenter(g.TY)-p.y) <= gateReach
}

func (w *World) dungeonEnter(p *Player, id, diff string) error {
	ds := w.deps.Data.Dungeons
	if ds == nil {
		return errNoDungeon
	}
	dg := ds.List[id]
	if diff == "" {
		diff = "normal"
	}
	switch {
	case dg == nil:
		return errNoDungeon
	case p.run != nil:
		return errInDungeon
	case !w.atGate(p, dg):
		return errNotAtGate
	case p.char.Level < dg.MinLevel:
		return fmt.Errorf("Requires level %d", dg.MinLevel)
	case !slices.Contains(ds.Difficulties(dg), diff):
		return errDungeonDiff
	case diff == "armageddon" && p.char.Level < ds.ArmageddonLevel:
		return fmt.Errorf("Armageddon requires level %d", ds.ArmageddonLevel)
	}
	pt := w.partyOf(p)
	if pt == nil {
		w.startRun(dg, diff, []*Player{p}, 0)
		return nil
	}
	if r := w.runs[w.runOfParty[pt.id]]; r != nil && r.def == dg && r.state == "active" { // join the party's run
		if len(r.z.players) >= ds.MaxPlayers {
			return errDungeonFull
		}
		w.enterRun(r, p)
		return nil
	}
	if pt.leader != p.char.ID {
		return errNotDungeonLdr
	}
	here := []*Player{p}
	for _, mid := range pt.members {
		if o := w.players[mid]; o != nil && o != p && o.run == nil && o.zone == p.zone && len(here) < ds.MaxPlayers &&
			math.Hypot(o.x-p.x, o.y-p.y) <= ds.GatherRange {
			here = append(here, o)
		}
	}
	if len(here) == 1 {
		w.startRun(dg, diff, here, pt.id)
		return nil
	}
	rc := &readyCheck{dungeon: dg, diff: diff, from: p, until: w.nowMs() + ds.ReadyMs, ok: map[int64]bool{p.char.ID: true}}
	for _, o := range here {
		rc.wait = append(rc.wait, o.char.ID)
	}
	w.ready[pt.id] = rc
	w.sendReady(rc)
	return nil
}

func (w *World) sendReady(rc *readyCheck) {
	ok := []int64{}
	for id := range rc.ok {
		ok = append(ok, id)
	}
	slices.Sort(ok)
	msg := map[string]any{"t": "dready", "id": rc.dungeon.ID, "diff": rc.diff, "from": rc.from.char.Name,
		"ms": max(0, rc.until-w.nowMs()), "ok": ok, "wait": rc.wait}
	for _, id := range rc.wait {
		if o := w.players[id]; o != nil {
			w.send(o.conn, msg)
		}
	}
}

func (w *World) cancelReady(party int64, why string) {
	rc := w.ready[party]
	delete(w.ready, party)
	for _, id := range rc.wait {
		if o := w.players[id]; o != nil {
			w.send(o.conn, map[string]any{"t": "dready", "id": nil})
			if why != "" {
				w.sys(o, "", why)
			}
		}
	}
}

func (w *World) dungeonReady(p *Player, yes bool) error {
	rc := w.ready[p.party]
	if rc == nil || !slices.Contains(rc.wait, p.char.ID) {
		return errNoReady
	}
	if !yes {
		w.cancelReady(p.party, p.char.Name+" declined")
		return nil
	}
	rc.ok[p.char.ID] = true
	if len(rc.ok) < len(rc.wait) {
		w.sendReady(rc)
		return nil
	}
	party := p.party
	delete(w.ready, party)
	going := []*Player{}
	for _, id := range rc.wait { // whoever left the entrance meanwhile stays behind
		if o := w.players[id]; o != nil && o.run == nil && w.atGateArea(o, rc.from) {
			w.send(o.conn, map[string]any{"t": "dready", "id": nil})
			going = append(going, o)
		}
	}
	switch {
	case len(going) == 0:
	case rc.dungeon == riftReady:
		w.riftStart(going, rc.floor)
	default:
		w.startRun(rc.dungeon, rc.diff, going, party)
	}
	return nil
}

func (w *World) atGateArea(o, leader *Player) bool {
	return o.zone == leader.zone && math.Hypot(o.x-leader.x, o.y-leader.y) <= w.deps.Data.Dungeons.GatherRange
}

func (w *World) startRun(dg *gamedata.Dungeon, diff string, players []*Player, party int64) {
	zdef, m := w.deps.Data.Zones[dg.Zone], w.deps.Data.Dungeons.Maps[dg.Zone]
	if zdef == nil || m == nil {
		return
	}
	r := w.newRun(dg, m, zdef, diff, len(players), party)
	w.spawnStage(r, 0)
	for _, p := range players {
		w.enterRun(r, p)
	}
}

// newRun opens the private copy of a zone for a run; the caller spawns the first stage and brings the players in.
func (w *World) newRun(dg *gamedata.Dungeon, m *gamedata.DungeonMap, zdef *gamedata.Zone, diff string, size int, party int64) *dungeonRun {
	w.runSeq++
	return w.openRun(w.runSeq, dg, m, zdef, diff, size, party)
}

func (w *World) openRun(id int64, dg *gamedata.Dungeon, m *gamedata.DungeonMap, zdef *gamedata.Zone, diff string, size int, party int64) *dungeonRun {
	r := &dungeonRun{id: id, def: dg, m: m, diff: diff, party: party, size: size, state: "active",
		startedAt: w.nowMs(), nextID: monsterIDBase, returns: map[int64]returnPoint{}, dry: map[int64]bool{}}
	r.key = fmt.Sprintf("%s#%d", dg.Zone, r.id)
	r.z = newZone(w, zdef)
	r.z.run = r
	w.zones[r.key], w.runs[r.id] = r.z, r
	if party != 0 {
		w.runOfParty[party] = r.id
	}
	return r
}

func (w *World) enterRun(r *dungeonRun, p *Player) {
	r.returns[p.char.ID] = returnPoint{zone: p.zone.def.ID, x: p.x, y: p.y}
	w.transferTo(p, r.z, gamedata.TileCenter(r.z.def.Spawn.TX), gamedata.TileCenter(r.z.def.Spawn.TY))
	p.run = r
	if r.raid == nil {
		w.dungeonEntry(r, p)
	}
	w.sendRun(r)
}

// leaveRun sends a player back to where they entered (or the gate, after a reconnect).
func (w *World) leaveRun(p *Player) {
	r := p.run
	ret, ok := r.returns[p.char.ID]
	if !ok {
		host, g, _ := w.deps.Data.GateOf(r.def.ID)
		ret = returnPoint{zone: host, x: gamedata.TileCenter(g.TX), y: gamedata.TileCenter(g.TY + 1)}
	}
	delete(r.returns, p.char.ID)          // out for good: no longer a member of the saved run
	w.transfer(p, ret.zone, ret.x, ret.y) // transferTo detaches the run
}

// spawnStage brings a stage's monsters into its room, scaled by difficulty and party size.
func (w *World) spawnStage(r *dungeonRun, i int) {
	st := r.def.Stages[i]
	room := r.m.Rooms[min(st.Room, len(r.m.Rooms)-1)]
	area := gamedata.SpawnArea{TX: room.CX, TY: room.CY, R: max(1, min(room.W, room.H)/2-3)}
	diff := w.deps.Data.Dungeons.Difficulty[r.diff]
	for _, s := range st.Spawns {
		md := w.deps.Data.Monsters[s.Type]
		if md == nil {
			continue
		}
		hp := gamedata.PartyHPScale(r.size)
		if s.Type == r.def.Boss {
			hp = gamedata.BossPartyHPScale(r.size)
			if r.raid != nil {
				hp = raidHPScale(r.size)
			}
		}
		scaled := md.Scaled(diff.HP*hp, diff.Atk, diff.Exp, diff.Gold, diff.Level)
		for range s.Count {
			r.nextID++
			m := &monster{id: r.nextID, def: scaled, area: area, stage: i + 1}
			r.z.spawn(m)
			r.z.monsters[m.id] = m
		}
	}
}

// dungeonKill moves the run on when the current stage has no monsters left.
func (w *World) dungeonKill(r *dungeonRun) {
	if r.raid != nil {
		w.raidKill(r)
		return
	}
	if r.inst != nil {
		w.instKill(r)
		return
	}
	if r.state != "active" || r.left() > 0 {
		return
	}
	switch {
	case r.stage < r.last()-1:
		r.stage++
		w.spawnStage(r, r.stage)
	case r.stage == r.last()-1:
		r.stage++ // the halls are clear: the boss room opens, the fight starts when someone steps in
	case r.final:
		r.state, r.clearedAt = "cleared", w.nowMs()
		boss := w.deps.Data.Monsters[r.def.Boss]
		for _, p := range r.z.players {
			w.questClear(p, r.def.ID)
			w.seasonGain(p, "dungeon")
			w.seasonGain(p, "boss")
			w.trackClear(p, r.diff)
			w.ladderClear(p, r.diff)
			w.dungeonCleared(r, p)
			if boss != nil && !r.dry[p.char.ID] { // the boss drops one item for every player
				gold, drop := boss.Rates()
				lv := boss.Level + w.deps.Data.Dungeons.Difficulty[r.diff].Level
				w.giveLoot(p, lv, true, drop, gold)
				w.bossScrolls(p, r.diff, lv)
				w.cosDrop(p, r.def.Boss)
				w.giveDrops(p, w.reins(w.deps.Data.Comp.GroundMount(w.deps.Rand)))
				w.giveDrops(p, item.ArmDrops(w.deps.Rand, r.diff, r.def.Level)) // the client's C$
				if r.diff == "armageddon" {
					w.sigilDrop(p, boss.Level)
				}
			}
		}
	}
	w.sendRun(r)
}

// tickDungeons runs ready checks and runs: the boss fight starting, closing, and the progress line.
func (w *World) tickDungeons(now int64) {
	for party, rc := range w.ready {
		if now > rc.until {
			w.cancelReady(party, "The party did not get ready in time")
		}
	}
	ds := w.deps.Data.Dungeons
	w.tickInsts(now)
	for _, r := range w.runs {
		switch {
		case r.inst != nil: // rift.go runs its own
			continue
		case len(r.z.players) == 0:
			if r.emptySince == 0 {
				r.emptySince = now
			} else if now-r.emptySince >= ds.EmptyMs {
				w.closeRun(r)
			}
			continue
		case r.state == "cleared" && now-r.clearedAt >= ds.CloseMs:
			w.closeRun(r)
			continue
		}
		r.emptySince = 0
		if r.raid != nil {
			w.raidTick(r, now)
		}
		if r.state == "active" && r.stage == r.last() && !r.final {
			for _, p := range r.z.players {
				if p.alive() && r.m.Rooms[min(ds.BossRoom, len(r.m.Rooms)-1)].Contains(p.x, p.y) {
					r.final = true
					w.spawnStage(r, r.stage)
					w.sendRun(r)
					break
				}
			}
		}
		if now-r.sentAt >= 1000 {
			w.sendRun(r)
		}
	}
}

func (w *World) closeRun(r *dungeonRun) {
	for _, p := range r.z.players {
		w.leaveRun(p)
	}
	w.tombstone(r)
	delete(w.zones, r.key)
	delete(w.runs, r.id)
	if w.runOfParty[r.party] == r.id {
		delete(w.runOfParty, r.party)
	}
}

// runView is the client's hud.dungeon.
func (w *World) runView(r *dungeonRun) map[string]any {
	now := w.nowMs()
	st := r.def.Stages[r.stage]
	boss := w.deps.Data.Monsters[r.def.Boss]
	bossLevel := 0
	if boss != nil {
		bossLevel = boss.Level + w.deps.Data.Dungeons.Difficulty[r.diff].Level
	}
	v := map[string]any{"id": r.def.ID, "diff": r.diff, "stage": r.stage, "stages": len(r.def.Stages),
		"stageName": st.Name, "left": r.left(), "elapsed": (now - r.startedAt) / 1000, "state": r.state,
		"final": r.final, "locked": r.locked(), "seal": r.sealed(), "boss": r.def.Boss, "bossLevel": bossLevel}
	if r.state == "cleared" {
		v["elapsed"] = (r.clearedAt - r.startedAt) / 1000
		v["closeIn"] = max(0, (w.deps.Data.Dungeons.CloseMs-(now-r.clearedAt)+999)/1000)
	}
	return v
}

func (w *World) sendRun(r *dungeonRun) {
	if r.inst != nil {
		w.sendInst(r)
		return
	}
	r.sentAt = w.nowMs()
	if r.raid != nil {
		w.sendRaid(r)
		return
	}
	msg := map[string]any{"t": "dng", "run": w.runView(r)}
	for _, p := range r.z.players {
		w.send(p.conn, msg)
	}
}

// questClear credits "clear" objectives of this dungeon.
func (w *World) questClear(p *Player, dungeon string) {
	w.advance(p, func(o *quest.Objective) int {
		if o.Kind == "clear" && o.Dungeon == dungeon {
			return 1
		}
		return 0
	})
}

// blocker is what movement collides with here: the map, plus the boss seal while it is closed.
func (z *zone) blocker() movement.Blocker {
	if z.run != nil && z.run.sealed() {
		return sealed{z.def, z.run.m.Seal}
	}
	return z.def
}

// sealed mirrors the client's A2 with a seal: the seal's tiles block like walls.
type sealed struct {
	def  *gamedata.Zone
	seal gamedata.Seal
}

func (s sealed) Blocked(x, y float64) bool {
	if s.def.Blocked(x, y) {
		return true
	}
	t := float64(gamedata.TileSize)
	for ty := int(math.Floor((y - 10) / t)); ty <= int(math.Floor((y+10-0.01)/t)); ty++ {
		for tx := int(math.Floor((x - 10) / t)); tx <= int(math.Floor((x+10-0.01)/t)); tx++ {
			if tx >= s.seal.X0 && tx <= s.seal.X1 && ty >= s.seal.Y0 && ty <= s.seal.Y1 {
				return true
			}
		}
	}
	return false
}
