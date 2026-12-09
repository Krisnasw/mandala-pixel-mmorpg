package world

import (
	"encoding/json"
	"path/filepath"
	"sync"
	"testing"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/data"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/game"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/store"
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
	for i := len(c.msgs) - 1; i >= 0; i-- {
		if c.msgs[i]["t"] == t {
			return c.msgs[i]
		}
	}
	return nil
}

func setup(t *testing.T) (*World, *store.Store, store.Character) {
	t.Helper()
	gd, err := game.Load(data.GameJSON)
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(t.TempDir(), "w.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	tok, _ := st.Register("tester", "secret1")
	uid, _ := st.UserForToken(tok)
	c, err := st.CreateCharacter(uid, "Tess", "knight", nil)
	if err != nil {
		t.Fatal(err)
	}
	return New(gd, st), st, c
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
	w, _, c := setup(t)
	conn := &fakeConn{}
	p := w.Join(conn, c)
	var m *Monster
	for _, mm := range p.zone.monsters {
		m = mm
		break
	}
	m.x, m.y = p.x+20, p.y // put it in melee range
	m.hp = 1
	p.stats.Crit = 0
	w.mu.Lock()
	w.startAttack(p, 0)
	before := p.char.Level
	p.exp = w.data.ExpToNext(p.char.Level) - 1 // one EXP short of levelling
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
