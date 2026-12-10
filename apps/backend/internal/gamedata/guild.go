package gamedata

import "encoding/json"

// ShopLine is what a guild shop line sells to a character level: an item, how many, and the price in GP.
type ShopLine struct {
	Base  string
	Qty   int
	Price int64
}

// UnmarshalJSON reads the exported [base, qty, price] triple; level 0 is null.
func (l *ShopLine) UnmarshalJSON(b []byte) error {
	var a []json.RawMessage
	if json.Unmarshal(b, &a) != nil || len(a) != 3 {
		return nil
	}
	if err := json.Unmarshal(a[0], &l.Base); err != nil {
		return err
	}
	if err := json.Unmarshal(a[1], &l.Qty); err != nil {
		return err
	}
	return json.Unmarshal(a[2], &l.Price)
}

// GuildShopItem is one line of the guild shop (I2): a weekly limit and what it sells at each level.
type GuildShopItem struct {
	ID    string     `json:"id"`
	Limit int        `json:"limit"`
	Lines []ShopLine `json:"lines"` // by character level
}

// For is the line for a character level.
func (s GuildShopItem) For(level int) ShopLine { return s.Lines[min(max(level, 1), len(s.Lines)-1)] }

// BuildingInfo is a guild building (eO): its name, what it improves and the percent per level.
type BuildingInfo struct {
	Name string  `json:"name"`
	What string  `json:"what"`
	Pct  float64 `json:"pct"`
}

// Guild is the client's guild economy tables: Guild Points, the shop, buildings, tiers and levels.
type Guild struct {
	GP struct {
		Checkin int `json:"checkin"` // vo
		Donate  int `json:"donate"`
		Mission int `json:"mission"`
		Event   int `json:"event"`
	} `json:"gp"`
	DonateGold  int64           `json:"donateGold"`  // D2
	EventPerDay int             `json:"eventPerDay"` // BT: event Guild Points a character may take a day
	Shop        []GuildShopItem `json:"shop"`        // I2
	Banner      struct {
		Item   string  `json:"item"`   // W5
		Ms     int64   `json:"ms"`     // eU
		ExpPct float64 `json:"expPct"` // EB: added to the EXP multiplier
	} `json:"banner"`
	Buildings      []string                `json:"buildings"`      // nk
	BuildingInfo   map[string]BuildingInfo `json:"buildingInfo"`   // eO
	BuildingMax    int                     `json:"buildingMax"`    // Kq
	BuildCost      []int64                 `json:"buildCost"`      // d0e, by tier
	TierCost       []int64                 `json:"tierCost"`       // m0e: cost of reaching a tier
	Tiers          int                     `json:"tiers"`          // xx
	LevelsPerTier  int                     `json:"levelsPerTier"`  // Yq
	PointsPerLevel int                     `json:"pointsPerLevel"` // aO
	KillPoints     map[string]int64        `json:"killPoints"`     // gIe: guild EXP of a kill by kind
	MaxLevel       int                     `json:"maxLevel"`       // kIe
	ExpToNext      []int64                 `json:"expToNext"`      // pIe, by guild level
	Capacity       []int                   `json:"capacity"`       // bIe, by guild level
}

// ClampTier keeps a stored tier within 1..Tiers (X0).
func (g *Guild) ClampTier(t int) int {
	if t < 1 || t > g.Tiers {
		return 1
	}
	return t
}

// LevelCap is the highest guild level of a tier (tO), also the highest building level (rk).
func (g *Guild) LevelCap(tier int) int { return g.ClampTier(tier) * g.LevelsPerTier }

// Bonus is a building's multiplier on a stat or reward (Z9).
func (g *Guild) Bonus(buildings map[string]int, name string) float64 {
	return 1 + float64(buildings[name])*g.BuildingInfo[name].Pct/100
}
