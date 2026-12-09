package game_test

import (
	"testing"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/data"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/game"
)

func load(t *testing.T) *game.Data {
	t.Helper()
	d, err := game.Load(data.GameJSON)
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
	if z.Blocked(game.TileCenter(z.Spawn.TX), game.TileCenter(z.Spawn.TY)) {
		t.Fatal("spawn point is inside a wall")
	}
	if !z.Blocked(-50, -50) {
		t.Fatal("outside the map must be blocked")
	}
	if len(d.Spawns["eldoria"]) == 0 {
		t.Fatal("eldoria has no monster spawns")
	}
}

func TestStepMatchesClientRules(t *testing.T) {
	z := load(t).Zones["eldoria"]
	x, y := game.TileCenter(z.Spawn.TX), game.TileCenter(z.Spawn.TY)
	nx, ny := z.Step(x, y, 1, 0, true, 1)
	if nx-x != 8 || ny != y { // 160 px/s * 50 ms
		t.Fatalf("run step = %v,%v want +8,0", nx-x, ny-y)
	}
	nx, _ = z.Step(x, y, 1, 0, false, 0.95)
	if got := game.Round2(nx - x); got != 4.56 { // LW(96 * 0.05 * 0.95)
		t.Fatalf("walk step with moveMul = %v want 4.56", got)
	}
	dx, _ := z.Step(x, y, 1, 1, true, 1)
	if got := game.Round2(dx - x); got != 5.66 { // diagonal scaled by 1/sqrt(2)
		t.Fatalf("diagonal step = %v want 5.66", got)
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
