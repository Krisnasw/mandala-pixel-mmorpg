package world

import (
	"context"
	"encoding/json"
	"math/rand/v2"
	"sync"
	"testing"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/data"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/gamedata"
)

type fakeConn struct {
	mu     sync.Mutex
	msgs   []map[string]any
	closed string
}

func (c *fakeConn) Send(b []byte) bool {
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	c.mu.Lock()
	c.msgs = append(c.msgs, m)
	c.mu.Unlock()
	return true
}
func (c *fakeConn) Close(reason string) { c.closed = reason }
func (c *fakeConn) last(t string) map[string]any {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i := len(c.msgs) - 1; i >= 0; i-- {
		if c.msgs[i]["t"] == t {
			return c.msgs[i]
		}
	}
	return nil
}

// fakeProgress records saves instead of hitting a database.
type fakeProgress struct {
	mu    sync.Mutex
	saves map[int64]entities.CharacterProgress
}

func (f *fakeProgress) SaveProgress(_ context.Context, id int64, p entities.CharacterProgress, _ time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.saves[id] = p
	return nil
}

type testLog struct{ t *testing.T }

func (l testLog) Printf(f string, a ...any) { l.t.Logf(f, a...) }

func setup(t *testing.T) (*World, *fakeProgress, Character) {
	t.Helper()
	gd, err := gamedata.Load(data.GameJSON)
	if err != nil {
		t.Fatal(err)
	}
	fp := &fakeProgress{saves: map[int64]entities.CharacterProgress{}}
	w := New(Deps{Data: gd, Progress: fp, Now: func() time.Time { return time.UnixMilli(1_000_000) },
		Rand: rand.New(rand.NewPCG(1, 2)), Log: testLog{t}})
	return w, fp, Character{ID: 1, UUID: "u-1", Name: "Tess", Job: "knight", Stage: 1, Level: 1}
}

func TestJoinSendsWelcomeAtSpawn(t *testing.T) {
	w, _, c := setup(t)
	conn := &fakeConn{}
	p := w.Join(conn, c)
	wel := conn.last("welcome")
	if wel == nil || wel["zone"] != StartZone {
		t.Fatalf("no welcome: %v", conn.msgs)
	}
	if p.zone.def.Blocked(p.x, p.y) || p.hp != p.stats.MaxHP {
		t.Fatal("player must start alive on a walkable tile")
	}
}

func TestKillingAMonsterGivesExpAndLevels(t *testing.T) {
	w, fp, c := setup(t)
	conn := &fakeConn{}
	p := w.Join(conn, c)
	var m *monster
	for _, mm := range p.zone.monsters {
		m = mm
		break
	}
	m.x, m.y = p.x+20, p.y // put it in melee range
	m.hp = 1
	p.stats.Crit = 0
	w.mu.Lock()
	p.zone.startAttack(p, 0)
	before := p.char.Level
	p.char.Exp = w.deps.Data.ExpToNext(p.char.Level) - 1 // one EXP short of levelling
	p.zone.tickPlayer(p, 1_000_000, 0.05)
	w.mu.Unlock()
	if m.alive() {
		t.Fatal("monster with 1 HP must die to one swing")
	}
	if p.char.Level != before+1 {
		t.Fatalf("level = %d, want %d", p.char.Level, before+1)
	}
	if conn.last("stats") == nil {
		t.Fatal("level-up must send a stats message")
	}
	if ev := p.zone.ev; len(ev) == 0 || ev[len(ev)-1][1] != 3 {
		t.Fatalf("level-up must be event kind 3 (the client reads 1 as a skill cast): %v", ev)
	}
	w.saves.Wait()
	if got := fp.saves[c.ID]; got.Level != int32(before+1) {
		t.Fatalf("level-up must be saved, got %+v", got)
	}
}

func TestMonsterKillsPlayerAndRespawnRevives(t *testing.T) {
	w, _, c := setup(t)
	p := w.Join(&fakeConn{}, c)
	w.mu.Lock()
	p.zone.hurtPlayer(p, int(p.stats.MaxHP)+1, 1000)
	w.mu.Unlock()
	if p.deadUntil == 0 || p.hp != 0 {
		t.Fatal("player must be dead")
	}
	x := p.x
	w.Handle(p, Input{T: "in", S: 1, X: 1, R: 1})
	if p.x != x {
		t.Fatal("the dead must not walk")
	}
	w.Handle(p, Input{T: "respawn"})
	if p.deadUntil != 0 || p.hp != p.stats.MaxHP {
		t.Fatal("respawn must revive at full HP")
	}
}

func TestInputMovesAndAcks(t *testing.T) {
	w, _, c := setup(t)
	p := w.Join(&fakeConn{}, c)
	x := p.x
	w.Handle(p, Input{T: "in", S: 7, X: 1, R: 1})
	if p.ack != 7 {
		t.Fatalf("ack = %d", p.ack)
	}
	if p.x <= x && !p.zone.def.Blocked(x+8, p.y) {
		t.Fatal("player did not move right")
	}
}
