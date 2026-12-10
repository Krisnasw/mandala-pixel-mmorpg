package world

import (
	"testing"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/gamedata"
)

// atRuinsGate puts a level-10 player beside the Ancient Ruins' entrance.
func atRuinsGate(t *testing.T, w *World, conn *fakeConn, c Character) *Player {
	t.Helper()
	c.Level = 10
	p := w.Join(conn, c)
	host, g, ok := w.deps.Data.GateOf("ruins")
	if !ok {
		t.Fatal("the ruins have a gate")
	}
	w.mu.Lock()
	w.transfer(p, host, gamedata.TileCenter(g.TX), gamedata.TileCenter(g.TY+1))
	w.mu.Unlock()
	return p
}

func dungeonWorld(t *testing.T) (*World, *testClock, Character) {
	t.Helper()
	w, _, c := setup(t)
	clock := &testClock{now: time.UnixMilli(1_000_000)}
	w.deps.Now = clock.Now
	return w, clock, c
}

// clearStage kills every living monster of the run's current stage.
func clearStage(w *World, p *Player) {
	r := p.run
	stage := r.stage + 1
	var targets []*monster // picked first: the last kill spawns the next stage into the map being ranged over
	for _, m := range r.z.monsters {
		if m.stage == stage && m.alive() {
			targets = append(targets, m)
		}
	}
	for _, m := range targets {
		r.z.hurtMonster(m, p, m.hp, w.nowMs())
	}
}

func TestDungeonSoloRun(t *testing.T) {
	w, clock, c := dungeonWorld(t)
	conn := &fakeConn{}
	p := w.Join(conn, func() Character { c.Level = 10; return c }())
	w.Handle(p, Input{T: "dng", Op: "enter", Key: "ruins"})
	if conn.last("no")["why"] != errNotAtGate.Error() {
		t.Fatal("only from the entrance")
	}
	w.Leave(p)
	conn = &fakeConn{}
	p = atRuinsGate(t, w, conn, c)
	before := returnPoint{p.zone.def.ID, p.x, p.y}
	w.Handle(p, Input{T: "dng", Op: "enter", Key: "ruins", Diff: "hard"})

	w.mu.Lock()
	defer w.mu.Unlock()
	r := p.run
	if r == nil || p.zone != r.z || p.zone.def.ID != "d_ruins" || r.diff != "hard" {
		t.Fatalf("in a private copy of the ruins: %v", conn.last("no"))
	}
	if want := 6 + 3; r.left() != want {
		t.Fatalf("the first hall's monsters: %d, want %d", r.left(), want)
	}
	bat := w.deps.Data.Monsters["ruin_bat"]
	for _, m := range r.z.monsters {
		if m.def.ID == "ruin_bat" && m.def.HP != int(float64(bat.HP)*1.1*gamedata.PartyHPScale(1)+0.5) {
			t.Fatalf("hard and solo scale health: %d", m.def.HP)
		}
	}
	seal := r.m.Seal
	sx, sy := gamedata.TileCenter(seal.X0), gamedata.TileCenter(seal.Y0)
	if !p.zone.blocker().Blocked(sx, sy) {
		t.Fatal("the boss room is sealed")
	}
	if run := conn.last("dng")["run"].(map[string]any); run["locked"] != true || run["stages"] != 4.0 {
		t.Fatalf("the tracker: %v", run)
	}

	for range r.last() {
		clearStage(w, p)
	}
	if r.stage != r.last() || r.final || p.zone.blocker().Blocked(sx, sy) {
		t.Fatalf("the halls are clear and the boss room opens: stage %d", r.stage)
	}
	room := r.m.Rooms[w.deps.Data.Dungeons.BossRoom]
	p.x, p.y = gamedata.TileCenter(room.CX), gamedata.TileCenter(room.CY)
	w.tickDungeons(w.nowMs())
	if !r.final || r.left() != 1 || !p.zone.blocker().Blocked(sx, sy) {
		t.Fatal("stepping in starts the boss and seals the room behind")
	}
	items := len(p.bag.Inv)
	clearStage(w, p)
	if r.state != "cleared" || len(p.bag.Inv) <= items {
		t.Fatalf("cleared, and the boss dropped something: %s", r.state)
	}

	clock.Add(time.Duration(w.deps.Data.Dungeons.CloseMs) * time.Millisecond)
	w.tickDungeons(w.nowMs())
	if p.run != nil || p.zone.def.ID != before.zone || p.x != before.x || len(w.runs) != 0 {
		t.Fatalf("the run closes and returns the player: %s", p.zone.def.ID)
	}
	if _, ok := w.zones[r.key]; ok {
		t.Fatal("its zone is gone")
	}
}

func TestDungeonPartyReadyAndReconnect(t *testing.T) {
	w, _, c := dungeonWorld(t)
	ca, cb := &fakeConn{}, &fakeConn{}
	a := atRuinsGate(t, w, ca, c)
	c2 := c
	c2.ID, c2.UUID, c2.Name = 2, "u-2", "Bran"
	b := atRuinsGate(t, w, cb, c2)
	w.Handle(a, Input{T: "party", Op: "invite", ID: b.char.ID})
	w.Handle(b, Input{T: "party", Op: "accept"})

	w.Handle(b, Input{T: "dng", Op: "enter", Key: "ruins"})
	if cb.last("no")["why"] != errNotDungeonLdr.Error() {
		t.Fatal("the leader opens it")
	}
	w.Handle(a, Input{T: "dng", Op: "enter", Key: "ruins"})
	if cb.last("dready")["id"] != "ruins" || a.run != nil {
		t.Fatal("everyone at the entrance is asked first")
	}
	w.Handle(b, Input{T: "dng", Op: "ready", Yes: true})
	if a.run == nil || a.run != b.run || a.zone != b.zone || a.run.size != 2 {
		t.Fatal("both go in together")
	}

	w.Leave(b)
	w.mu.Lock()
	z, x, y := w.entryPoint(Character{Zone: "d_ruins", X: 400, Y: 400, HasPos: true, Level: 10})
	w.mu.Unlock()
	host, g, _ := w.deps.Data.GateOf("ruins")
	if z.def.ID != host || x != gamedata.TileCenter(g.TX) || y != gamedata.TileCenter(g.TY+1) {
		t.Fatalf("logging back in from a run starts at its gate: %s", z.def.ID)
	}

	w.Handle(a, Input{T: "dng", Op: "leave"})
	if a.run != nil || a.zone.def.ID != host {
		t.Fatal("leave goes back out")
	}
}

// A dungeon boss fights: it chases and swings through its phase pattern without crashing the tick.
func TestDungeonBossFights(t *testing.T) {
	w, clock, c := dungeonWorld(t)
	conn := &fakeConn{}
	p := atRuinsGate(t, w, conn, c)
	w.Handle(p, Input{T: "dng", Op: "enter", Key: "ruins"})
	w.mu.Lock()
	defer w.mu.Unlock()
	r := p.run
	for range r.last() {
		clearStage(w, p)
	}
	room := r.m.Rooms[w.deps.Data.Dungeons.BossRoom]
	p.x, p.y = gamedata.TileCenter(room.CX), gamedata.TileCenter(room.CY)
	p.hp = 1e9
	w.tickDungeons(w.nowMs())
	var boss *monster
	for _, m := range r.z.monsters {
		if m.alive() {
			boss = m
		}
	}
	boss.x, boss.y = p.x+20, p.y
	boss.hp = boss.def.HP / 4 // a later phase
	boss.state, boss.target = chase, p.char.ID
	for range 200 {
		clock.Add(50 * time.Millisecond)
		r.z.tick(w.nowMs())
	}
	if boss.swings == 0 {
		t.Fatal("the boss attacked")
	}
}
