package gamedata_test

import (
	"testing"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/data"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/movement"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/gamedata"
)

func load(t *testing.T) *gamedata.Data {
	t.Helper()
	d, err := gamedata.Load(data.GameJSON)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestLoadAndSpawnIsWalkable(t *testing.T) {
	d := load(t)
	z := d.Zones["eldoria"]
	if z == nil {
		t.Fatal("eldoria missing")
	}
	if z.Blocked(gamedata.TileCenter(z.Spawn.TX), gamedata.TileCenter(z.Spawn.TY)) {
		t.Fatal("spawn point is inside a wall")
	}
	if !z.Blocked(-50, -50) {
		t.Fatal("outside the map must be blocked")
	}
	if len(d.Spawns["eldoria"]) == 0 {
		t.Fatal("eldoria has no monster spawns")
	}
}

// The real eldoria grid must agree with the client's step rule at the spawn.
func TestSpawnStep(t *testing.T) {
	z := load(t).Zones["eldoria"]
	x, y := gamedata.TileCenter(z.Spawn.TX), gamedata.TileCenter(z.Spawn.TY)
	if nx, _ := movement.Step(z, x, y, 1, 0, true, 1); nx-x != 8 { // 160 px/s * 50 ms
		t.Fatalf("run step from spawn = %v want 8", nx-x)
	}
}

func TestStatsAndExp(t *testing.T) {
	d := load(t)
	s1, ok := d.StatsFor("knight", 0, 1)
	s10, _ := d.StatsFor("knight", 0, 10)
	if !ok || s1.MaxHP <= 0 || s10.MaxHP <= s1.MaxHP || s1.AtkIntervalMs <= 0 {
		t.Fatalf("bad knight stats: %+v / %+v", s1, s10)
	}
	if _, ok := d.StatsFor("nope", 0, 1); ok {
		t.Fatal("unknown job must not have stats")
	}
	if d.ExpToNext(1) <= 0 || d.ExpToNext(d.MaxLevel) != 0 {
		t.Fatal("exp curve must be positive below max level and 0 at max")
	}
}
