package world

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/rift"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/gamedata"
)

// The Endless Rift ({t:"rift", op: enter|leave|top}) and the Daily Rift ({t:"drift", op: enter|leave|view}).
// Both are a private copy of the d_rift tower map held as a dungeonRun with an `inst` (dungeon.go's run
// machinery: private zone, closeRun, leaveRun), played floor after floor (rift) or wave after wave (drift):
// a "break", then a "fight" with a time limit, then the next one; "over" when time runs out (or, in the
// Daily Rift, the player falls or the 15 waves are done). Monsters give no EXP, gold or drops (rewardsOff);
// floors pay once a week through the paid mask kept in life.rw.rf, waves through life.cx.
// A run is saved at floor/wave level (persist.go): after a restart the first member to log in finds the
// current floor fresh.
// shortcut: a party cannot join a climb already begun; a Daily Rift attempt is spent at entry; the Daily Rift's monsters are the nearest-level ones from the Endless
// Rift's lists, the same for everyone that day, and the two modifiers of a day come from rift.Mods.

const (
	riftZone     = "d_rift"
	riftID       = "rift" // the ready check's dungeon id, as the client expects
	driftHPMul   = 1.2    // "Thick Hides": monsters have 20% more health
	driftAtkMul  = 1.15   // "Sharp Claws": monsters hit 15% harder
	driftRows    = 20
	driftTopMail = "Daily Rift: rank %s"
)

var (
	errRiftParty  = errors.New("At most 5 may climb together")
	errDriftDone  = errors.New("You have already run today's rift")
	errDriftWhere = errors.New("You cannot enter the Daily Rift here")
	errDriftFight = errors.New("You can't enter while in combat")
	errNoPotions  = errors.New("Potions cannot be used")
	// riftReady marks a ready check as the Endless Rift's rather than a dungeon's.
	riftReady = &gamedata.Dungeon{ID: riftID}
)

// riftSave is the saved part of the Endless Rift: the record (all time), the week it holds paid floors for,
// the paid floors (hex mask) and the EXP and gold milestones taken (hex mask): the client's life.rw.rf.
type riftSave struct {
	Rec  int    `json:"rec"`
	Wk   int64  `json:"wk"`
	Paid string `json:"paid"`
	Ms   string `json:"ms,omitempty"`
}

// driftSave is the Daily Rift's part of the client's life.cx: the day of the last attempt, its waves, and
// the milestones taken this week (mw is the week, mm a bit mask).
type driftSave struct {
	DD int64 `json:"dd"`
	DW int   `json:"dw"`
	MW int64 `json:"mw"`
	MM int   `json:"mm"`
}

// instance is what a rift or Daily Rift run adds to a dungeonRun.
type instance struct {
	kind   string // "rift" or "drift"
	from   int    // rift: floors skipped at the start
	floor  int    // rift: the floor in play, or the last one cleared during a break
	wave   int    // drift: likewise
	state  string // "break", "fight" or "over"
	nextAt int64  // end of the break
	endAt  int64  // the fight is lost after this
	best   int    // floors (waves) cleared by the end of the run: the highest reached
	bestAt int64  // when best was reached
	mods   []string
	owner  int64 // drift: the one player
	level  int   // drift: their level when they entered
	day    int64 // drift: the day the attempt belongs to
	paid   bool  // drift: the result was recorded and rewarded
}

func (w *World) rl() *rift.Rules { return w.deps.Data.Rift }

// riftIO runs a store call off the lock; the func it returns (if any) runs under the lock.
func (w *World) riftIO(call func(ctx context.Context, st riftStore) func()) {
	st := w.deps.Rift
	if st == nil {
		return
	}
	w.saves.Add(1)
	go func() {
		defer w.saves.Done()
		ctx, cancel := context.WithTimeout(context.Background(), saveTimout)
		defer cancel()
		if apply := call(ctx, st); apply != nil {
			w.mu.Lock()
			defer w.mu.Unlock()
			apply()
		}
	}()
}

// riftOp handles {t:"rift", op, from}.
func (w *World) riftOp(p *Player, in Input) {
	var err error
	switch in.Op {
	case "enter":
		err = w.riftEnter(p, in.From)
	case "leave":
		if p.run != nil && p.run.inst != nil && p.run.inst.kind == "rift" {
			w.leaveRun(p)
		}
	case "top":
		w.riftTop(p)
	default:
		err = errNotYet
	}
	if err != nil {
		w.refuse(p, err)
	}
}

// driftOp handles {t:"drift", op: enter|leave|view}.
func (w *World) driftOp(p *Player, in Input) {
	var err error
	switch in.Op {
	case "enter":
		err = w.driftEnter(p)
	case "leave":
		if p.run != nil && p.run.inst != nil && p.run.inst.kind == "drift" {
			w.leaveRun(p)
		}
	case "view":
		w.driftView(p)
	default:
		err = errNotYet
	}
	if err != nil {
		w.refuse(p, err)
	}
}

// riftRoll starts the week over for the paid floors (the client's nLe); the record stays.
func (w *World) riftRoll(p *Player) {
	if wk := rift.Week(w.nowMs()); p.life.Rift.Wk != wk {
		p.life.Rift.Wk, p.life.Rift.Paid, p.life.Rift.Ms = wk, "", ""
	}
}

// riftFill puts the rift record and the Daily Rift's day into the life object.
func (w *World) riftFill(p *Player, out map[string]any) {
	rf := map[string]any{"rec": p.life.Rift.Rec, "wk": p.life.Rift.Wk, "paid": p.life.Rift.Paid}
	if p.life.Rift.Ms != "" {
		rf["ms"] = p.life.Rift.Ms
	}
	if rw, ok := out["rw"].(map[string]any); ok {
		rw["rf"] = rf
	}
	if cx, ok := out["cx"].(map[string]any); ok {
		d := p.life.Drift
		cx["dd"], cx["dw"] = d.DD, d.DW
		if d.MM != 0 {
			cx["mw"], cx["mm"] = d.MW, d.MM
		}
	}
}

// ---- instances ----

// instDef is the placeholder dungeon a rift run holds.
func instDef(kind string) *gamedata.Dungeon {
	return &gamedata.Dungeon{ID: kind, Zone: riftZone, Stages: make([]gamedata.Stage, 1)}
}

// newInst opens a private copy of the tower map for a run.
func (w *World) newInst(kind string, size int) *dungeonRun {
	zdef := w.deps.Data.Zones[riftZone]
	if zdef == nil {
		return nil
	}
	w.runSeq++
	r := &dungeonRun{id: w.runSeq, def: instDef(kind),
		m: &gamedata.DungeonMap{}, diff: "normal", size: size, state: "active", startedAt: w.nowMs(),
		nextID: monsterIDBase, returns: map[int64]returnPoint{}, dry: map[int64]bool{}, inst: &instance{kind: kind, state: "break"}}
	r.key = fmt.Sprintf("%s#%d", riftZone, r.id)
	r.z = newZone(w, zdef)
	r.z.run = r
	w.zones[r.key], w.runs[r.id] = r.z, r
	r.inst.nextAt = r.startedAt + w.rl().BreakMs
	return r
}

func (w *World) enterInst(r *dungeonRun, p *Player) {
	r.returns[p.char.ID] = returnPoint{zone: p.zone.def.ID, x: p.x, y: p.y}
	w.transferTo(p, r.z, gamedata.TileCenter(r.z.def.Spawn.TX), gamedata.TileCenter(r.z.def.Spawn.TY))
	p.run = r
	w.sendInst(r)
}

// instSpawn brings n monsters of the given definitions (alternating) into the tower's open ground.
func (w *World) instSpawn(r *dungeonRun, defs []*gamedata.Monster) {
	area := gamedata.SpawnArea{TX: r.z.def.W / 2, TY: r.z.def.H/2 - 3, R: 15}
	for _, md := range defs {
		r.nextID++
		m := &monster{id: r.nextID, def: md, area: area, stage: 1}
		r.z.spawn(m)
		r.z.monsters[m.id] = m
	}
}

// instMonster is a monster definition with its health, damage and defence scaled.
func instMonster(md *gamedata.Monster, hp, atk, def float64) *gamedata.Monster {
	c := md.Scaled(hp, atk, 1, 1, 0)
	c.Def = md.Def * def
	return c
}

// spawnFloor fills a rift floor: a guardian (one monster, scaled by its floor's strength and the party) on
// every fifth floor, else Count monsters of the floor's two types.
func (w *World) spawnFloor(r *dungeonRun, f int) {
	rl := w.rl()
	fl := rl.Floor(f)
	var defs []*gamedata.Monster
	if fl.G > 0 {
		if md := w.deps.Data.Monsters[fl.Types[0]]; md != nil {
			defs = append(defs, instMonster(md, fl.Mul.HP*gamedata.BossPartyHPScale(r.size), fl.Mul.Atk, fl.Mul.Def))
		}
	} else {
		for i := range rift.Count(f, r.size) {
			if md := w.deps.Data.Monsters[fl.Types[i%len(fl.Types)]]; md != nil {
				defs = append(defs, md)
			}
		}
	}
	w.instSpawn(r, defs)
}

// instNext ends a break: the next floor or wave begins.
func (w *World) instNext(r *dungeonRun, now int64) {
	in := r.inst
	in.state = "fight"
	if in.kind == "rift" {
		in.floor++
		in.endAt = now + w.rl().FloorMs
		w.spawnFloor(r, in.floor)
	} else {
		in.wave++
		in.endAt = now + w.rl().WaveMs(in.mods)
		w.spawnWave(r)
	}
	w.sendInst(r)
}

// instOver ends the run: the monsters leave and the room closes after a while.
func (w *World) instOver(r *dungeonRun, now int64) {
	in := r.inst
	in.state, r.state, r.clearedAt = "over", "cleared", now
	for _, m := range r.z.monsters {
		if m.alive() {
			m.hp, m.state, m.target, m.hideAt, m.respawnAt, m.hpDirty = 0, dead, 0, now, math.MaxInt64, true
		}
	}
	if in.kind == "drift" {
		w.driftFinish(r)
	}
	w.sendInst(r)
}

// instKill moves a run on when its floor or wave has no monsters left.
func (w *World) instKill(r *dungeonRun) {
	in := r.inst
	if in.state != "fight" || r.left() > 0 {
		return
	}
	now := w.nowMs()
	if in.kind == "rift" {
		w.riftCleared(r, now)
	} else {
		w.driftCleared(r, now)
	}
	w.sendInst(r)
}

// tickInsts runs the breaks, the time limits and the closing of rift runs.
func (w *World) tickInsts(now int64) {
	for _, r := range w.runs {
		in := r.inst
		switch {
		case in == nil:
			continue
		case len(r.z.players) == 0:
			if r.emptySince == 0 {
				r.emptySince = now
			} else if now-r.emptySince >= w.deps.Data.Dungeons.EmptyMs {
				w.closeRun(r)
			}
			continue
		}
		r.emptySince = 0
		switch {
		case in.state == "break" && now >= in.nextAt:
			w.instNext(r, now)
		case in.state == "fight" && (now >= in.endAt || in.kind == "drift" && !w.driftAlive(r)):
			w.instOver(r, now)
		case in.state == "over" && now-r.clearedAt >= w.deps.Data.Dungeons.CloseMs:
			w.closeRun(r)
			continue
		}
		if now-r.sentAt >= 1000 {
			w.sendInst(r)
		}
	}
}

// instLeft is called as a player's part in a run ends (they leave, are carried out or log off): a Daily
// Rift attempt is settled with what was cleared so far, and the client's tracker is cleared.
func (w *World) instLeft(p *Player) {
	r := p.run
	if r == nil || r.inst == nil {
		return
	}
	if r.inst.kind == "drift" {
		w.driftFinish(r)
		w.send(p.conn, map[string]any{"t": "drift", "run": nil})
		return
	}
	w.send(p.conn, map[string]any{"t": "rift", "run": nil})
}

// sendInst sends the tracker: {t:"rift", run:{floor,state,left,time,best}} or the Daily Rift's with wave and mods.
func (w *World) sendInst(r *dungeonRun) {
	in := r.inst
	now := w.nowMs()
	r.sentAt = now
	run := map[string]any{"state": in.state, "left": r.left(), "best": in.best, "time": max(0, (in.endAt-now+999)/1000)}
	t := in.kind
	if t == "rift" {
		run["floor"] = in.floor
	} else {
		run["wave"], run["mods"] = in.wave, in.mods
	}
	msg := map[string]any{"t": t, "run": run}
	for _, p := range r.z.players {
		w.send(p.conn, msg)
	}
}

// ---- the Endless Rift ----

func (w *World) riftEnter(p *Player, from int) error {
	rl := w.rl()
	switch {
	case rl == nil:
		return errNotYet
	case p.char.Level < rl.MinLevel:
		return fmt.Errorf("Requires level %d", rl.MinLevel)
	case !p.alive():
		return errDead
	case p.run != nil:
		return errInDungeon
	case p.arena || p.duel != nil:
		return errDuelBusy
	case !w.nearKind(p, "riftwarden"):
		return errNotNear
	}
	players := []*Player{p}
	if pt := w.partyOf(p); pt != nil {
		switch {
		case pt.leader != p.char.ID:
			return errNotDungeonLdr
		case len(pt.members) > rl.PartyMax:
			return errRiftParty
		}
		for _, id := range pt.members {
			if o := w.players[id]; o != nil && o != p && o.run == nil && o.alive() && o.char.Level >= rl.MinLevel &&
				o.zone == p.zone && math.Hypot(o.x-p.x, o.y-p.y) <= w.deps.Data.Dungeons.GatherRange {
				players = append(players, o)
			}
		}
	}
	from = w.riftFrom(players, from)
	if len(players) == 1 {
		w.riftStart(players, from)
		return nil
	}
	pt := w.partyOf(p)
	rc := &readyCheck{dungeon: riftReady, diff: fmt.Sprintf("floor %d", from+1), from: p, floor: from,
		until: w.nowMs() + w.deps.Data.Dungeons.ReadyMs, ok: map[int64]bool{p.char.ID: true}}
	for _, o := range players {
		rc.wait = append(rc.wait, o.char.ID)
	}
	w.ready[pt.id] = rc
	w.sendReady(rc)
	return nil
}

// riftFrom is the floor a climb may start from: the checkpoint asked for, no higher than every member's record allows.
func (w *World) riftFrom(players []*Player, want int) int {
	rl := w.rl()
	from := max(0, min(rl.TopFloor, want)) / rl.Checkpoint * rl.Checkpoint
	for _, o := range players {
		from = min(from, rl.SkipFloor(o.life.Rift.Rec))
	}
	return from
}

// riftStart opens the climb for these players (every one has agreed) and pays the floors a skip passes.
func (w *World) riftStart(players []*Player, from int) {
	players = slices.DeleteFunc(players, func(o *Player) bool { return o.run != nil || !o.alive() || w.players[o.char.ID] != o })
	if len(players) == 0 {
		return
	}
	from = w.riftFrom(players, from)
	r := w.newInst("rift", len(players))
	if r == nil {
		return
	}
	r.inst.from, r.inst.floor = from, from
	for _, p := range players {
		w.riftRoll(p)
		if floors := w.rl().Unpaid(p.life.Rift.Paid, from); len(floors) > 0 {
			var give []item.Item
			for _, f := range floors {
				p.life.Rift.Paid = w.rl().MarkPaid(p.life.Rift.Paid, f)
				give = append(give, w.riftDrops(f)...)
			}
			w.riftGive(p, give)
			w.sendLife(p)
			w.save(p.char.ID, p.progress())
		}
		w.enterInst(r, p)
	}
}

// riftDrops is what floor f pays (the client's aLe): a stone and Soul Essence, and on every tenth floor a
// soul of the floor's tier and armament material.
func (w *World) riftDrops(f int) []item.Item {
	d := w.deps.Data
	ess := plainItem(d.Souls.Essence, d.Rift.Floors[f-1].Ess)
	ess.Bd = 1
	out := []item.Item{plainItem("upgrade_stone", 1), ess}
	if f%10 == 0 {
		out = append(out, d.Souls.NewSoul(w.deps.Rand, d.Souls.RiftTier(f), ""),
			plainItem(rift.ArmMat(f), 1+int(math.Floor(w.deps.Rand.Float64()*3))))
	}
	return out
}

// riftGive puts a reward in the bag; one that does not fit goes to the mailbox whole, so a full bag never
// costs a weekly reward.
func (w *World) riftGive(p *Player, items []item.Item) {
	if len(items) == 0 {
		return
	}
	trial := p.bag.Clone()
	added, lost := w.deps.Data.Items.Add(&trial, items, newUID)
	if lost == 0 {
		p.bag = trial
		w.send(p.conn, map[string]any{"t": "loot", "gold": 0, "items": added})
		w.sendInv(p)
		return
	}
	raw, _ := json.Marshal(items)
	m := entities.Mail{ToID: p.char.ID, FromName: "Rift Warden", Subject: "Endless Rift rewards",
		Body: "Your bag was full: the rewards are attached.", Items: raw, CreatedAt: w.deps.Now()}
	w.sys(p, "", "Your bag is full: the Rift's rewards were sent by mail.")
	if st := w.deps.Social; st != nil {
		id := p.char.ID
		w.persistChar(id, func(ctx context.Context) func() {
			if err := st.SendMail(ctx, m); err != nil {
				w.deps.Log.Printf("world: rift mail to %d (%s): %v", id, raw, err)
				return nil
			}
			return func() { w.refreshMail(id) }
		})
	}
}

// riftCleared pays the floor everyone in the run climbed and starts the break (or ends the climb at the top).
func (w *World) riftCleared(r *dungeonRun, now int64) {
	in, rl := r.inst, w.rl()
	in.best, in.bestAt = in.floor, now
	secs := int((now - r.startedAt) / 1000)
	week := rift.Week(now)
	for _, p := range r.z.players {
		w.riftRoll(p)
		rf := &p.life.Rift
		rf.Rec = max(rf.Rec, in.floor)
		var give []item.Item
		if !rl.Paid(rf.Paid, in.floor) {
			rf.Paid = rl.MarkPaid(rf.Paid, in.floor)
			give = w.riftDrops(in.floor)
		}
		if g := rl.Drift.Group; in.floor%g == 0 && !rl.MilestoneDone(rf.Ms, in.floor/g) { // skipped floors pay no EXP or gold
			rf.Ms = rl.MarkMilestone(rf.Ms, in.floor/g)
			exp, gold := rl.Milestone(in.floor/g, p.char.Level)
			p.char.Gold += gold
			w.send(p.conn, map[string]any{"t": "loot", "gold": gold, "items": []item.Item{}})
			w.gainExp(p, exp)
		}
		w.riftGive(p, give)
		w.track(p, "rift", 1)
		w.ladderScore(p.char.ID, "rift", int64(in.floor)) // max mode: the highest floor this season
		w.seasonGain(p, "rift")                           // sends the life object and saves
		id, floor, size := p.char.ID, in.floor, r.size
		w.riftIO(func(ctx context.Context, st riftStore) func() {
			if err := st.RiftRecord(ctx, week, id, floor, secs, size); err != nil {
				w.deps.Log.Printf("world: rift record for %d: %v", id, err)
			}
			return nil
		})
	}
	if in.floor >= rl.TopFloor {
		w.instOver(r, now)
		return
	}
	in.state, in.nextAt = "break", now+rl.BreakMs
}

// riftTop sends the week's ladder ({t:"rifttop", rows}).
func (w *World) riftTop(p *Player) {
	id, week, rl := p.char.ID, rift.Week(w.nowMs()), w.rl()
	send := func(rows []map[string]any) {
		if o := w.players[id]; o != nil {
			w.send(o.conn, map[string]any{"t": "rifttop", "rows": rows})
		}
	}
	if w.deps.Rift == nil {
		send([]map[string]any{})
		return
	}
	w.riftIO(func(ctx context.Context, st riftStore) func() {
		list, err := st.RiftTop(ctx, week, rl.Top)
		if err != nil {
			w.deps.Log.Printf("world: rift top: %v", err)
		}
		rows := []map[string]any{}
		for _, r := range list {
			rows = append(rows, map[string]any{"name": r.Name, "job": r.Job, "stage": r.Stage, "floor": r.V, "secs": r.Secs, "party": r.Party})
		}
		return func() { send(rows) }
	})
}

// ---- the Daily Rift ----

func (w *World) driftEnter(p *Player) error {
	rl, now := w.rl(), w.nowMs()
	if rl == nil {
		return errNotYet
	}
	seer := w.nearKind(p, "riftseer")
	switch {
	case p.char.Level < rl.Drift.MinLevel:
		return fmt.Errorf("Requires level %d", rl.Drift.MinLevel)
	case !p.alive():
		return errDead
	case p.life.Drift.DD == rift.Day(now):
		return errDriftDone
	case p.run != nil || p.zone.def.Kind == "dungeon" || p.zone.def.Depth != nil || p.arena || p.duel != nil || p.zone.home != 0:
		return errDriftWhere
	case !seer && p.inCombat(now):
		return errDriftFight
	}
	r := w.newInst("drift", 1)
	if r == nil {
		return errNotYet
	}
	in := r.inst
	in.mods, in.owner, in.level, in.day = rl.Mods(rift.Day(now)), p.char.ID, p.char.Level, rift.Day(now)
	p.life.Drift.DD, p.life.Drift.DW = rift.Day(now), 0 // the attempt is spent as the gate opens
	w.sendLife(p)
	w.save(p.char.ID, p.progress())
	w.enterInst(r, p)
	return nil
}

// spawnWave fills a Daily Rift wave: one boss every fifth wave, else a few of two kinds, all of a level
// that follows the player's (the same picks for everyone on a day).
func (w *World) spawnWave(r *dungeonRun) {
	rl, in, d := w.rl(), r.inst, w.deps.Data
	lv := rift.WaveLevel(in.level, in.wave)
	level := func(id string) int { return d.Monsters[id].Level }
	day := rift.Day(w.nowMs())
	hp, atk := 1.0, 1.0
	if slices.Contains(in.mods, "hp") {
		hp = driftHPMul
	}
	if slices.Contains(in.mods, "atk") {
		atk = driftAtkMul
	}
	var defs []*gamedata.Monster
	if rl.DriftBoss(in.wave) {
		pool := rift.Nearest(rl.Bosses, level, lv, 3)
		defs = append(defs, instMonster(d.Monsters[pool[int(day+int64(in.wave))%len(pool)]], hp, atk, 1))
	} else {
		pool := rift.Nearest(rl.Types, level, lv, 6)
		kinds := []string{pool[int(day+int64(in.wave))%len(pool)], pool[int(day*7+int64(in.wave)*3+1)%len(pool)]}
		for i := range rl.WaveCount(in.wave, in.mods) {
			defs = append(defs, instMonster(d.Monsters[kinds[i%2]], hp, atk, 1))
		}
	}
	w.instSpawn(r, defs)
}

// driftAlive is whether the run's player still stands.
func (w *World) driftAlive(r *dungeonRun) bool {
	p := r.z.players[r.inst.owner]
	return p != nil && p.alive()
}

// driftCleared pays a milestone every fifth wave (EXP and gold, once a week each) and moves on.
func (w *World) driftCleared(r *dungeonRun, now int64) {
	in, rl := r.inst, w.rl()
	in.best, in.bestAt = in.wave, now
	if p := r.z.players[in.owner]; p != nil {
		d := &p.life.Drift
		d.DW = in.wave
		if g := rl.Drift.Group; in.wave%g == 0 {
			k, wk := in.wave/g, rift.Week(now)
			if d.MW != wk {
				d.MW, d.MM = wk, 0
			}
			if d.MM&(1<<(k-1)) == 0 {
				d.MM |= 1 << (k - 1)
				exp, gold := rl.DriftMilestone(k, in.level, in.mods)
				p.char.Gold += gold
				w.send(p.conn, map[string]any{"t": "loot", "gold": gold, "items": []item.Item{}})
				w.gainExp(p, exp)
			}
		}
		w.sendLife(p)
		w.save(p.char.ID, p.progress())
	}
	if in.wave >= rl.Drift.Waves {
		w.instOver(r, now)
		return
	}
	in.state, in.nextAt = "break", now+rl.BreakMs
}

// driftFinish settles the run once: pay by the waves cleared and put the run on the day's board.
func (w *World) driftFinish(r *dungeonRun) {
	in := r.inst
	if in.paid {
		return
	}
	in.paid = true
	p := w.players[in.owner]
	if in.best == 0 || p == nil {
		return
	}
	pay := w.rl().DriftPay(in.best, in.level)
	p.char.Gold += pay.Gold
	items := make([]item.Item, 0, len(pay.Items))
	for _, s := range pay.Items {
		items = append(items, plainItem(s.Base, s.Qty))
	}
	w.send(p.conn, map[string]any{"t": "loot", "gold": pay.Gold, "items": []item.Item{}})
	w.riftGive(p, items)
	w.sendLife(p)
	w.save(p.char.ID, p.progress())
	id, day, waves, secs := p.char.ID, in.day, in.best, int((in.bestAt-r.startedAt)/1000)
	w.riftIO(func(ctx context.Context, st riftStore) func() {
		if err := st.DriftRecord(ctx, day, id, waves, secs); err != nil {
			w.deps.Log.Printf("world: drift record for %d: %v", id, err)
		}
		return nil
	})
}

// driftView sends today's modifiers, when the day ends and the board ({t:"driftinfo", info}).
func (w *World) driftView(p *Player) {
	rl, now := w.rl(), w.nowMs()
	if rl == nil {
		return
	}
	id, day := p.char.ID, rift.Day(now)
	info := map[string]any{"mods": rl.Mods(day), "ends": (day + 1) * 86_400_000, "me": nil, "rows": []map[string]any{}}
	send := func(info map[string]any) {
		if o := w.players[id]; o != nil {
			w.send(o.conn, map[string]any{"t": "driftinfo", "info": info})
		}
	}
	if w.deps.Rift == nil {
		send(info)
		return
	}
	w.riftIO(func(ctx context.Context, st riftStore) func() {
		list, err := st.DriftBoard(ctx, day, id, driftRows)
		if err != nil {
			w.deps.Log.Printf("world: drift board: %v", err)
		}
		rows := []map[string]any{}
		for _, r := range list {
			if r.Rank <= driftRows {
				rows = append(rows, map[string]any{"id": r.ID, "name": r.Name, "job": r.Job, "stage": r.Stage, "waves": r.V, "secs": r.Secs})
			}
			if r.ID == id {
				info["me"] = map[string]any{"rank": r.Rank, "waves": r.V, "secs": r.Secs}
			}
		}
		info["rows"] = rows
		return func() { send(info) }
	})
}

// tickDriftTop mails the top three of every finished day their extra reward, once: the first tick after
// a day ends (and, after a restart, the first tick of the new one) asks the store, which marks and mails
// them in one statement.
func (w *World) tickDriftTop(now int64) {
	d := rift.Day(now)
	if w.driftDay == d || w.deps.Rift == nil || w.rl() == nil {
		w.driftDay = max(w.driftDay, d)
		return
	}
	prev := w.driftDay
	if prev == 0 {
		prev = d - 1
	}
	w.driftDay = d
	var golds []int64
	var items []string
	for _, t := range w.rl().Drift.Top {
		list := make([]item.Item, 0, len(t.Items))
		for _, s := range t.Items {
			list = append(list, plainItem(s.Base, s.Qty))
		}
		raw, _ := json.Marshal(list)
		golds, items = append(golds, t.Gold), append(items, string(raw))
	}
	w.riftIO(func(ctx context.Context, st riftStore) func() {
		if _, err := st.DriftReward(ctx, prev, driftTopMail, "Your run topped the Daily Rift. The reward is attached.", golds, items); err != nil {
			w.deps.Log.Printf("world: drift top mail for day %d: %v", prev, err)
		}
		return nil
	})
}

// driftMod is whether p is in a Daily Rift run under a modifier.
func (w *World) driftMod(p *Player, mod string) bool {
	return p.run != nil && p.run.inst != nil && p.run.inst.kind == "drift" && slices.Contains(p.run.inst.mods, mod)
}

// healMul is what healing is worth to p: halved under Withering Air.
func (w *World) healMul(p *Player) float64 {
	if w.driftMod(p, "halfheal") {
		return 0.5
	}
	return 1
}

// riftStore is the Endless Rift ladder and the Daily Rift board (the postgres game repository).
type riftStore interface {
	RiftRecord(ctx context.Context, week, id int64, floor, secs, party int) error
	RiftTop(ctx context.Context, week int64, limit int) ([]entities.RiftRow, error)
	DriftRecord(ctx context.Context, day, id int64, waves, secs int) error
	DriftBoard(ctx context.Context, day, me int64, limit int) ([]entities.RiftRow, error)
	DriftReward(ctx context.Context, day int64, subject, body string, golds []int64, items []string) (int64, error)
}
