package world

import (
	"testing"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/gamedata"
)

// anyMonster returns a monster of the zone placed at (x, y), chasing nobody.
func anyMonster(z *zone, x, y float64) *monster {
	for _, m := range z.monsters {
		m.x, m.y, m.homeX, m.homeY, m.state, m.target = x, y, x, y, idle, 0
		return m
	}
	return nil
}

func TestMonstersNeverWanderOrSpawnInTown(t *testing.T) {
	w, _, _ := setup(t)
	z := w.zones[StartZone]
	w.mu.Lock()
	defer w.mu.Unlock()
	for now := int64(0); now < 120_000; now += 50 { // two minutes of wandering
		for _, m := range z.monsters {
			z.tickMonster(m, now, 0.05)
		}
	}
	for _, m := range z.monsters {
		if m.alive() && z.inTown(m.x, m.y) {
			t.Fatalf("%s wandered into town at %v,%v", m.def.ID, m.x, m.y)
		}
	}
}

func TestChaseStopsAtTheTownEdge(t *testing.T) {
	w, _, c := setup(t)
	p := w.Join(&fakeConn{}, c) // joins at the Eldoria spawn: inside the walls
	z := p.zone
	if !z.inTown(p.x, p.y) {
		t.Fatal("the spawn must be in town")
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	// A monster just outside the east wall, aggroed on the player.
	walls := w.deps.Data.Travel.EldoriaWalls
	ex := gamedata.TileCenter(z.def.Spawn.TX + int(walls.WX) + 4)
	m := anyMonster(z, ex, p.y)
	m.def.Aggro = 1e6
	z.tickMonster(m, 1000, 0.05)
	if m.state == chase {
		t.Fatal("a monster must not aggro on a player in town")
	}
	m.state, m.target = chase, p.char.ID
	z.tickMonster(m, 1050, 0.05)
	if m.state == chase {
		t.Fatal("a chase must end when the target is in town")
	}
	for now := int64(1100); now < 20_000; now += 50 {
		m.state, m.target, m.windupUntil = chase, p.char.ID, 0
		p.x, p.y = ex-40, m.y // the player steps just outside and back in: lure toward the wall
		z.tickMonster(m, now, 0.05)
		if z.inTown(m.x, m.y) {
			t.Fatalf("monster entered town at %v,%v", m.x, m.y)
		}
	}
}
