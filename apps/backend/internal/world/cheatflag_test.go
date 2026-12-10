package world

import (
	"testing"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/staff"
)

func TestTargetingUnseenEntityIsRejectedAndFlagged(t *testing.T) {
	w, f, a, b, _, _ := modPair(t, staff.Player)

	// An entity the client was sent (added to its seen set by a snapshot) is a legitimate target.
	a.seen[b.char.ID] = true
	w.Handle(a, Input{T: "tgt", ID: b.char.ID})
	if a.target != b.char.ID {
		t.Fatalf("a seen player must be targetable, target = %d", a.target)
	}

	// An id the client was never sent (interest management never added it) must be refused and counted.
	ghost := int64(999_999)
	for i := 0; i < suspThreshold; i++ {
		w.Handle(a, Input{T: "tgt", ID: ghost})
		if a.target != 0 {
			t.Fatal("an unseen target must be cleared, not accepted")
		}
	}
	w.saves.Wait()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.flags) != 1 {
		t.Fatalf("systematic targeting of unseen entities should flag once, got %d: %v", len(f.flags), f.flags)
	}
}

func TestOneUnseenTargetDoesNotFlag(t *testing.T) {
	w, f, a, _, _, _ := modPair(t, staff.Player)
	w.Handle(a, Input{T: "tgt", ID: 888_888}) // a single timing race must not flag
	w.saves.Wait()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.flags) != 0 {
		t.Fatalf("a single unseen target must not flag: %v", f.flags)
	}
}
