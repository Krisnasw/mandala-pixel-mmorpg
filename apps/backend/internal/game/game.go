// Package game holds the static game data exported from the client (zones, monsters, classes, EXP curve)
// and the rules derived from it that both server and client must agree on (movement step, collision).
package game

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
)

const (
	TileSize = 32
	TickMs   = 50 // client fixedStep and snapshot clock (snap.k * 50 ms)
)

type Tile struct {
	TX int `json:"tx"`
	TY int `json:"ty"`
}

type Portal struct {
	TX   int    `json:"tx"`
	TY   int    `json:"ty"`
	To   string `json:"to"`
	ToTX int    `json:"toTx"`
	ToTY int    `json:"toTy"`
}

type Zone struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Kind    string   `json:"kind"`
	Level   []int    `json:"level"`
	W       int      `json:"w"`
	H       int      `json:"h"`
	Spawn   Tile     `json:"spawn"`
	Town    *Tile    `json:"town"`
	Portals []Portal `json:"portals"`
	Tiles   string   `json:"tiles"`

	grid    []byte
	blocked *[256]bool
}

type Attack struct {
	Name     string  `json:"name"`
	WindupMs int     `json:"windupMs"`
	Range    float64 `json:"range"`
	Mul      float64 `json:"mul"`
}

type Monster struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Level      int      `json:"level"`
	HP         int      `json:"hp"`
	Atk        float64  `json:"atk"`
	Def        float64  `json:"def"`
	Speed      float64  `json:"speed"`
	Aggro      float64  `json:"aggro"`
	Leash      float64  `json:"leash"`
	IntervalMs int      `json:"intervalMs"`
	Exp        int      `json:"exp"`
	Elite      bool     `json:"elite"`
	Radius     float64  `json:"radius"`
	RespawnMs  int      `json:"respawnMs"`
	Pattern    []Attack `json:"pattern"`
	Boss       any      `json:"boss"`
}

type SpawnArea struct {
	Type  string `json:"type"`
	Count int    `json:"count"`
	TX    int    `json:"tx"`
	TY    int    `json:"ty"`
	R     int    `json:"r"`
}

// Stats is the client's derived stat block (function `up` in the bundle), sent verbatim as welcome.stats.
type Stats struct {
	MaxHP         float64 `json:"maxHp"`
	MaxRes        float64 `json:"maxRes"`
	Atk           float64 `json:"atk"`
	Matk          float64 `json:"matk"`
	Def           float64 `json:"def"`
	Mdef          float64 `json:"mdef"`
	Crit          float64 `json:"crit"`
	CritDmg       float64 `json:"critDmg"`
	HealPower     float64 `json:"healPower"`
	Lifesteal     float64 `json:"lifesteal"`
	MoveMul       float64 `json:"moveMul"`
	AtkIntervalMs float64 `json:"atkIntervalMs"`
	Range         float64 `json:"range"`
	Dodge         float64 `json:"dodge"`
	RuneCost      float64 `json:"runeCost"`
	RuneLevel     float64 `json:"runeLevel"`
}

type Job struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Resource string    `json:"resource"`
	Weapons  [][]Stats `json:"weapons"` // [weapon index][level-1]
}

type Data struct {
	MaxLevel int                    `json:"maxLevel"`
	Blocking []int                  `json:"blocking"`
	ExpNext  []int64                `json:"expNext"` // [level] -> EXP needed for the next level
	Jobs     map[string]*Job        `json:"jobs"`
	Monsters map[string]*Monster    `json:"monsters"`
	Spawns   map[string][]SpawnArea `json:"spawns"`
	Zones    map[string]*Zone       `json:"zones"`
}

func Load(raw []byte) (*Data, error) {
	var d Data
	if err := json.Unmarshal(raw, &d); err != nil {
		return nil, fmt.Errorf("game data: %w", err)
	}
	var blocked [256]bool
	for _, t := range d.Blocking {
		blocked[t] = true
	}
	for id, z := range d.Zones {
		g, err := base64.StdEncoding.DecodeString(z.Tiles)
		if err != nil || len(g) != z.W*z.H {
			return nil, fmt.Errorf("zone %s: bad tile grid", id)
		}
		z.grid, z.blocked, z.Tiles = g, &blocked, ""
	}
	for zone, areas := range d.Spawns {
		for _, a := range areas {
			if d.Monsters[a.Type] == nil {
				return nil, fmt.Errorf("zone %s spawns unknown monster %q", zone, a.Type)
			}
		}
	}
	return &d, nil
}

// StatsFor returns the class stats at a level for a weapon choice, clamped to the exported range.
func (d *Data) StatsFor(job string, weapon, level int) (Stats, bool) {
	j := d.Jobs[job]
	if j == nil || len(j.Weapons) == 0 {
		return Stats{}, false
	}
	if weapon < 0 || weapon >= len(j.Weapons) {
		weapon = 0
	}
	rows := j.Weapons[weapon]
	level = max(1, min(level, len(rows)))
	return rows[level-1], true
}

func (d *Data) ExpToNext(level int) int64 {
	if level < 1 || level >= d.MaxLevel || level >= len(d.ExpNext) { // nothing to reach past the cap
		return 0
	}
	return d.ExpNext[level]
}

// TileAt mirrors the client's At(): outside the map counts as wall (3).
func (z *Zone) TileAt(tx, ty int) byte {
	if tx < 0 || ty < 0 || tx >= z.W || ty >= z.H {
		return 3
	}
	return z.grid[tx+ty*z.W]
}

// Blocked mirrors the client's A2: a 20x20 box around the feet must not touch a blocking tile.
func (z *Zone) Blocked(x, y float64) bool {
	for ty := floorDiv(y - 10); ty <= floorDiv(y+10-0.01); ty++ {
		for tx := floorDiv(x - 10); tx <= floorDiv(x+10-0.01); tx++ {
			if z.blocked[z.TileAt(tx, ty)] {
				return true
			}
		}
	}
	return false
}

func floorDiv(v float64) int { return int(math.Floor(v / TileSize)) }

// Round2 mirrors the client's LW(): positions are kept to 2 decimals on both sides.
func Round2(v float64) float64 { return math.Round(v*100) / 100 }

// Step moves (x, y) one input tick like the client's f3/h3, so its prediction never needs correcting.
func (z *Zone) Step(x, y float64, dx, dy int, run bool, moveMul float64) (float64, float64) {
	if dx == 0 && dy == 0 {
		return x, y
	}
	base := 96.0
	if run {
		base = 160
	}
	step := Round2(base * TickMs / 1000 * moveMul)
	if dx != 0 && dy != 0 {
		step *= math.Sqrt2 / 2
	}
	if nx := Round2(x + float64(dx)*step); !z.Blocked(nx, y) {
		x = nx
	}
	if ny := Round2(y + float64(dy)*step); !z.Blocked(x, ny) {
		y = ny
	}
	return x, y
}

// TileCenter converts tile coordinates to the pixel centre the client uses (ya()).
func TileCenter(t int) float64 { return float64(t*TileSize + TileSize/2) }
