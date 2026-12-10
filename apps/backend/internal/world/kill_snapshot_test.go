package world

import (
	"context"
	"testing"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
)

// The smoke bot learns of a kill from the killer's own snapshot: an hp row at 0 for a monster it still sees,
// and only later (after the corpse time) the rm.
func TestKillSnapshotCarriesHpZeroBeforeRm(t *testing.T) {
	w, clock, c := dungeonWorld(t)
	p := w.Join(&fakeConn{}, c)
	w.mu.Lock()
	defer w.mu.Unlock()
	z := p.zone
	var m *monster
	for _, o := range z.monsters {
		if o.alive() && !z.inTown(o.x, o.y) {
			m = o
			break
		}
	}
	p.x, p.y = m.x-40, m.y
	w.tick(w.nowMs()) // the monster is added to p's view
	if !p.seen[m.id] {
		t.Fatal("the monster must be in view")
	}
	z.hurtMonster(m, p, m.hp, w.nowMs())
	s := snapOf(p)
	rows, _ := s["hp"].([][]any)
	var found bool
	for _, r := range rows {
		if r[0] == m.id && r[1] == 0 {
			found = true
		}
	}
	if !found || s["rm"] != nil {
		t.Fatalf("the death sends hp 0 and keeps the corpse in view: hp=%v rm=%v", s["hp"], s["rm"])
	}
	clock.Add((corpseMs + 100) * time.Millisecond)
	z.tickMonster(m, w.nowMs(), 0.05)
	if s = snapOf(p); !idsOf(s["rm"])[m.id] {
		t.Fatalf("the corpse is removed after its time: %v", s["rm"])
	}
}

// slowSaves holds every save until released, like a database under load.
type slowSaves struct {
	fakeProgress
	release chan struct{}
}

func (s *slowSaves) SaveProgress(ctx context.Context, id int64, p entities.CharacterProgress, at time.Time) error {
	<-s.release
	return s.fakeProgress.SaveProgress(ctx, id, p, at)
}

// A reconnect right after a socket closed must read the row only after the leave save landed; Release is the
// wait the transport does before it loads the character.
func TestReleaseWaitsForTheLeaveSave(t *testing.T) {
	w, _, c := setup(t)
	ss := &slowSaves{fakeProgress: fakeProgress{saves: map[int64]entities.CharacterProgress{}}, release: make(chan struct{})}
	w.deps.Progress = ss
	p := w.Join(&fakeConn{}, c)
	w.mu.Lock()
	w.gainExp(p, 12)
	w.mu.Unlock()
	w.Leave(p)
	done := make(chan bool)
	go func() { done <- w.Release(context.Background(), c.ID) }()
	select {
	case <-done:
		t.Fatal("Release returned before the save landed")
	case <-time.After(50 * time.Millisecond):
	}
	close(ss.release)
	if !<-done {
		t.Fatal("Release must say the row changed")
	}
	ss.mu.Lock()
	defer ss.mu.Unlock()
	if ss.saves[c.ID].Exp != 12 {
		t.Fatalf("saved exp %d", ss.saves[c.ID].Exp)
	}
}

// A session still online when the same character connects again is ended and saved before the row is read.
func TestReleaseEndsTheOldSession(t *testing.T) {
	w, fp, c := setup(t)
	p := w.Join(&fakeConn{}, c)
	w.mu.Lock()
	w.gainExp(p, 12)
	w.mu.Unlock()
	if !w.Release(context.Background(), c.ID) {
		t.Fatal("an online session counts as a change")
	}
	fp.mu.Lock()
	defer fp.mu.Unlock()
	if fp.saves[c.ID].Exp != 12 {
		t.Fatalf("the old session was not saved first: %d", fp.saves[c.ID].Exp)
	}
}
