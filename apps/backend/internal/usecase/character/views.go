package character

import (
	"encoding/json"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
)

// View is a character as the select screen shows it.
type View struct {
	ID         int64
	UUID       string
	Name       string
	Job        string
	Stage      int
	Level      int
	Appearance json.RawMessage
	Zone       string
	LastPlayed int64 // epoch ms of the last save (updated_at)
}

// PlayView is everything the world needs to put a character in the game.
type PlayView struct {
	View
	Exp                 int64
	Gold                int64
	X, Y                float64
	HasPos              bool // false until the character has been saved inside the world once
	Inventory           json.RawMessage
	Equipment           json.RawMessage
	Discovered          json.RawMessage
	Build               json.RawMessage
	Quests              json.RawMessage
	Rep                 json.RawMessage
	Asc                 json.RawMessage
	Life                json.RawMessage
	Gear                json.RawMessage
	Souls               json.RawMessage
	Shop                json.RawMessage
	PvpKills            int64
	PvpDeaths           int64
	Honor               int64
	HonorSpent          int64
	PvpRating           int
	DuelsWon, DuelsLost int64
	BankGold            int64
	BankItems, BankLog  json.RawMessage
	ArenaKills          int64
	BgWon, BgLost       int64
	Sigils              json.RawMessage
	Companions          json.RawMessage
}

func toView(c entities.Character) View {
	return View{ID: c.ID, UUID: c.UUID.String(), Name: c.Name, Job: c.Job, Stage: int(c.Stage),
		Level: int(c.Level), Appearance: c.Appearance,
		Zone: c.Zone, LastPlayed: c.UpdatedAt.UnixMilli()}
}

func toPlayView(c entities.Character) PlayView {
	v := PlayView{View: toView(c), Exp: c.Exp, Gold: c.Gold, Inventory: c.Inventory, Equipment: c.Equipment,
		Discovered: c.Discovered, Build: c.Build, Quests: c.Quests, Rep: c.Rep, Asc: c.Asc, Life: c.Life, Gear: c.Gear, Souls: c.Souls, Shop: c.Shop,
		PvpKills: c.PvpKills, PvpDeaths: c.PvpDeaths, Honor: c.Honor, HonorSpent: c.HonorSpent,
		PvpRating: int(c.PvpRating), DuelsWon: c.DuelsWon, DuelsLost: c.DuelsLost, BankGold: c.BankGold, BankItems: c.BankItems, BankLog: c.BankLog,
		ArenaKills: c.ArenaKills, BgWon: c.BgWon, BgLost: c.BgLost, Sigils: c.Sigils, Companions: c.Companions}
	if c.PosX != nil && c.PosY != nil {
		v.X, v.Y, v.HasPos = *c.PosX, *c.PosY, true
	}
	return v
}
