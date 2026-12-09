package world

import (
	"testing"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/combat"
)

func duelists(t *testing.T) (*World, *testClock, *Player, *Player, *fakeConn, *fakeConn) {
	t.Helper()
	w, clock, c := dungeonWorld(t)
	ca, cb := &fakeConn{}, &fakeConn{}
	a := w.Join(ca, c)
	c2 := c
	c2.ID, c2.UUID, c2.Name = 2, "u-2", "Bran"
	b := w.Join(cb, c2)
	w.mu.Lock()
	b.x, b.y = a.x+50, a.y
	w.mu.Unlock()
	return w, clock, a, b, ca, cb
}

func TestDuel(t *testing.T) {
	w, clock, a, b, ca, cb := duelists(t)
	w.Handle(a, Input{T: "pvp", Op: "duel", ID: b.char.ID})
	if inv := cb.last("dinv"); inv["id"] != float64(a.char.ID) {
		t.Fatalf("Bran is challenged: %v", inv)
	}
	w.Handle(a, Input{T: "pvp", Op: "duel", ID: b.char.ID})
	if ca.last("no")["why"] != errDuelWait.Error() {
		t.Fatal("one challenge at a time")
	}
	w.Handle(b, Input{T: "pvp", Op: "accept"})
	if d := ca.last("duel"); d["with"] != "Bran" || d["starts"] == nil {
		t.Fatalf("the duel starts: %v", d)
	}

	w.mu.Lock()
	defer w.mu.Unlock()
	now := w.nowMs()
	if w.pvpBlock(a, b, now) == "" {
		t.Fatal("no blows during the countdown (and the start zone is safe)")
	}
	clock.Add(duelCountdown * time.Millisecond)
	now = w.nowMs()
	if why := w.pvpBlock(a, b, now); why != "" {
		t.Fatalf("a duel goes anywhere: %s", why)
	}
	deaths := b.pvp.Deaths
	w.hitPlayer(a, b, combat.Hit{Amount: int(b.hp) * 10}, now)
	if !b.alive() || b.hp != 1 || b.pvp.Deaths != deaths || a.duel != nil || b.duel != nil {
		t.Fatalf("the lethal blow ends the duel at 1 HP: hp %.0f", b.hp)
	}
	if a.hostile() || a.tagUntil > now {
		t.Fatal("no hostility from a duel")
	}
	if r, _ := cb.last("duel")["result"].(string); r == "" {
		t.Fatal("both hear the result")
	}
	if w.pvpBlock(a, b, now) == "" {
		t.Fatal("over: the zone rules apply again")
	}
}

func TestDuelEnds(t *testing.T) {
	w, clock, a, b, _, cb := duelists(t)
	start := func() {
		clock.Add(duelGapMs * time.Millisecond)
		w.Handle(a, Input{T: "pvp", Op: "duel", ID: b.char.ID})
		w.Handle(b, Input{T: "pvp", Op: "accept"})
	}
	start()
	w.mu.Lock()
	b.x = a.x + duelLeash + 1
	w.tickDuels(w.nowMs())
	if a.duel != nil {
		t.Fatal("too far apart")
	}
	b.x = a.x + 50
	w.mu.Unlock()

	start()
	w.mu.Lock()
	clock.Add((duelCountdown + duelMaxMs) * time.Millisecond)
	w.tickDuels(w.nowMs())
	if a.duel != nil {
		t.Fatal("time runs out")
	}
	w.mu.Unlock()

	start()
	w.Handle(a, Input{T: "pvp", Op: "forfeit"})
	if a.duel != nil || b.duel != nil {
		t.Fatal("forfeit")
	}
	start()
	w.Leave(a)
	if b.duel != nil || cb.last("duel")["result"] == nil {
		t.Fatal("leaving loses")
	}
}
