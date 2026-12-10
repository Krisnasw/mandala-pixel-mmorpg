// Package gamedata is the static game catalog exported from the client bundle (zones with their collision
// grids, monsters, spawn tables, class stats per level, the EXP curve). It answers lookups; the rules that
// use it live in internal/domain.
package gamedata

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/companion"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/journal"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/profession"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/quest"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/rift"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/skill"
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

// Depth marks a Depths map and names the region above it (the client's `depth: {host}`).
type Depth struct {
	Host string `json:"host"`
}

// Sanctuary is a circle, in tiles, where nobody may be attacked (the client's `sanctuary`).
type Sanctuary struct {
	TX int     `json:"tx"`
	TY int     `json:"ty"`
	R  float64 `json:"r"`
}

type Zone struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Kind  string `json:"kind"`
	Level []int  `json:"level"`
	W     int    `json:"w"`
	H     int    `json:"h"`
	Spawn Tile   `json:"spawn"`
	Town  *Tile  `json:"town"`
	// Depth is set on a Depths map (open PvP): its host region. Sanctuary is the safe circle at its entrance.
	Depth     *Depth     `json:"depth"`
	Sanctuary *Sanctuary `json:"sanctuary"`
	Portals   []Portal   `json:"portals"`
	Gates     []Gate     `json:"gates"` // dungeon entrances
	Tiles     string     `json:"tiles"`

	grid    []byte
	blocked *[256]bool
}

type Attack struct {
	Name     string  `json:"name"`
	WindupMs int     `json:"windupMs"`
	Range    float64 `json:"range"`
	Mul      float64 `json:"mul"`
	Adds     *Adds   `json:"adds,omitempty"` // a summoning attack: no damage, brings monsters in
}

// Adds is what a summoning attack calls in (the client's pattern.adds).
type Adds struct {
	Type  string `json:"type"`
	Count int    `json:"count"`
}

// Boss is a boss's phases: each from a share of health down, with its own attack pattern.
type Boss struct {
	EnrageMs int `json:"enrageMs"` // after this long in one fight the boss gains the "enrage" status
	Phases   []struct {
		At      float64  `json:"at"`
		Pattern []Attack `json:"pattern"`
	} `json:"phases"`
}

// AttackAt mirrors the client's H3 (phaseAt) and pattern cycle: the n-th attack of the phase for this
// share of health. Bosses keep their attacks in their phases; everyone else has one pattern.
func (m *Monster) AttackAt(hpFrac float64, n int) Attack {
	pat := m.Pattern
	if m.Boss != nil && len(m.Boss.Phases) > 0 {
		ph := 0
		for i := 1; i < len(m.Boss.Phases); i++ {
			if hpFrac <= m.Boss.Phases[i].At {
				ph = i
			}
		}
		pat = m.Boss.Phases[ph].Pattern
	}
	if len(pat) == 0 {
		return Attack{Name: "Strike", WindupMs: 600, Range: 40, Mul: 1}
	}
	return pat[n%len(pat)]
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
	Boss       *Boss    `json:"boss"`
	Flee       bool     `json:"flee"` // the treasure goblin runs from players (world events)

	// Drop and gold multipliers of a Depths monster (the client's DEPTH_MONSTER); 0 means 1.
	DropMul, GoldMul float64 `json:"-"`
}

// DepthMonster mirrors the client's DEPTH_MONSTER: what the Depths add to every monster of their host.
var DepthMonster = struct {
	HP, Atk, Exp, Gold, Drop float64
	Level                    int
}{HP: 1.6, Atk: 1.35, Level: 3, Exp: 1.1, Gold: 1.1, Drop: 1.1}

// InDepths returns the monster as it spawns in a Depths map: tougher, worth and dropping more. The shared
// definition is left untouched.
func (m *Monster) InDepths() *Monster {
	c := *m
	c.HP = int(math.Round(float64(m.HP) * DepthMonster.HP))
	c.Atk = m.Atk * DepthMonster.Atk
	c.Level = m.Level + DepthMonster.Level
	c.Exp = int(math.Round(float64(m.Exp) * DepthMonster.Exp))
	c.GoldMul, c.DropMul = DepthMonster.Gold, DepthMonster.Drop
	return &c
}

// Scaled returns the monster made tougher and richer (a dungeon's difficulty and party size). The shared
// definition is left untouched.
func (m *Monster) Scaled(hp, atk, exp, gold float64, level int) *Monster {
	c := *m
	c.HP = max(1, int(math.Round(float64(m.HP)*hp)))
	c.Atk = m.Atk * atk
	c.Level = m.Level + level
	c.Exp = int(math.Round(float64(m.Exp) * exp))
	c.GoldMul = max(1, m.GoldMul) * gold
	return &c
}

// Rates are the gold and drop-rate multipliers a kill of this monster applies (1 outside the Depths).
func (m *Monster) Rates() (gold, drop float64) {
	gold, drop = m.GoldMul, m.DropMul
	if gold == 0 {
		gold = 1
	}
	if drop == 0 {
		drop = 1
	}
	return gold, drop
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
	MaxLevel  int                    `json:"maxLevel"`
	Blocking  []int                  `json:"blocking"`
	ExpNext   []int64                `json:"expNext"` // [level] -> EXP needed for the next level
	Jobs      map[string]*Job        `json:"jobs"`
	Monsters  map[string]*Monster    `json:"monsters"`
	Spawns    map[string][]SpawnArea `json:"spawns"`
	Zones     map[string]*Zone       `json:"zones"`
	Items     *item.Rules            `json:"items"`
	Skills    *skill.Rules           `json:"skills"`
	Abilities *skill.AbilityRules    `json:"abilities"`
	Souls     *item.SoulRules        `json:"souls"`
	Pets      struct {
		Kinds  []string `json:"kinds"`  // gacha pets of tiers Normal..Mythic
		Divine []string `json:"divine"` // the Divine pets (drawn at the Divine tier only)
	} `json:"pets"`
	Comp        *companion.Rules    `json:"comp"`    // pets and mounts
	Journal     *journal.Rules      `json:"journal"` // missions, achievements, codex, guild goals, omens
	Life        *profession.Rules   `json:"life"`    // professions, cooking, workshop, forge
	Rift        *rift.Rules         `json:"rift"`    // Endless Rift floors and the Daily Rift
	Quests      *quest.Rules        `json:"quests"`
	Objects     map[string][]Object `json:"objects"` // per zone: NPCs and interactables (the client's vr)
	Dungeons    *Dungeons           `json:"dungeons"`
	WorldBosses WorldBosses         `json:"worldBosses"`
	Raid        Raid                `json:"raid"`
	Season      Season              `json:"season"`
	Siege       Siege               `json:"siege"`
	Guild       Guild               `json:"guild"`
	Auto        json.RawMessage     `json:"auto"` // the client's default auto-hunt settings (cleanAutoConfig of {})
	Mentor      Mentor              `json:"mentor"`
	FShop       FactionShops        `json:"fshop"`
	Travel      struct {
		Gated         []string `json:"gated"`         // ct: zones with a minimum level
		InteractRange float64  `json:"interactRange"` // sw
		TpArrive      float64  `json:"tpArrive"`      // Mea: arrival offset below the waykeeper
		TownRadius    float64  `json:"townRadius"`    // P5: tiles around a town centre that are safe
		NodeCdMs      int64    `json:"nodeCdMs"`      // iq: a gathered node regrows after this long
		EldoriaWalls  struct {
			WX float64 `json:"wx"`
			WY float64 `json:"wy"`
		} `json:"eldoriaWalls"` // Mc: Eldoria's walled city, half size in tiles around its spawn
	} `json:"travel"`

	gated map[string]bool
}

// Object is an NPC or interactable placed in a zone.
type Object struct {
	ID   string  `json:"id"`
	Kind string  `json:"kind"` // waykeeper, merchant, lorekeeper, banker, runesmith, cache, node, ...
	Name string  `json:"name"`
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
	Res  string  `json:"res"`  // gathering nodes: the material they give
	Tier int     `json:"tier"` // gathering nodes: profession tier (1 needs no profession level)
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
	if d.Items == nil {
		return nil, fmt.Errorf("game data: no item rules")
	}
	if err := d.Items.Init(); err != nil {
		return nil, err
	}
	if d.Quests == nil {
		return nil, fmt.Errorf("game data: no quests")
	}
	if err := d.Quests.Init(); err != nil {
		return nil, err
	}
	if d.Abilities == nil {
		return nil, fmt.Errorf("game data: no abilities")
	}
	if err := d.Abilities.Init(); err != nil {
		return nil, err
	}
	if d.Comp == nil {
		return nil, fmt.Errorf("game data: no companion rules")
	}
	if err := d.Comp.Init(); err != nil {
		return nil, err
	}
	if d.Life == nil {
		return nil, fmt.Errorf("game data: no life rules")
	}
	if err := d.Life.Init(); err != nil {
		return nil, err
	}
	if d.Skills == nil {
		return nil, fmt.Errorf("game data: no skill rules")
	}
	if err := d.Skills.Init(); err != nil {
		return nil, err
	}
	d.gated = map[string]bool{}
	for _, z := range d.Travel.Gated {
		d.gated[z] = true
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

// JobName is a class's display name ("Knight"), or the id when unknown.
func (d *Data) JobName(id string) string {
	if j := d.Jobs[id]; j != nil {
		return j.Name
	}
	return id
}

// StarterGear is a new character's equipment and bag as stored JSON: the class weapon for the chosen
// weapon index equipped, and potions in the bag.
func (d *Data) StarterGear(job string, weapon int) (inventory, equipment json.RawMessage, err error) {
	w, ok, pots := d.Items.StarterKit(job, weapon)
	bag := item.NewBag()
	if ok {
		w.UID = "starter-weapon"
		bag.Eq[d.Items.Def(w.Base).Slot] = w
	}
	pots.UID = "starter-potions"
	bag.Inv = append(bag.Inv, pots)
	if inventory, err = json.Marshal(bag.Inv); err != nil {
		return nil, nil, err
	}
	equipment, err = json.Marshal(bag.Eq)
	return inventory, equipment, err
}

// Object returns the first object of a kind in a zone (each field zone has one waykeeper, merchant...).
func (d *Data) Object(zone, kind string) *Object {
	for i, o := range d.Objects[zone] {
		if o.Kind == kind {
			return &d.Objects[zone][i]
		}
	}
	return nil
}

// CanEnter mirrors the client's Ene: "" when a character of this level may travel to the zone, else why
// not. Dungeons are entered through their own flow, never by walking or teleporting.
func (d *Data) CanEnter(zone string, level int) string {
	z := d.Zones[zone]
	switch {
	case z == nil:
		return "There is no way there"
	case z.Kind == "dungeon":
		return "Dungeons are entered from their gate"
	case z.Depth != nil: // Ene: the Depths open at their host region's minimum level
		if host := d.Zones[z.Depth.Host]; host != nil && level < host.Level[0] {
			return fmt.Sprintf("The Depths open at level %d", host.Level[0])
		}
	case d.gated[zone] && len(z.Level) > 0 && level < z.Level[0]:
		return fmt.Sprintf("%s requires level %d", z.Name, z.Level[0])
	}
	return ""
}

// IsDepths reports whether a zone is a Depths map (open PvP).
func (d *Data) IsDepths(zone string) bool {
	z := d.Zones[zone]
	return z != nil && z.Depth != nil
}

// InSanctuary mirrors the client's sB: within the sanctuary circle of a zone (pixels, tile units inside).
func (d *Data) InSanctuary(zone string, x, y float64) bool {
	z := d.Zones[zone]
	if z == nil || z.Sanctuary == nil {
		return false
	}
	return math.Hypot(x/TileSize-float64(z.Sanctuary.TX), y/TileSize-float64(z.Sanctuary.TY)) <= z.Sanctuary.R
}

// InTown mirrors the client's dT: inside Eldoria's walls, or within TownRadius tiles of a zone's town
// centre. Towns are safe: monsters do not go there and do not attack anyone there.
func (d *Data) InTown(zone string, x, y float64) bool {
	z := d.Zones[zone]
	if z == nil {
		return false
	}
	if zone == "eldoria" { // VC: the walled city
		w := d.Travel.EldoriaWalls
		if math.Abs(x/TileSize-float64(z.Spawn.TX)-0.5) <= w.WX+1 && math.Abs(y/TileSize-float64(z.Spawn.TY)-0.5) <= w.WY+2 {
			return true
		}
	}
	return z.Town != nil && math.Hypot(x/TileSize-float64(z.Town.TX), y/TileSize-float64(z.Town.TY)) <= d.Travel.TownRadius
}

// ObjectByID finds an NPC or interactable of a zone by its client id ("lorekeeper:eldoria").
func (d *Data) ObjectByID(zone, id string) *Object {
	for i, o := range d.Objects[zone] {
		if o.ID == id {
			return &d.Objects[zone][i]
		}
	}
	return nil
}

// TeleportCost mirrors the client's Y2: a waykeeper trip costs five gold per minimum level of the target.
func (d *Data) TeleportCost(zone string) int64 {
	if z := d.Zones[zone]; z != nil && len(z.Level) > 0 {
		return int64(z.Level[0]) * 5
	}
	return 0
}

// FirstOpenTile returns the centre of the first walkable tile of a spawn area (row by row) that ok
// accepts.
func (z *Zone) FirstOpenTile(a SpawnArea, ok func(x, y float64) bool) (float64, float64, bool) {
	for ty := a.TY - a.R; ty <= a.TY+a.R; ty++ {
		for tx := a.TX - a.R; tx <= a.TX+a.R; tx++ {
			if (tx-a.TX)*(tx-a.TX)+(ty-a.TY)*(ty-a.TY) > a.R*a.R {
				continue
			}
			x, y := TileCenter(tx), TileCenter(ty)
			if !z.Blocked(x, y) && ok(x, y) {
				return x, y, true
			}
		}
	}
	return 0, 0, false
}

// PortalAt returns the portal whose tile contains (x, y), if any.
func (z *Zone) PortalAt(x, y float64) *Portal {
	tx, ty := floorDiv(x), floorDiv(y)
	for i, p := range z.Portals {
		if p.TX == tx && p.TY == ty {
			return &z.Portals[i]
		}
	}
	return nil
}

// HasJob reports whether id is a playable class.
func (d *Data) HasJob(id string) bool { return d.Jobs[id] != nil }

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

// BlockedFly is Blocked for a flying mount (the client's A2 with its fly flag): water and trees (tiles 2 and 3)
// do not stop it, except in the map's two outermost tile rows and columns.
func (z *Zone) BlockedFly(x, y float64) bool {
	for ty := floorDiv(y - 10); ty <= floorDiv(y+10-0.01); ty++ {
		for tx := floorDiv(x - 10); tx <= floorDiv(x+10-0.01); tx++ {
			t := z.TileAt(tx, ty)
			if z.blocked[t] && !((t == 2 || t == 3) && tx > 1 && ty > 1 && tx < z.W-2 && ty < z.H-2) {
				return true
			}
		}
	}
	return false
}

func floorDiv(v float64) int { return int(math.Floor(v / TileSize)) }

// TileCenter converts tile coordinates to the pixel centre the client uses (ya()).
func TileCenter(t int) float64 { return float64(t*TileSize + TileSize/2) }
