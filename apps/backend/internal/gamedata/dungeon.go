package gamedata

import (
	"encoding/json"
	"fmt"
)

// Gate is a dungeon entrance on a field zone (the client's def.gates).
type Gate struct {
	TX      int    `json:"tx"`
	TY      int    `json:"ty"`
	Dungeon string `json:"dungeon"`
}

// Dungeons is the client's dungeon module (DUNGEONS, DIFFICULTY and its constants) plus each dungeon
// map's rooms, boss seal, boss gate and respawn spots (yl, tT, dCe, cCe).
type Dungeons struct {
	List                map[string]*Dungeon    `json:"list"`
	Order               []string               `json:"order"` // difficulties, easiest first
	Difficulty          map[string]Difficulty  `json:"difficulty"`
	ArmageddonLevel     int                    `json:"armageddonLevel"`
	ArmageddonBossLevel int                    `json:"armageddonBossLevel"`
	MaxPlayers          int                    `json:"maxPlayers"`
	LockNoteMs          int64                  `json:"lockNoteMs"`
	CloseMs             int64                  `json:"closeMs"`
	EmptyMs             int64                  `json:"emptyMs"`
	GatherRange         float64                `json:"gatherRange"`
	ReadyMs             int64                  `json:"readyMs"`
	BossRoom            int                    `json:"bossRoom"`
	Maps                map[string]*DungeonMap `json:"maps"` // by dungeon zone id
}

type Dungeon struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	Zone       string  `json:"zone"`
	Level      int     `json:"level"`
	MinLevel   int     `json:"minLevel"`
	Boss       string  `json:"boss"`
	Stages     []Stage `json:"stages"` // the halls, then the boss
	Armageddon bool    `json:"armageddon"`
}

type Stage struct {
	Name   string       `json:"name"`
	Room   int          `json:"room"`
	Spawns []StageSpawn `json:"spawns"`
}

// StageSpawn is the client's [monster id, count].
type StageSpawn struct {
	Type  string
	Count int
}

func (s *StageSpawn) UnmarshalJSON(b []byte) error {
	var pair [2]json.RawMessage
	if err := json.Unmarshal(b, &pair); err != nil {
		return err
	}
	if err := json.Unmarshal(pair[0], &s.Type); err != nil {
		return fmt.Errorf("stage spawn type: %w", err)
	}
	return json.Unmarshal(pair[1], &s.Count)
}

type Difficulty struct {
	Name  string  `json:"name"`
	HP    float64 `json:"hp"`
	Atk   float64 `json:"atk"`
	Exp   float64 `json:"exp"`
	Gold  float64 `json:"gold"`
	Level int     `json:"level"`
}

type Room struct {
	X  int `json:"x"`
	Y  int `json:"y"`
	W  int `json:"w"`
	H  int `json:"h"`
	CX int `json:"cx"`
	CY int `json:"cy"`
}

// Contains mirrors the client's KC for a dungeon: the tile under (x, y) is inside the room or its doorway row.
func (r Room) Contains(x, y float64) bool {
	tx, ty := x/TileSize, y/TileSize
	return tx >= float64(r.X) && tx < float64(r.X+r.W) && ty >= float64(r.Y) && ty < float64(r.Y+r.H+1)
}

// Seal is the row of tiles that closes the boss room (the client's tT).
type Seal struct {
	X0 int `json:"x0"`
	X1 int `json:"x1"`
	Y0 int `json:"y0"`
	Y1 int `json:"y1"`
}

type DungeonMap struct {
	Rooms   []Room `json:"rooms"`
	Seal    Seal   `json:"seal"`
	Gate    Tile   `json:"gate"`
	Respawn []Tile `json:"respawn"`
}

// Difficulties lists the difficulties a dungeon offers (the client's difficultiesOf).
func (d *Dungeons) Difficulties(dg *Dungeon) []string {
	out := []string{}
	for _, k := range d.Order {
		if k != "armageddon" || dg.Armageddon {
			out = append(out, k)
		}
	}
	return out
}

// PartyHPScale mirrors the client's partyHpScale: hall monsters' health for a party of n.
func PartyHPScale(n int) float64 { return 0.5 + 0.25*float64(min(5, max(1, n))) }

// BossPartyHPScale mirrors the client's bossPartyHpScale.
func BossPartyHPScale(n int) float64 {
	return float64(int((1+0.1*float64(min(5, max(1, n))-1))*100+0.5)) / 100
}

// GateOf finds a dungeon's entrance: the field zone and its tile.
func (d *Data) GateOf(dungeon string) (string, Gate, bool) {
	for id, z := range d.Zones {
		for _, g := range z.Gates {
			if g.Dungeon == dungeon {
				return id, g, true
			}
		}
	}
	return "", Gate{}, false
}

// DungeonByZone finds the dungeon played on a zone.
func (d *Data) DungeonByZone(zone string) *Dungeon {
	if d.Dungeons == nil {
		return nil
	}
	for _, dg := range d.Dungeons.List {
		if dg.Zone == zone {
			return dg
		}
	}
	return nil
}

// WorldBosses is the client's WORLD_BOSSES with WORLD_BOSS_HP_MUL and the daily reward cap.
type WorldBosses struct {
	List []struct {
		Type string `json:"type"`
		Zone string `json:"zone"`
		TX   int    `json:"tx"`
		TY   int    `json:"ty"`
	} `json:"list"`
	HPMul         float64 `json:"hpMul"`
	RewardsPerDay int     `json:"rewardsPerDay"`
}

// Raid is the client's RAIDS (the bosses in weekly order), RAID_LEVEL, RAID_MIN, RAID_MAX and RAID_ZONE.
type Raid struct {
	Bosses []struct {
		Boss  string `json:"boss"`
		Place string `json:"place"`
	} `json:"bosses"`
	Level int    `json:"level"`
	Min   int    `json:"min"`
	Max   int    `json:"max"`
	Zone  string `json:"zone"`
}
