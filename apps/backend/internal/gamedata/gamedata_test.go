package gamedata_test

import (
	"encoding/json"
	"os"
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

// Every way into a field zone must land on a walkable spot, or a player would be stuck in a wall.
func TestTravelArrivalsAreWalkable(t *testing.T) {
	d := load(t)
	for id, z := range d.Zones {
		if z.Kind == "dungeon" {
			continue
		}
		for _, p := range z.Portals {
			to := d.Zones[p.To]
			if to == nil || to.Kind == "dungeon" {
				continue
			}
			if to.Blocked(gamedata.TileCenter(p.ToTX), gamedata.TileCenter(p.ToTY)) {
				t.Errorf("portal %s -> %s lands in a wall at %d,%d", id, p.To, p.ToTX, p.ToTY)
			}
		}
		if wk := d.Object(id, "waykeeper"); wk != nil && z.Blocked(wk.X, wk.Y+d.Travel.TpArrive) {
			t.Errorf("waykeeper arrival in %s is in a wall", id)
		}
		if z.Town != nil && z.Blocked(gamedata.TileCenter(z.Town.TX), gamedata.TileCenter(z.Town.TY)) {
			t.Errorf("town of %s is in a wall", id)
		}
	}
}

func TestCanEnterAndTeleportCost(t *testing.T) {
	d := load(t)
	if why := d.CanEnter("verdant", 1); why == "" {
		t.Fatal("verdant needs level 4")
	}
	if d.CanEnter("verdant", 4) != "" || d.CanEnter("eldoria", 1) != "" {
		t.Fatal("level gate too strict")
	}
	if d.CanEnter("d_ruins", 200) == "" || d.CanEnter("nowhere", 1) == "" {
		t.Fatal("dungeons and unknown zones are not travel targets")
	}
	if d.TeleportCost("verdant") != 20 {
		t.Fatalf("cost = %d", d.TeleportCost("verdant"))
	}
}

// The client's own answers for "is this point in town", sampled around every town.
func TestInTownMatchesClient(t *testing.T) {
	d := load(t)
	b, err := os.ReadFile("../../data/testdata/client_vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		InTown [][4]any `json:"inTown"`
	}
	if err := json.Unmarshal(b, &v); err != nil || len(v.InTown) == 0 {
		t.Fatalf("no town vectors: %v", err)
	}
	for _, c := range v.InTown {
		zone, x, y, want := c[0].(string), c[1].(float64), c[2].(float64), c[3].(bool)
		if got := d.InTown(zone, x, y); got != want {
			t.Fatalf("InTown(%s, %v, %v) = %v, client says %v", zone, x, y, got, want)
		}
	}
}

// Every spawn area must have somewhere outside town to put its monsters (towns are safe).
func TestEverySpawnAreaReachesOutsideTown(t *testing.T) {
	d := load(t)
	for zone, areas := range d.Spawns {
		z := d.Zones[zone]
		for _, a := range areas {
			if _, _, ok := z.FirstOpenTile(a, func(x, y float64) bool { return !d.InTown(zone, x, y) }); !ok {
				t.Errorf("%s: %s area at %d,%d lies entirely in town or walls", zone, a.Type, a.TX, a.TY)
			}
		}
	}
}
