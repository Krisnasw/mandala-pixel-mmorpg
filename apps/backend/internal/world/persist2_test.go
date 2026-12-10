package world

import (
	"testing"
	"time"
)

func TestRaidSurvivesARestart(t *testing.T) {
	w, clock, c := dungeonWorld(t)
	w.deps.State = &fakeState{rows: map[stateKey][]byte{}}
	a, b, _ := openRaid(w, c)
	w.Handle(a, Input{T: "raid", Op: "start"})
	if a.run == nil || a.run.raid == nil {
		t.Fatal("raid started")
	}
	w.mu.Lock()
	clearWave(w, a) // first wave down: the second hall
	w.mu.Unlock()
	r := a.run
	if r.stage != 1 {
		t.Fatalf("second wave: %d", r.stage)
	}
	id, boss, back := r.id, r.raid.boss, r.returns[a.char.ID]
	ca := a.char
	ca.Zone = a.zone.def.ID
	clock.Add(30 * time.Second)
	w.Leave(a)
	w.Leave(b)
	flush(w)
	clock.Add(5 * time.Minute) // the downtime does not count against the raid's 15 minutes
	w2 := restart(t, w)
	conn := &fakeConn{}
	p := w2.Join(conn, ca)
	r2 := p.run
	if r2 == nil || r2.id != id || r2.raid == nil || r2.raid.boss != boss || r2.stage != 1 || r2.left() == 0 || p.zone != r2.z {
		t.Fatalf("back in the second wave: %+v", r2)
	}
	if r2.returns[a.char.ID] != back {
		t.Fatal("return point kept")
	}
	if got := w2.nowMs() - r2.startedAt; got > 31_000 {
		t.Fatalf("run time excludes the downtime: %d ms", got)
	}
	if conn.last("raid")["run"].(map[string]any)["stage"] != 2.0 {
		t.Fatalf("tracker: %v", conn.last("raid"))
	}
}

// riftRun climbs to floor 3 in the fight state and returns the player's character as saved on logout.
func riftRun(t *testing.T) (*World, *testClock, Character, *Player) {
	t.Helper()
	w, clock, p, _, _ := riftWorld(t)
	w.deps.State = &fakeState{rows: map[stateKey][]byte{}}
	w.Handle(p, Input{T: "rift", Op: "enter"})
	if p.run == nil || p.run.inst == nil {
		t.Fatal("in the rift")
	}
	w.mu.Lock()
	climb(w, clock, p, 2)
	clock.Add(time.Duration(w.rl().BreakMs+1) * time.Millisecond)
	w.tickDungeons(w.nowMs())
	w.mu.Unlock()
	if in := p.run.inst; in.state != "fight" || in.floor != 3 {
		t.Fatalf("floor 3 in play: %+v", in)
	}
	c := p.char
	c.Zone = p.zone.def.ID
	return w, clock, c, p
}

func TestRiftSurvivesARestartAtItsFloor(t *testing.T) {
	w, clock, c, p := riftRun(t)
	id, back := p.run.id, p.run.returns[c.ID]
	left := p.run.inst.endAt - w.nowMs()
	w.Leave(p)
	flush(w)
	clock.Add(3 * time.Minute)

	w2 := restart(t, w)
	conn := &fakeConn{}
	p2 := w2.Join(conn, c)
	r := p2.run
	if r == nil || r.id != id || r.inst == nil || r.inst.floor != 3 || r.inst.state != "fight" || r.left() == 0 || p2.zone != r.z {
		t.Fatalf("back on floor 3 with its monsters: %+v", r)
	}
	if r.returns[c.ID] != back {
		t.Fatal("return point kept")
	}
	if got := r.inst.endAt - w2.nowMs(); got < left || got > left+stateSeenStep {
		t.Fatalf("the floor timer excludes the downtime: %d vs %d", got, left)
	}
	if conn.last("rift")["run"].(map[string]any)["floor"] != 3.0 {
		t.Fatalf("tracker: %v", conn.last("rift"))
	}
}

func TestExpiredRiftSendsMembersBack(t *testing.T) {
	w, clock, c, p := riftRun(t)
	back := p.run.returns[c.ID]
	w.Leave(p)
	flush(w)
	clock.Add((runResumeMs + stateSeenStep + 1000) * time.Millisecond)

	w2 := restart(t, w)
	p2 := w2.Join(&fakeConn{}, c)
	if p2.run != nil || p2.zone.def.ID != back.zone || p2.x != back.x || p2.y != back.y {
		t.Fatalf("the rift closed while down: %s", p2.zone.def.ID)
	}
	flush(w2)
	if w2.deps.State.(*fakeState).count("run") != 0 {
		t.Fatal("the closed run is gone once its last member is back")
	}
}

func TestSettledDailyRiftIsNotResumed(t *testing.T) {
	w, _, p, _, _ := riftWorld(t)
	w.deps.State = &fakeState{rows: map[stateKey][]byte{}}
	toNPC(w, p, "riftseer:eldoria")
	w.Handle(p, Input{T: "drift", Op: "enter"})
	if p.run == nil || p.run.inst == nil {
		t.Fatal("in the daily rift")
	}
	c := p.char
	c.Zone = p.zone.def.ID
	back := p.run.returns[c.ID]
	w.Leave(p) // settles the attempt
	flush(w)
	w2 := restart(t, w)
	p2 := w2.Join(&fakeConn{}, c)
	if p2.run != nil || p2.zone.def.ID != back.zone {
		t.Fatalf("a settled attempt sends its owner back: %s", p2.zone.def.ID)
	}
}

func TestWorldEventSurvivesARestart(t *testing.T) {
	w, clock, a, b, _ := startEvent(t)
	w.deps.State = &fakeState{rows: map[stateKey][]byte{}}
	w.mu.Lock()
	rollEvent(w, func(e *worldEvent) bool { return e.goal > 2 })
	e := w.wev
	w.wevAt = e.id + wevEveryMs
	z := w.zones[e.zone]
	z.hurtMonster(z.monsters[e.mobs[0]], a, 1<<30, w.nowMs())
	z.hurtMonster(z.monsters[e.mobs[1]], b, z.monsters[e.mobs[1]].hp/2, w.nowMs())
	if e.done != 1 {
		t.Fatalf("one down: %d", e.done)
	}
	want := *e
	w.mu.Unlock()
	flush(w)
	clock.Add(time.Minute)

	w2 := restart(t, w)
	e2 := w2.wev
	if e2 == nil || e2.state != "active" || e2.kind != want.kind || e2.zone != want.zone || e2.goal != want.goal || e2.done != 1 ||
		e2.end != want.end || e2.exp != want.exp || e2.dmg[a.char.ID] != want.dmg[a.char.ID] || e2.dmg[b.char.ID] != want.dmg[b.char.ID] {
		t.Fatalf("event restored: %+v", e2)
	}
	if len(e2.mobs) != want.goal-1 || w2.wevAt != want.id+wevEveryMs {
		t.Fatalf("remaining mobs %d, next at %d", len(e2.mobs), w2.wevAt)
	}
	z2 := w2.zones[e2.zone]
	for _, id := range e2.mobs {
		if m := z2.monsters[id]; m == nil || !m.alive() || !m.event {
			t.Fatalf("mob %d back alive", id)
		}
	}
}

func TestExpiredWorldEventEndsLostAndKeepsTheSchedule(t *testing.T) {
	w, clock, _, _, _ := startEvent(t)
	w.deps.State = &fakeState{rows: map[stateKey][]byte{}}
	at := w.wevAt
	flush(w)
	clock.Add((wevLastMs + 1000) * time.Millisecond)
	w2 := restart(t, w)
	if w2.wev != nil {
		t.Fatalf("a lost event is cleared: %+v", w2.wev)
	}
	if w2.wevAt != at {
		t.Fatalf("the schedule survives: %d vs %d", w2.wevAt, at)
	}
}
