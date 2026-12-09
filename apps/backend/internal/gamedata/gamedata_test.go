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

func TestDepthsZones(t *testing.T) {
	d := load(t)
	hosts := map[string]string{"x_frostveil": "frostveil", "x_emberwaste": "emberwaste", "x_hollowfen": "hollowfen",
		"x_cinderdeep": "cinderdeep", "x_voidreach": "voidreach"}
	for id, host := range hosts {
		z := d.Zones[id]
		if z == nil || z.Depth == nil || z.Depth.Host != host || z.Sanctuary == nil || !d.IsDepths(id) {
			t.Fatalf("%s must be a Depths map of %s with a sanctuary: %+v", id, host, z)
		}
		if d.IsDepths(host) {
			t.Fatalf("%s is not a Depths map", host)
		}
		// the sanctuary is centred on the spawn's neighbourhood, and its edge decides InSanctuary
		s := z.Sanctuary
		cx, cy := float64(s.TX)*gamedata.TileSize, float64(s.TY)*gamedata.TileSize
		if !d.InSanctuary(id, cx, cy) || !d.InSanctuary(id, cx+s.R*gamedata.TileSize, cy) ||
			d.InSanctuary(id, cx+(s.R+0.1)*gamedata.TileSize, cy) {
			t.Fatalf("%s: InSanctuary must hold up to r tiles from the centre", id)
		}
		gate := d.Zones[host].Level[0]
		if d.CanEnter(id, gate-1) == "" || d.CanEnter(id, gate) != "" {
			t.Fatalf("%s opens at its host's minimum level %d", id, gate)
		}
	}
	if d.InSanctuary("eldoria", 100, 100) || d.InSanctuary("nowhere", 0, 0) {
		t.Fatal("zones without a sanctuary have none")
	}
}

func TestDepthMonsterScaling(t *testing.T) {
	d := load(t)
	m := d.Monsters["snow_stalker"]
	hp, atk, level, exp := m.HP, m.Atk, m.Level, m.Exp
	s := m.InDepths()
	if s.HP != int(float64(hp)*1.6+0.5) || s.Atk != atk*1.35 || s.Level != level+3 || s.Exp != int(float64(exp)*1.1+0.5) {
		t.Fatalf("scaled %+v from hp %d atk %v level %d exp %d", s, hp, atk, level, exp)
	}
	if g, dr := s.Rates(); g != 1.1 || dr != 1.1 {
		t.Fatalf("rates %v %v", g, dr)
	}
	if g, dr := m.Rates(); g != 1 || dr != 1 {
		t.Fatal("a normal monster has rates of 1")
	}
	if m.HP != hp || m.Atk != atk || m.Level != level {
		t.Fatal("scaling must not change the shared definition")
	}
}

// Every monster, bosses included (their attacks live in their phases), has an attack at any health.
func TestEveryMonsterCanAttack(t *testing.T) {
	d := load(t)
	for id, m := range d.Monsters {
		for _, hp := range []float64{1, 0.5, 0.1} {
			for n := range 9 {
				if a := m.AttackAt(hp, n); a.Range <= 0 || a.Mul < 0 {
					t.Fatalf("%s at %.1f, swing %d: %+v", id, hp, n, a)
				}
			}
		}
	}
	if b := d.Monsters["shadow_knight"]; b.AttackAt(1, 0).Name == "Strike" {
		t.Fatal("a boss uses its phases")
	}
}
