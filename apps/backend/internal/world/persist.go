package world

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/gamedata"
)

// Parties and plain dungeon runs survive a restart. A party is saved as it is; a run is saved at stage
// level: loaded runs wait in w.pend until a member logs in, then the zone copy is rebuilt and the CURRENT
// stage spawns fresh (monsters killed in a half-cleared stage come back). Both are written by syncState,
// which compares each row with what was last written, so no change site needs its own save call.
// Raids and Endless/Daily Rift runs are saved the same way (runRec.Kind), and so is the running world event
// (one "wevent" row with the schedule); see reopen and restoreWorldEvent.
// shortcut: ready checks, invites, merge asks, raid groups and party-finder queues stay in memory (they last
// seconds); a restart ends them.

const (
	partyGraceMs  = 30 * 60_000       // a party nobody has been online in for this long is disbanded
	runResumeMs   = 10 * 60_000       // an active run last seen longer ago than this is closed
	runKeepMs     = 7 * 24 * 3600_000 // a closed run's return points are kept this long for members who were away
	stateEveryMs  = 1000              // how often syncState looks for changes
	stateSeenStep = 60_000            // a run's "last seen" stamp moves in steps this big (fewer writes)
)

// stateStore persists parties and runs (the postgres game repository).
type stateStore interface {
	LoadState(ctx context.Context, kind string) ([]entities.StateRow, error)
	SaveState(ctx context.Context, kind string, id int64, data []byte) error
	DeleteState(ctx context.Context, kind string, id int64) error
}

type stateKey struct {
	kind string
	id   int64
}

type partyRec struct {
	ID      int64            `json:"id"`
	Leader  int64            `json:"leader"`
	Loot    string           `json:"loot"`
	Members []int64          `json:"members"`
	RR      int              `json:"rr"`
	EmptyAt int64            `json:"emptyAt"`
	Names   map[int64]string `json:"names"`
}

type retRec struct {
	Zone string  `json:"zone"`
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
}

// runRec is a run's saved stage state. Members are the keys of Returns.
type runRec struct {
	ID        int64            `json:"id"`
	Dungeon   string           `json:"dungeon"`
	Diff      string           `json:"diff"`
	Party     int64            `json:"party"`
	Size      int              `json:"size"`
	Stage     int              `json:"stage"`
	Final     bool             `json:"final"`
	State     string           `json:"state"`
	StartedAt int64            `json:"startedAt"`
	ClearedAt int64            `json:"clearedAt"`
	Seen      int64            `json:"seen"` // the last time the run was known alive; once Closed, when it closed
	Closed    bool             `json:"closed"`
	Returns   map[int64]retRec `json:"returns"`
	Dry       []int64          `json:"dry"`
	Kind      string           `json:"kind,omitempty"` // "" a dungeon; "raid", "rift" or "drift"
	Boss      string           `json:"boss,omitempty"` // raid: the boss of the week it was started under
	Won       bool             `json:"won,omitempty"`  // raid
	Inst      *instRec         `json:"inst,omitempty"` // rift and drift
}

// instRec is an Endless/Daily Rift run's saved state (instance, exported for JSON).
type instRec struct {
	Kind   string   `json:"kind"`
	From   int      `json:"from"`
	Floor  int      `json:"floor"`
	Wave   int      `json:"wave"`
	State  string   `json:"state"`
	NextAt int64    `json:"nextAt"`
	EndAt  int64    `json:"endAt"`
	Best   int      `json:"best"`
	BestAt int64    `json:"bestAt"`
	Mods   []string `json:"mods"`
	Owner  int64    `json:"owner"`
	Level  int      `json:"level"`
	Day    int64    `json:"day"`
	Paid   bool     `json:"paid"`
}

// recDef rebuilds the definition, map and zone of a saved run; nil when the data no longer has them.
func (w *World) recDef(rec *runRec) (*gamedata.Dungeon, *gamedata.DungeonMap, *gamedata.Zone) {
	d := w.deps.Data
	switch rec.Kind {
	case "raid":
		if dg, zdef := w.raidDef(rec.Boss, rec.Size); dg != nil {
			return dg, &gamedata.DungeonMap{Rooms: raidRooms}, zdef
		}
	case "rift", "drift":
		if zdef := d.Zones[riftZone]; zdef != nil && rec.Inst != nil && w.rl() != nil {
			return instDef(rec.Kind), &gamedata.DungeonMap{}, zdef
		}
	default:
		if dg := d.Dungeons.List[rec.Dungeon]; dg != nil && d.Dungeons.Maps[dg.Zone] != nil && d.Zones[dg.Zone] != nil {
			return dg, d.Dungeons.Maps[dg.Zone], d.Zones[dg.Zone]
		}
	}
	return nil, nil, nil
}

// recExpiry is when a waiting run stops being resumable.
func (w *World) recExpiry(rec *runRec) int64 {
	switch {
	case rec.Closed:
		return rec.Seen
	case rec.State == "cleared":
		return rec.ClearedAt + w.deps.Data.Dungeons.CloseMs
	}
	return rec.Seen + runResumeMs
}

// LoadState reads the saved parties and runs; call it once after New, before players join.
func (w *World) LoadState(ctx context.Context) error {
	if w.deps.State == nil {
		return nil
	}
	ps, err := w.deps.State.LoadState(ctx, "party")
	if err != nil {
		return err
	}
	ev, err := w.deps.State.LoadState(ctx, "wevent")
	if err != nil {
		return err
	}
	rs, err := w.deps.State.LoadState(ctx, "run")
	if err != nil {
		return err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	now := w.nowMs()
	for _, row := range ps {
		var rec partyRec
		if json.Unmarshal(row.Data, &rec) != nil {
			continue
		}
		w.partySeq = max(w.partySeq, row.ID)
		w.stateSaved[stateKey{"party", row.ID}] = "" // known to the store: a later sync deletes it if it goes away
		if rec.EmptyAt == 0 {                        // it was alive when the server stopped: the grace starts now
			rec.EmptyAt = now
		}
		if len(rec.Members) < 2 || now-rec.EmptyAt > partyGraceMs {
			w.stateSaved[stateKey{"party", row.ID}] = "" // dropped: the next sync deletes the row
			continue
		}
		w.parties[row.ID] = &party{id: row.ID, leader: rec.Leader, loot: rec.Loot, members: rec.Members, rr: rec.RR,
			emptyAt: rec.EmptyAt, names: rec.Names}
	}
	for _, row := range rs {
		var rec runRec
		w.runSeq = max(w.runSeq, row.ID)
		w.stateSaved[stateKey{"run", row.ID}] = ""
		if json.Unmarshal(row.Data, &rec) != nil || rec.Returns == nil {
			continue
		}
		rec.ID = row.ID
		if dg, _, _ := w.recDef(&rec); dg == nil {
			continue
		}
		w.pend[row.ID] = &rec
	}
	for _, row := range ev {
		w.stateSaved[stateKey{"wevent", row.ID}] = ""
		w.restoreWorldEvent(row.Data, now)
	}
	return nil
}

// syncState writes every party and run that changed since the last write and deletes the ones that are gone.
// It also ends parties nobody has been online in for the grace period and forgets old closed runs.
func (w *World) syncState(now int64, force bool) {
	if w.deps.State == nil || !force && now-w.stateAt < stateEveryMs {
		return
	}
	w.stateAt = now
	for id, pt := range w.parties {
		if pt.emptyAt != 0 && now-pt.emptyAt > partyGraceMs {
			delete(w.parties, id)
		}
	}
	for id, rec := range w.pend {
		if len(rec.Returns) == 0 || now > w.recExpiry(rec)+runKeepMs {
			delete(w.pend, id)
		}
	}
	want := map[stateKey]string{}
	put := func(k stateKey, v any) {
		b, err := json.Marshal(v)
		if err != nil {
			w.deps.Log.Printf("world: marshal %s %d: %v", k.kind, k.id, err)
			return
		}
		want[k] = string(b)
	}
	for id, pt := range w.parties {
		put(stateKey{"party", id}, partyRec{ID: id, Leader: pt.leader, Loot: pt.loot, Members: pt.members, RR: pt.rr,
			EmptyAt: pt.emptyAt, Names: pt.names})
	}
	for id, r := range w.runs {
		put(stateKey{"run", id}, w.runRecOf(r, now))
	}
	if rec := w.wevRecOf(); rec != nil {
		put(stateKey{"wevent", 1}, rec)
	}
	for id, rec := range w.pend {
		put(stateKey{"run", id}, rec)
	}
	st := w.deps.State
	for k, v := range want {
		if w.stateSaved[k] == v {
			continue
		}
		w.stateSaved[k] = v
		data := []byte(v)
		w.enqueue("save "+k.kind, func(ctx context.Context) error { return st.SaveState(ctx, k.kind, k.id, data) })
	}
	for k := range w.stateSaved {
		if _, ok := want[k]; !ok {
			delete(w.stateSaved, k)
			w.enqueue("delete "+k.kind, func(ctx context.Context) error { return st.DeleteState(ctx, k.kind, k.id) })
		}
	}
}

func (w *World) runRecOf(r *dungeonRun, now int64) *runRec {
	rec := &runRec{ID: r.id, Dungeon: r.def.ID, Diff: r.diff, Party: r.party, Size: r.size, Stage: r.stage, Final: r.final,
		State: r.state, StartedAt: r.startedAt, ClearedAt: r.clearedAt, Seen: now / stateSeenStep * stateSeenStep,
		Returns: map[int64]retRec{}}
	switch {
	case r.raid != nil:
		rec.Kind, rec.Boss, rec.Won = "raid", r.raid.boss, r.raid.won
	case r.inst != nil:
		in := r.inst
		rec.Kind, rec.Inst = in.kind, &instRec{in.kind, in.from, in.floor, in.wave, in.state, in.nextAt, in.endAt, in.best,
			in.bestAt, in.mods, in.owner, in.level, in.day, in.paid}
		rec.Closed = in.paid // a Daily Rift attempt is settled once its owner leaves: nothing to resume
	}
	for id, rp := range r.returns {
		rec.Returns[id] = retRec{rp.zone, rp.x, rp.y}
	}
	for id, d := range r.dry {
		if d {
			rec.Dry = append(rec.Dry, id)
		}
	}
	slices.Sort(rec.Dry)
	return rec
}

// tombstone keeps the return points of a closed run's members who are offline, so their next login puts
// them back where they entered from.
func (w *World) tombstone(r *dungeonRun) {
	if w.deps.State == nil {
		return
	}
	rec := w.runRecOf(r, w.nowMs())
	for id := range rec.Returns {
		if w.players[id] != nil {
			delete(rec.Returns, id)
		}
	}
	if len(rec.Returns) > 0 {
		rec.Closed, rec.Seen = true, w.nowMs()
		w.pend[r.id] = rec
	}
}

// reopen rebuilds a saved run: its zone copy, its stage fresh, its members' return points.
func (w *World) reopen(rec *runRec) *dungeonRun {
	dg, m, zdef := w.recDef(rec)
	party := rec.Party
	if w.parties[party] == nil {
		party = 0
	}
	now := w.nowMs()
	r := w.openRun(rec.ID, dg, m, zdef, rec.Diff, rec.Size, party)
	r.stage, r.final, r.state, r.clearedAt = rec.Stage, rec.Final, rec.State, rec.ClearedAt
	gap := now - rec.Seen // the time down is not run time
	r.startedAt = now - (rec.Seen - rec.StartedAt)
	switch {
	case rec.Kind == "raid":
		r.raid = &raidState{boss: rec.Boss, level: dg.Level, won: rec.Won}
	case rec.Inst != nil:
		i := rec.Inst
		r.inst = &instance{kind: i.Kind, from: i.From, floor: i.Floor, wave: i.Wave, state: i.State, nextAt: i.NextAt + gap,
			endAt: i.EndAt + gap, best: i.Best, bestAt: i.BestAt + gap, mods: i.Mods, owner: i.Owner, level: i.Level, day: i.Day, paid: i.Paid}
	}
	for id, rp := range rec.Returns {
		r.returns[id] = returnPoint{rp.Zone, rp.X, rp.Y}
	}
	for _, id := range rec.Dry {
		r.dry[id] = true
	}
	delete(w.pend, rec.ID)
	switch {
	case r.state != "active":
	case r.inst != nil && r.inst.state == "fight" && r.inst.kind == "rift":
		w.spawnFloor(r, r.inst.floor)
	case r.inst != nil && r.inst.state == "fight":
		w.spawnWave(r)
	case r.inst == nil && (r.stage < r.last() || r.final):
		w.spawnStage(r, r.stage)
	}
	return r
}

// backFrom is the spot a member comes back to when their run is over, if it is still walkable.
func (w *World) backFrom(rp returnPoint) (*zone, float64, float64, bool) {
	if z := w.zone(rp.zone); z != nil && !z.def.Blocked(rp.x, rp.y) {
		return z, rp.x, rp.y, true
	}
	return nil, 0, 0, false
}

// runEntry is where a character who logged off inside a dungeon comes back: inside its run when that is
// still open (or waiting to be reopened), else at the return point it entered from. ok is false when the
// character has no run; the caller then sends it to the gate.
func (w *World) runEntry(ch Character) (z *zone, x, y float64, ok bool) {
	var run *dungeonRun
	for _, r := range w.runs {
		if _, in := r.returns[ch.ID]; in && r.def.Zone == ch.Zone {
			run = r
		}
	}
	if run != nil && run.inst != nil && run.inst.paid { // a Daily Rift attempt settled when its owner left
		rp := run.returns[ch.ID]
		delete(run.returns, ch.ID)
		return w.backFrom(rp)
	}
	if run == nil {
		for _, rec := range w.pend {
			rp, in := rec.Returns[ch.ID]
			if !in {
				continue
			}
			if dg, _, _ := w.recDef(rec); dg.Zone != ch.Zone {
				continue
			}
			if rec.Closed || w.nowMs() > w.recExpiry(rec) { // closed while the member was away
				delete(rec.Returns, ch.ID)
				return w.backFrom(returnPoint{rp.Zone, rp.X, rp.Y})
			}
			run = w.reopen(rec)
			break
		}
	}
	if run == nil {
		return nil, 0, 0, false
	}
	if ch.HasPos && !run.z.blocker().Blocked(ch.X, ch.Y) {
		return run.z, ch.X, ch.Y, true
	}
	return run.z, gamedata.TileCenter(run.z.def.Spawn.TX), gamedata.TileCenter(run.z.def.Spawn.TY), true
}
