package world

import (
	"math/rand/v2"
	"testing"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/data"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/movement"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/gamedata"
)

func TestEarnedStepThrottlesFlood(t *testing.T) {
	gd, err := gamedata.Load(data.GameJSON)
	if err != nil {
		t.Fatal(err)
	}
	now := time.UnixMilli(1_000_000)
	w := New(Deps{Data: gd, Progress: &fakeProgress{saves: map[int64]entities.CharacterProgress{}},
		Rand: rand.New(rand.NewPCG(1, 2)), Log: testLog{t}, Now: func() time.Time { return now }})
	p := &Player{}

	// a flood of moves at one instant earns only the burst, never more
	wantBurst := int(moveBurstMs / movement.TickMs)
	earned := 0
	for i := 0; i < 100; i++ {
		if w.earnedStep(p) {
			earned++
		}
	}
	if earned != wantBurst {
		t.Fatalf("flood earned %d steps, want %d (the burst cap)", earned, wantBurst)
	}

	// one client tick of real time earns exactly one more step, and no more in the same tick
	now = now.Add(movement.TickMs * time.Millisecond)
	if !w.earnedStep(p) {
		t.Fatal("a step should be earned one tick after the flood")
	}
	if w.earnedStep(p) {
		t.Fatal("a second step within the same tick must be throttled")
	}
}
