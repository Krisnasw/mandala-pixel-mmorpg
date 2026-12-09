package world

import (
	"testing"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/combat"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/pvp"
)

// fighters joins n characters at the Arena Master of Eldoria.
func fighters(t *testing.T, n int) (*World, *testClock, []*Player, []*fakeConn) {
	t.Helper()
	w, clock, c := dungeonWorld(t)
	var ps []*Player
	var cs []*fakeConn
	for i := 0; i < n; i++ {
		ch := c
		ch.ID, ch.UUID, ch.Name = int64(i+1), "u", string(rune('A'+i))
		conn := &fakeConn{}
		p := w.Join(conn, ch)
		o := w.deps.Data.ObjectByID(StartZone, arenaMaster)
		w.mu.Lock()
		p.x, p.y = o.X, o.Y
		w.mu.Unlock()
		ps, cs = append(ps, p), append(cs, conn)
	}
	return w, clock, ps, cs
}

func (w *World) tickAt(now int64) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.tickMatches(now)
}

func kill(w *World, a, b *Player) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.hitPlayer(a, b, combat.Hit{Amount: int(b.hp) * 10}, w.nowMs())
}

func TestArenaFreeForAll(t *testing.T) {
	w, clock, ps, cs := fighters(t, 2)
	a, b := ps[0], ps[1]
	w.Handle(a, Input{T: "pvp", Op: "leave"})
	if cs[0].last("no")["why"] != errNotArena.Error() {
		t.Fatal("leave outside the arena is refused")
	}
	w.mu.Lock()
	a.x += 1000
	w.mu.Unlock()
	w.Handle(a, Input{T: "pvp", Op: "arena"})
	if cs[0].last("no")["why"] != errNotThere.Error() {
		t.Fatal("only at the Arena Master")
	}
	w.mu.Lock()
	a.x -= 1000
	w.mu.Unlock()
	w.Handle(a, Input{T: "pvp", Op: "arena"})
	w.Handle(b, Input{T: "pvp", Op: "arena"})
	if wel := cs[0].last("welcome"); wel["zone"] != arenaZone || wel["arena"] != true {
		t.Fatalf("welcome into the arena: %v", wel)
	}
	w.mu.Lock()
	now := w.nowMs()
	if why := w.pvpBlock(a, b, now); why != "" {
		t.Fatalf("everyone fights everyone: %s", why)
	}
	a.party, b.party = 5, 5
	if w.pvpBlock(a, b, now) == "" {
		t.Fatal("a party is one team")
	}
	a.party, b.party = 0, 0
	w.mu.Unlock()

	rating, gold := a.pvp.Rating, a.char.Gold
	kill(w, a, b)
	w.mu.Lock()
	if a.pvp.ArenaKills != 1 || a.pvp.Honor != arenaHonor || a.char.Gold != gold+arenaGold || a.pvp.Rating <= rating || a.pvp.Kills != 0 {
		t.Fatalf("kill credit: %+v gold %d", a.pvp, a.char.Gold)
	}
	if b.alive() || b.pvp.Deaths != 0 || b.pvp.Honor != 0 || a.hostile() {
		t.Fatal("no cost for the fallen, no hostility")
	}
	w.mu.Unlock()
	w.Handle(b, Input{T: "respawn"})
	w.mu.Lock()
	if b.alive() {
		t.Fatal("the arena delays the return")
	}
	w.mu.Unlock()
	clock.Add(arenaDownMs * time.Millisecond)
	w.mu.Lock()
	b.zone.tickPlayer(b, w.nowMs(), 0.05)
	if !b.alive() || w.pvpBlock(a, b, w.nowMs()) == "" {
		t.Fatal("back, and shielded a moment")
	}
	clock.Add(arenaShieldMs * time.Millisecond)
	if why := w.pvpBlock(a, b, w.nowMs()); why != "" {
		t.Fatalf("the shield wears off: %s", why)
	}
	w.mu.Unlock()

	kill(w, a, b) // the same victim again: counted, but no honour for ten minutes
	w.mu.Lock()
	if a.pvp.ArenaKills != 2 || a.pvp.Honor != arenaHonor {
		t.Fatalf("repeat kill: %+v", a.pvp)
	}
	w.mu.Unlock()

	w.Handle(a, Input{T: "pvp", Op: "leave"})
	if a.arena || a.zone.def.ID != StartZone || cs[0].last("welcome")["arena"] != false {
		t.Fatal("leaving returns to Eldoria")
	}
	if me := func() map[string]any {
		w.Handle(a, Input{T: "pvp", Op: "rank"})
		return cs[0].last("pvprank")["me"].(map[string]any)
	}(); me["arena_kills"] != float64(2) {
		t.Fatalf("rank me: %v", me)
	}
}

// accept answers a found match for everyone and ticks it into being.
func accept(w *World, ps ...*Player) {
	for _, p := range ps {
		w.Handle(p, Input{T: "pvp", Op: "maccept"})
	}
}

func TestQueueAcceptShrineClash(t *testing.T) {
	w, clock, ps, cs := fighters(t, 2)
	a, b := ps[0], ps[1]
	w.Handle(a, Input{T: "pvp", Op: "queue", Mode: "nope"})
	w.Handle(a, Input{T: "pvp", Op: "queue", Mode: pvp.BG})
	w.Handle(b, Input{T: "pvp", Op: "queue", Mode: pvp.BG})
	if mq := cs[0].last("mq"); mq["mode"] != pvp.BG || mq["n"] != float64(2) {
		t.Fatalf("mq: %v", mq)
	}
	w.Handle(a, Input{T: "pvp", Op: "queue", Mode: pvp.BG})
	if cs[0].last("no")["why"] != errInLine.Error() {
		t.Fatal("one line at a time")
	}
	w.tickAt(w.nowMs())
	if cs[0].last("mfound")["mode"] == pvp.BG {
		t.Fatal("a battleground waits to fill before starting small")
	}
	clock.Add(pvp.BGFillWaitMs * time.Millisecond)
	w.tickAt(w.nowMs())
	if f := cs[0].last("mfound"); f["mode"] != pvp.BG || f["ok"] != false || f["ms"] != float64(pvp.ReadyMs) {
		t.Fatalf("found: %v", f)
	}
	accept(w, a)
	if cs[0].last("mfound")["ok"] != true || a.match != nil {
		t.Fatal("waits for the other")
	}
	accept(w, b)
	w.mu.Lock()
	m := a.match
	if m == nil || b.match != m || a.side == b.side || !a.arena || a.zone != m.z || a.zone.def.ID != arenaZone {
		w.mu.Unlock()
		t.Fatal("both in one private copy of the arena, on opposite teams")
	}
	if a.zone == w.zones[arenaZone] {
		t.Fatal("not the shared arena")
	}
	now := w.nowMs()
	if w.pvpBlock(a, b, now) == "" {
		t.Fatal("no blows during the countdown")
	}
	w.mu.Unlock()
	v := cs[0].last("match")["v"].(map[string]any)
	if v["mode"] != pvp.BG || v["starts"] != float64(pvp.BGCountdownMs) || v["shrine"] != float64(-1) {
		t.Fatalf("match view: %v", v)
	}

	clock.Add(pvp.BGCountdownMs * time.Millisecond)
	w.mu.Lock()
	if why := w.pvpBlock(a, b, w.nowMs()); why != "" {
		t.Fatalf("fight: %s", why)
	}
	w.mu.Unlock()
	// a stands on the shrine alone: it is theirs and scores every hold interval
	w.mu.Lock()
	c := m.z.def.Spawn
	a.x, a.y = float64(c.TX*32+16), float64(c.TY*32+16)
	w.mu.Unlock()
	w.tickAt(w.nowMs())
	w.mu.Lock()
	if m.shrine != a.side {
		t.Fatalf("shrine holder %d, want %d", m.shrine, a.side)
	}
	w.mu.Unlock()
	clock.Add(pvp.BGHoldEveryMs * time.Millisecond)
	w.tickAt(w.nowMs())
	w.mu.Lock()
	if m.score[a.side] != holdPoints {
		t.Fatalf("hold score %d", m.score[a.side])
	}
	w.mu.Unlock()

	// kills score 2 each; the team to 40 wins
	honor, gold := a.pvp.Honor, a.char.Gold
	for i := 0; m.score[a.side] < pvp.BGTarget; i++ {
		kill(w, a, b)
		w.mu.Lock()
		if m.over {
			w.mu.Unlock()
			break
		}
		if b.alive() || b.deadUntil != w.nowMs()+pvp.BGRespawnMs {
			t.Fatal("a fallen fighter returns after the respawn delay")
		}
		clock.Add(pvp.BGRespawnMs * time.Millisecond)
		b.zone.tickPlayer(b, w.nowMs(), 0.05)
		x, _ := m.spawn(b)
		if !b.alive() || b.x != x {
			t.Fatal("back at its base")
		}
		clock.Add(arenaShieldMs * time.Millisecond)
		w.mu.Unlock()
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if !m.over || m.winner != a.side || m.kills[a.side][0] == 0 || m.deaths[b.side][0] == 0 {
		t.Fatalf("a wins: %+v", m)
	}
	if a.pvp.BgWon != 1 || a.pvp.Honor != honor+pvp.BGWinHonor || a.char.Gold != gold+pvp.BGWinGold || b.pvp.BgLost != 1 || b.pvp.Honor != pvp.BGLoseHonor {
		t.Fatalf("rewards: %+v / %+v", a.pvp, b.pvp)
	}
	if r := cs[0].last("match")["v"].(map[string]any)["result"]; r != "won" {
		t.Fatalf("result for a: %v", r)
	}
	if r := cs[1].last("match")["v"].(map[string]any)["result"]; r != "lost" {
		t.Fatalf("result for b: %v", r)
	}
	clock.Add(pvp.MatchEndMs * time.Millisecond)
	w.tickMatch(m, w.nowMs())
	if a.match != nil || a.arena || a.zone.def.ID != StartZone || len(w.matches) != 0 || w.zones[m.key] != nil {
		t.Fatal("everyone is sent back and the copy is gone")
	}
	if cs[0].last("match")["v"] != nil {
		t.Fatal("the match bar clears")
	}
}

func TestRankedDuelMatch(t *testing.T) {
	w, clock, ps, _ := fighters(t, 2)
	a, b := ps[0], ps[1]
	w.Handle(a, Input{T: "pvp", Op: "queue", Mode: pvp.Ranked})
	w.Handle(b, Input{T: "pvp", Op: "queue", Mode: pvp.Ranked})
	w.tickAt(w.nowMs())
	accept(w, a, b)
	w.mu.Lock()
	m := a.match
	w.mu.Unlock()
	if m == nil {
		t.Fatal("rated duel starts")
	}
	clock.Add(pvp.RankedCountdownMs * time.Millisecond)
	kill(w, a, b)
	w.mu.Lock()
	defer w.mu.Unlock()
	if !m.over || m.winner != a.side {
		t.Fatal("one fall decides a rated duel")
	}
	if a.pvp.Rating != startRating+12 || b.pvp.Rating != startRating-12 || a.pvp.DuelsWon != 1 || b.pvp.DuelsLost != 1 ||
		a.pvp.Honor != pvp.RankedWinHonor || b.pvp.Honor != pvp.RankedLoseHonor {
		t.Fatalf("settled: %+v / %+v", a.pvp, b.pvp)
	}
	if b.alive() {
		t.Fatal("the fallen stays down until the end")
	}
	clock.Add(pvp.MatchEndMs * time.Millisecond)
	w.tickMatch(m, w.nowMs())
	if !b.alive() || b.zone.def.ID != StartZone {
		t.Fatal("revived and sent home")
	}
}

func TestRankedLeaveAndLogoff(t *testing.T) {
	w, clock, ps, cs := fighters(t, 2)
	a, b := ps[0], ps[1]
	w.Handle(a, Input{T: "pvp", Op: "queue", Mode: pvp.Ranked})
	w.Handle(b, Input{T: "pvp", Op: "queue", Mode: pvp.Ranked})
	w.tickAt(w.nowMs())
	accept(w, a, b)
	clock.Add(pvp.RankedCountdownMs * time.Millisecond)
	w.Leave(a) // logging off in a rated fight loses it
	w.mu.Lock()
	defer w.mu.Unlock()
	if b.pvp.DuelsWon != 1 || b.pvp.Rating <= startRating || b.match == nil || !b.match.over {
		t.Fatalf("b wins by walkover: %+v", b.pvp)
	}
	if a.pvp.DuelsLost != 1 || a.pvp.Rating >= startRating {
		t.Fatalf("a pays: %+v", a.pvp)
	}
	if v := cs[1].last("match")["v"].(map[string]any); v["result"] != "won" {
		t.Fatalf("b's result: %v", v)
	}
}

func TestMatchDeclineAndTimeout(t *testing.T) {
	w, clock, ps, cs := fighters(t, 3)
	a, b, c := ps[0], ps[1], ps[2]
	w.Handle(a, Input{T: "pvp", Op: "maccept"})
	if cs[0].last("no")["why"] != errNoMatchQ.Error() {
		t.Fatal("nothing to accept")
	}
	w.Handle(a, Input{T: "pvp", Op: "unqueue"})
	if cs[0].last("no")["why"] != errNotInLine.Error() {
		t.Fatal("not in line")
	}
	w.Handle(a, Input{T: "pvp", Op: "queue", Mode: pvp.Ranked})
	w.Handle(b, Input{T: "pvp", Op: "queue", Mode: pvp.Ranked})
	w.tickAt(w.nowMs())
	w.Handle(b, Input{T: "pvp", Op: "mdecline"})
	if f := cs[0].last("mfound"); f["mode"] != "" {
		t.Fatalf("the offer is withdrawn: %v", f)
	}
	w.mu.Lock()
	if w.queue[a.char.ID] == nil || w.queue[b.char.ID] != nil || w.proposed[a.char.ID] != nil {
		t.Fatal("a is back in line, b left it")
	}
	w.mu.Unlock()
	if cs[1].last("mq")["mode"] != "" {
		t.Fatal("b's line indicator clears")
	}

	w.Handle(c, Input{T: "pvp", Op: "queue", Mode: pvp.Ranked})
	w.tickAt(w.nowMs())
	accept(w, a) // c never answers
	clock.Add(pvp.ReadyMs * time.Millisecond)
	w.tickAt(w.nowMs())
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.queue[a.char.ID] == nil || w.queue[c.char.ID] != nil || len(w.matches) != 0 {
		t.Fatalf("timeout drops the silent: %v", w.queue)
	}
}

func TestPartyQueue(t *testing.T) {
	w, _, ps, cs := fighters(t, 3)
	a, b, c := ps[0], ps[1], ps[2]
	w.mu.Lock()
	w.partySeq++
	w.parties[w.partySeq] = &party{id: w.partySeq, leader: a.char.ID, members: []int64{a.char.ID, b.char.ID, c.char.ID}}
	a.party, b.party, c.party = w.partySeq, w.partySeq, w.partySeq
	w.mu.Unlock()
	w.Handle(a, Input{T: "pvp", Op: "queue", Mode: pvp.Ranked2})
	if cs[0].last("no")["why"] != errR2Party.Error() {
		t.Fatal("a party of three cannot join the 2v2 together")
	}
	w.Handle(a, Input{T: "pvp", Op: "queue", Mode: pvp.BG})
	w.mu.Lock()
	if len(w.queue) != 3 || w.queue[b.char.ID].group != a.party {
		t.Fatalf("the party lines up together: %v", w.queue)
	}
	w.mu.Unlock()
	w.Handle(b, Input{T: "pvp", Op: "unqueue"})
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.queue) != 0 {
		t.Fatal("leaving takes the party out")
	}
}
