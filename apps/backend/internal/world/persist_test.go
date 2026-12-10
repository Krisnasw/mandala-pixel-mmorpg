package world

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
)

// fakeState is the saved parties and runs in memory.
type fakeState struct {
	mu   sync.Mutex
	rows map[stateKey][]byte
}

func (f *fakeState) LoadState(_ context.Context, kind string) ([]entities.StateRow, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []entities.StateRow{}
	for k, v := range f.rows {
		if k.kind == kind {
			out = append(out, entities.StateRow{ID: k.id, Data: v})
		}
	}
	return out, nil
}

func (f *fakeState) SaveState(_ context.Context, kind string, id int64, data []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rows[stateKey{kind, id}] = data
	return nil
}

func (f *fakeState) DeleteState(_ context.Context, kind string, id int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.rows, stateKey{kind, id})
	return nil
}

func (f *fakeState) count(kind string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for k := range f.rows {
		if k.kind == kind {
			n++
		}
	}
	return n
}

// flush is what a shutdown does: write every change and wait for the writes.
func flush(w *World) {
	w.mu.Lock()
	w.syncState(w.nowMs(), true)
	w.mu.Unlock()
	w.saves.Wait()
}

// restart is a second server on the same clock, data and saved state; nobody is online in it.
func restart(t *testing.T, w *World) *World {
	t.Helper()
	w2 := New(w.deps)
	if err := w2.LoadState(context.Background()); err != nil {
		t.Fatal(err)
	}
	return w2
}

// twoInAParty puts Tess (leader) and Bran in one party at the Ruins' gate, with saved state on.
func twoInAParty(t *testing.T) (*World, *testClock, *Player, *Player, Character, Character) {
	t.Helper()
	w, clock, c := dungeonWorld(t)
	w.deps.State = &fakeState{rows: map[stateKey][]byte{}}
	w.stateAt = -1 << 40
	c.Level = 10
	c2 := c
	c2.ID, c2.UUID, c2.Name = 2, "u-2", "Bran"
	a := atRuinsGate(t, w, &fakeConn{}, c)
	b := atRuinsGate(t, w, &fakeConn{}, c2)
	w.Handle(a, Input{T: "party", Op: "invite", ID: b.char.ID})
	w.Handle(b, Input{T: "party", Op: "accept"})
	w.Handle(a, Input{T: "party", Op: "loot", Mode: "roundrobin"})
	if a.party == 0 || a.party != b.party {
		t.Fatal("a party of two")
	}
	return w, clock, a, b, c, c2
}

func TestPartySurvivesARestart(t *testing.T) {
	w, _, a, b, c, c2 := twoInAParty(t)
	w.Leave(a)
	w.Leave(b)
	flush(w)

	w2 := restart(t, w)
	cb := &fakeConn{}
	b2 := w2.Join(cb, c2)
	pv, _ := cb.last("party")["party"].(map[string]any)
	if pv == nil || b2.party == 0 || pv["loot"] != "roundrobin" {
		t.Fatalf("Bran is back in the party: %v", cb.last("party"))
	}
	ms := pv["members"].([]any)
	if len(ms) != 2 || ms[0].(map[string]any)["name"] != "Tess" || ms[0].(map[string]any)["on"] != false {
		t.Fatalf("Tess is listed offline, by name: %v", ms)
	}
	if pv["leader"] != float64(b2.char.ID) {
		t.Fatal("the first member back leads while the leader is away")
	}
	ca := &fakeConn{}
	a2 := w2.Join(ca, c)
	if a2.party != b2.party || cb.last("party")["party"].(map[string]any)["members"].([]any)[0].(map[string]any)["on"] != true {
		t.Fatal("Tess rejoins and Bran sees her online")
	}
}

func TestPartyOfflineMembers(t *testing.T) {
	w, _, a, b, _, _ := twoInAParty(t)
	w.Leave(b)
	w.mu.Lock()
	near := w.partyNear(a, a.x, a.y, 1000)
	w.mu.Unlock()
	if len(near) != 1 || near[0] != a {
		t.Fatal("an offline member takes no share")
	}
	w.mu.Lock()
	got := w.looter(a, near)
	w.mu.Unlock()
	if got != a {
		t.Fatal("round robin with one online goes to the killer")
	}
	w.Handle(a, Input{T: "party", Op: "promote", ID: b.char.ID})
	if w.partyOf(a).leader != b.char.ID {
		t.Fatal("promoting an offline member is allowed")
	}
	// the party of Tess and offline Bran: Bran leads, so Tess cannot kick; hand it back, then kick
	w.partyOf(a).leader = a.char.ID
	w.Handle(a, Input{T: "party", Op: "kick", ID: b.char.ID})
	if a.party != 0 || len(w.parties) != 0 {
		t.Fatal("kicking the only other member ends the party")
	}
}

func TestPartyEndsAfterTheGrace(t *testing.T) {
	w, clock, a, b, _, _ := twoInAParty(t)
	w.Leave(a)
	w.Leave(b)
	flush(w)
	st := w.deps.State.(*fakeState)
	if st.count("party") != 1 {
		t.Fatal("saved")
	}
	clock.Add((partyGraceMs - 1000) * time.Millisecond)
	w.mu.Lock()
	w.tick(w.nowMs())
	w.mu.Unlock()
	if len(w.parties) != 1 {
		t.Fatal("still inside the grace")
	}
	clock.Add(2000 * time.Millisecond)
	w.mu.Lock()
	w.tick(w.nowMs())
	w.mu.Unlock()
	w.saves.Wait()
	if len(w.parties) != 0 || st.count("party") != 0 {
		t.Fatal("disbanded and deleted")
	}
	// and at load: a party left past the grace is not brought back
	w, clock, a, _, _, _ = twoInAParty(t)
	w.Leave(a)
	flush(w)
	clock.Add((partyGraceMs + 1000) * time.Millisecond)
	w2 := restart(t, w)
	if len(w2.parties) != 1 {
		t.Fatal("a party saved with someone online starts its grace at load")
	}
}

// inRun puts Tess into a solo Ruins run and clears its first hall.
func inRun(t *testing.T) (*World, *testClock, Character, *Player) {
	t.Helper()
	w, clock, c := dungeonWorld(t)
	w.deps.State = &fakeState{rows: map[stateKey][]byte{}}
	c.Level = 10
	p := atRuinsGate(t, w, &fakeConn{}, c)
	w.Handle(p, Input{T: "dng", Op: "enter", Key: "ruins"})
	if p.run == nil {
		t.Fatal("in the run")
	}
	w.mu.Lock()
	clearStage(w, p)
	w.mu.Unlock()
	if p.run.stage != 1 {
		t.Fatalf("second hall: %d", p.run.stage)
	}
	c.Zone = p.zone.def.ID
	return w, clock, c, p
}

func TestRunSurvivesARestart(t *testing.T) {
	w, _, c, p := inRun(t)
	id, host := p.run.id, p.run.returns[c.ID]
	w.Leave(p)
	flush(w)

	w2 := restart(t, w)
	conn := &fakeConn{}
	p2 := w2.Join(conn, c)
	r := p2.run
	if r == nil || r.id != id || r.stage != 1 || p2.zone != r.z || r.left() == 0 {
		t.Fatalf("back inside the second hall with its monsters: %+v", r)
	}
	if r.returns[c.ID] != host || w2.runs[id] != r {
		t.Fatal("the return point is kept")
	}
	if conn.last("dng")["run"].(map[string]any)["stage"] != 1.0 {
		t.Fatalf("the tracker says so: %v", conn.last("dng"))
	}
	w2.mu.Lock()
	if r.z.blocker().Blocked(p2.x, p2.y) {
		t.Fatal("placed on a walkable tile")
	}
	w2.mu.Unlock()
}

func TestExpiredRunSendsMembersToTheirReturnPoint(t *testing.T) {
	w, clock, c, p := inRun(t)
	back := p.run.returns[c.ID]
	w.Leave(p)
	flush(w)
	clock.Add((runResumeMs + stateSeenStep + 1000) * time.Millisecond)

	w2 := restart(t, w)
	p2 := w2.Join(&fakeConn{}, c)
	if p2.run != nil || p2.zone.def.ID != back.zone || p2.x != back.x || p2.y != back.y {
		t.Fatalf("run closed while down: %s", p2.zone.def.ID)
	}
	flush(w2)
	if w2.deps.State.(*fakeState).count("run") != 0 {
		t.Fatal("the closed run is gone once its last member is back")
	}
}

func TestClosedRunKeepsReturnPointsOfAbsentMembers(t *testing.T) {
	w, clock, c, p := inRun(t)
	back := p.run.returns[c.ID]
	w.Leave(p)
	w.mu.Lock()
	w.tickDungeons(w.nowMs()) // notices it is empty
	w.mu.Unlock()
	clock.Add(time.Duration(w.deps.Data.Dungeons.EmptyMs+1) * time.Millisecond)
	w.mu.Lock()
	w.tickDungeons(w.nowMs())
	w.mu.Unlock()
	if len(w.runs) != 0 {
		t.Fatal("the empty run closes")
	}
	p2 := w.Join(&fakeConn{}, c)
	if p2.run != nil || p2.zone.def.ID != back.zone || p2.x != back.x {
		t.Fatalf("the member comes back where they entered from: %s", p2.zone.def.ID)
	}
}

func TestShutdownFlushesPartiesAndRuns(t *testing.T) {
	w, _, a, b, _, _ := twoInAParty(t)
	w.Handle(a, Input{T: "dng", Op: "enter", Key: "ruins"})
	w.Handle(b, Input{T: "dng", Op: "ready", Yes: true})
	if a.run == nil {
		t.Fatal("the party's run is open")
	}
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { w.Run(ctx); close(done) }()
	stop()
	<-done
	st := w.deps.State.(*fakeState)
	if st.count("party") != 1 {
		t.Fatalf("the party is written on shutdown: %d", st.count("party"))
	}
	if st.count("run") != 1 {
		t.Fatalf("the run is written on shutdown: %d", st.count("run"))
	}
}

func TestSavedRunsSkipRaidsAndRifts(t *testing.T) {
	r := &dungeonRun{raid: &raidState{}}
	if r.persistable() {
		t.Fatal("raids are not saved")
	}
	if !(&dungeonRun{}).persistable() {
		t.Fatal("plain runs are")
	}
}
