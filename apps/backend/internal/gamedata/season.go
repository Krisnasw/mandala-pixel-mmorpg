package gamedata

// Season is the client's season module (LADDERS, ladderReward, SEASON_PET_TIER, LADDER_TOP).
type Season struct {
	Ladders []struct {
		ID    string `json:"id"`
		Name  string `json:"name"`
		Score string `json:"score"`
		Mode  string `json:"mode"` // "add" or "max"
	} `json:"ladders"`
	Top     int `json:"top"` // rows a ladder shows
	Rewards []struct {
		Gold  int64   `json:"gold"`
		Items [][]any `json:"items"` // [base, qty]
	} `json:"rewards"` // by rank 1..10; rank 11 and below get nothing
	Pets map[string]int `json:"pets"` // rank (1..3) -> pet tier of the prize pet
}

// Siege is the client's conquest module (SIEGE_*, TERRITORY_*, bannerOf) and the guild event presence.
type Siege struct {
	EveryMs   int64    `json:"everyMs"` // a siege opens every EveryMs, rotating through Zones
	Ms        int64    `json:"ms"`      // and lasts this long
	Level     int      `json:"level"`   // minimum level to score
	Radius    float64  `json:"radius"`  // the capture ring, in tiles around the banner
	Exp       float64  `json:"exp"`     // the holder's EXP bonus (0.3) and item drop bonus (0.1)
	Drop      float64  `json:"drop"`
	PresenceS int      `json:"presenceS"` // seconds in the ring to count as having joined
	Zones     []string `json:"zones"`     // the Depths maps, in siege order
	Banner    Tile     `json:"banner"`    // the banner's tile in every Depths map
}
