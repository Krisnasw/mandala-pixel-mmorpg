package world

import (
	"math"
	"testing"
	"time"
)

// startEvent joins two players and runs the clock to the first event.
func startEvent(t *testing.T) (*World, *testClock, *Player, *Player, *fakeConn) {
	t.Helper()
	w, clock, c := dungeonWorld(t)
	ca := &fakeConn{}
	a := w.Join(ca, c)
	c2 := c
	c2.ID, c2.UUID, c2.Name = 2, "u-2", "Bran"
	b := w.Join(&fakeConn{}, c2)
	w.mu.Lock()
	w.tick(w.nowMs()) // arms the schedule
	if w.wev != nil {
		t.Fatal("no event before its time")
	}
	w.mu.Unlock()
	clock.Add(wevEveryMs * time.Millisecond)
	w.mu.Lock()
	w.tick(w.nowMs())
	w.mu.Unlock()
	return w, clock, a, b, ca
}

// rollEvent restarts the event until want accepts it (the kind is random); the lock is held.
func rollEvent(w *World, want func(*worldEvent) bool) {
	for range 50 {
		if want(w.wev) {
			return
		}
		w.endWorldEvent(false, w.nowMs())
		w.wev = nil
		w.startWorldEvent(w.nowMs())
	}
	panic("no such event rolled")
}

func TestWorldEventStartsOnSchedule(t *testing.T) {
	w, clock, _, _, ca := startEvent(t)
	w.mu.Lock()
	defer w.mu.Unlock()
	e := w.wev
	if e == nil || e.state != "active" || e.goal == 0 || len(e.mobs) != e.goal {
		t.Fatalf("event: %+v", e)
	}
	if d := w.deps.Data.Zones[e.zone]; d.Kind != "field" || d.Depth != nil {
		t.Fatalf("an open-world zone: %s", e.zone)
	}
	ev := ca.last("wevent")["ev"].(map[string]any)
	if ev["state"] != "active" || ev["kind"] != e.kind || ev["zone"] != e.zone || len(ev["mobs"].([]any)) != e.goal {
		t.Fatalf("broadcast: %v", ev)
	}
	// a late joiner gets the running event
	late := &fakeConn{}
	c := Character{ID: 3, UUID: "u-3", Name: "Cy", Job: "knight", Stage: 1, Level: 1}
	w.mu.Unlock()
	w.Join(late, c)
	w.mu.Lock()
	if late.last("wevent") == nil {
		t.Fatal("Join sends the running event")
	}
	// no second event while one runs, and the next one is a full interval away
	clock.Add(time.Minute)
	w.tick(w.nowMs())
	if w.wev != e || w.wevAt < e.id+wevEveryMs {
		t.Fatal("one at a time")
	}
}

func TestWorldEventWonSharesRewards(t *testing.T) {
	w, _, a, b, ca := startEvent(t)
	seedMission(w, a, "event")
	read := seedMission(w, a, "event")
	w.mu.Lock()
	defer w.mu.Unlock()
	rollEvent(w, func(e *worldEvent) bool { return e.goal > 1 })
	e := w.wev
	z := w.zones[e.zone]
	now := w.nowMs()
	hit := func(p *Player, id int64, dmg int) {
		if m := z.monsters[id]; m != nil {
			z.hurtMonster(m, p, min(dmg, m.hp), now)
		}
	}
	first := e.mobs[0]
	hit(a, first, 1<<30)
	if e.done != 1 || ca.last("wevent")["ev"].(map[string]any)["progress"] != float64(1) {
		t.Fatalf("a kill advances progress: %d", e.done)
	}
	// b wounds the next mob, a finishes it: b has a share, a has the rest
	m2 := z.monsters[e.mobs[1]]
	hit(b, m2.id, m2.hp/4)
	hit(a, m2.id, 1<<30)
	g0a, g0b, x0b := a.char.Gold, b.char.Gold, b.char.Exp
	for _, id := range e.mobs[2:] {
		hit(a, id, 1<<30)
	}
	if e.state != "won" || e.done != e.goal {
		t.Fatalf("won: %s %d/%d", e.state, e.done, e.goal)
	}
	if a.char.Gold <= g0a || b.char.Gold <= g0b || b.char.Exp == x0b || a.char.Gold-g0a <= b.char.Gold-g0b {
		t.Fatalf("shares by contribution: a %d b %d", a.char.Gold-g0a, b.char.Gold-g0b)
	}
	if read() != 1 {
		t.Fatalf("the event mission counts: %d", read())
	}
	if ev := ca.last("wevent")["ev"].(map[string]any); ev["state"] != "won" {
		t.Fatalf("final state sent: %v", ev)
	}
}

func TestWorldEventLostRemovesMobsThenClears(t *testing.T) {
	w, clock, a, _, ca := startEvent(t)
	w.mu.Lock()
	e := w.wev
	z := w.zones[e.zone]
	if e.goal > 1 { // the goblin alone would win it
		z.hurtMonster(z.monsters[e.mobs[0]], a, 1<<30, w.nowMs())
	}
	w.mu.Unlock()
	g := a.char.Gold
	clock.Add(wevLastMs * time.Millisecond)
	w.mu.Lock()
	defer w.mu.Unlock()
	w.tick(w.nowMs())
	if e.state != "lost" || ca.last("wevent")["ev"].(map[string]any)["state"] != "lost" {
		t.Fatalf("lost at the end: %s", e.state)
	}
	for _, id := range e.mobs[1:] {
		if z.monsters[id] != nil {
			t.Fatal("the rest vanish")
		}
	}
	if a.char.Gold != g {
		t.Fatal("a lost event pays nothing")
	}
	clock.Add(wevClearMs * time.Millisecond)
	w.tick(w.nowMs())
	if w.wev != nil || ca.last("wevent")["ev"] != nil {
		t.Fatal("the result is cleared after a while")
	}
}

func TestWorldEventSwitchOff(t *testing.T) {
	w, clock, c := dungeonWorld(t)
	w.Join(&fakeConn{}, c)
	w.SetWorldEvents(false)
	w.mu.Lock()
	defer w.mu.Unlock()
	w.tick(w.nowMs())
	clock.Add(2 * wevEveryMs * time.Millisecond)
	w.tick(w.nowMs())
	if w.wev != nil {
		t.Fatal("the switch stops new events")
	}
	w.wevOff = false
	w.tick(w.nowMs()) // arms the schedule
	clock.Add(wevEveryMs * time.Millisecond)
	w.tick(w.nowMs())
	if w.wev == nil {
		t.Fatal("on again: it starts")
	}
}

func TestTreasureGoblinRunsFromPlayers(t *testing.T) {
	w, _, a, _, _ := startEvent(t)
	w.mu.Lock()
	defer w.mu.Unlock()
	rollEvent(w, func(e *worldEvent) bool { return e.kind == "goblin" })
	z := w.zones[w.wev.zone]
	g := z.monsters[w.wev.mobs[0]]
	if w.wev.goal != 1 || !g.def.Flee {
		t.Fatal("one goblin that flees")
	}
	if a.zone != z {
		w.transfer(a, z.def.ID, g.x, g.y)
	}
	a.x, a.y = g.x-60, g.y
	d0 := math.Hypot(g.x-a.x, g.y-a.y)
	for range 10 {
		z.tickMonster(g, w.nowMs(), 0.05)
	}
	if math.Hypot(g.x-a.x, g.y-a.y) <= d0 {
		t.Fatalf("the goblin keeps its distance: %v -> %v", d0, math.Hypot(g.x-a.x, g.y-a.y))
	}
}
