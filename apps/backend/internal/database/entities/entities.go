// Package entities has one struct per table, with db tags only. Entities never leave the usecase layer:
// usecases return views, so a column rename never silently changes the API.
package entities

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// Account is a row of account.accounts.
type Account struct {
	ID           int64           `db:"id"`
	Username     string          `db:"username"`
	PasswordHash []byte          `db:"password_hash"`
	Settings     json.RawMessage `db:"settings"`
	CreatedAt    time.Time       `db:"created_at"`
	Role         string          `db:"role"` // player, mod or admin
	Banned       bool            `db:"banned"`
	Muted        bool            `db:"muted"`
	Frozen       bool            `db:"frozen"`
}

// ModLog is a row of account.mod_log: one moderation action.
type ModLog struct {
	ID        int64     `db:"id"`
	ActorID   int64     `db:"actor_id"`
	Actor     string    `db:"actor"`
	Op        string    `db:"op"`
	Target    string    `db:"target"`
	Detail    string    `db:"detail"`
	CreatedAt time.Time `db:"created_at"`
}

// Session is a row of account.sessions.
type Session struct {
	TokenHash string    `db:"token_hash"`
	AccountID int64     `db:"account_id"`
	CreatedAt time.Time `db:"created_at"`
}

// Character is a row of game.characters.
type Character struct {
	ID         int64           `db:"id"`
	AccountID  int64           `db:"account_id"`
	UUID       uuid.UUID       `db:"uuid"`
	Name       string          `db:"name"`
	Job        string          `db:"job"`
	Stage      int16           `db:"stage"`
	Appearance json.RawMessage `db:"appearance"`
	Level      int32           `db:"level"`
	Exp        int64           `db:"exp"`
	Gold       int64           `db:"gold"`
	Zone       string          `db:"zone"`
	PosX       *float64        `db:"pos_x"`
	PosY       *float64        `db:"pos_y"`
	Inventory  json.RawMessage `db:"inventory"`
	Equipment  json.RawMessage `db:"equipment"`
	Discovered json.RawMessage `db:"discovered"`
	Build      json.RawMessage `db:"build"`
	Quests     json.RawMessage `db:"quests"`
	Rep        json.RawMessage `db:"rep"`
	Asc        json.RawMessage `db:"ascension"`
	Life       json.RawMessage `db:"life"`
	Gear       json.RawMessage `db:"gear"` // armaments (and later sigils, souls) in the client's shape
	Souls      json.RawMessage `db:"souls"`
	Shop       json.RawMessage `db:"shop"`
	PvpKills   int64           `db:"pvp_kills"`
	PvpDeaths  int64           `db:"pvp_deaths"`
	Honor      int64           `db:"honor"`
	HonorSpent int64           `db:"honor_spent"`
	PvpRating  int32           `db:"pvp_rating"`
	DuelsWon   int64           `db:"duels_won"`
	DuelsLost  int64           `db:"duels_lost"`
	BankGold   int64           `db:"bank_gold"`
	BankItems  json.RawMessage `db:"bank_items"` // []item.Item
	BankLog    json.RawMessage `db:"bank_log"`   // newest first
	ArenaKills int64           `db:"arena_kills"`
	BgWon      int64           `db:"bg_won"`
	BgLost     int64           `db:"bg_lost"`
	Sigils     json.RawMessage `db:"sigils"`     // [6]*item.Item, one per shape
	Companions json.RawMessage `db:"companions"` // pets, mounts and expeditions
	CreatedAt  time.Time       `db:"created_at"`
	UpdatedAt  time.Time       `db:"updated_at"`
}

// CharacterProgress is the part of game.characters the world writes back while a character plays.
type CharacterProgress struct {
	Level               int32
	Exp                 int64
	Gold                int64
	Zone                string
	PosX, PosY          float64
	Inventory           json.RawMessage // []item.Item
	Equipment           json.RawMessage // map[slot]item.Item
	Discovered          json.RawMessage // []string
	Build               json.RawMessage // skill.Build
	Quests              json.RawMessage // quest.State
	Rep                 json.RawMessage // map[faction]points
	Asc                 json.RawMessage // ascension: path, mastery, awake
	Life                json.RawMessage // professions, energy, food
	Gear                json.RawMessage // armaments, sigils, souls
	Souls               json.RawMessage // worn souls and slot levels
	Shop                json.RawMessage // Red Diamonds, free draw day, gacha history and pets
	Stage               int16           // class stage, raised by class trials
	PvpKills            int64           // players defeated in open PvP
	PvpDeaths           int64           // times defeated by a player
	Honor               int64
	HonorSpent          int64
	PvpRating           int32 // duel (later arena) rating
	DuelsWon, DuelsLost int64
	ArenaKills          int64           // free-for-all arena kills
	BgWon, BgLost       int64           // Shrine Clash results
	Sigils              json.RawMessage // [6]*item.Item worn sigils
	Companions          json.RawMessage // pets, mounts and expeditions
}

// RankRow is one line of a leaderboard: its place, the character and the value shown (V, with V2 beside it).
type RankRow struct {
	Rank  int64  `db:"rk"`
	Total int64  `db:"total"`
	ID    int64  `db:"id"`
	Name  string `db:"name"`
	Job   string `db:"job"`
	Stage int16  `db:"stage"`
	V     int64  `db:"v"`
	V2    int64  `db:"v2"`
}

// RankCard is the character card opened from a leaderboard.
type RankCard struct {
	Name  string    `db:"name"`
	Job   string    `db:"job"`
	Stage int16     `db:"stage"`
	Level int32     `db:"level"`
	UUID  uuid.UUID `db:"uuid"`
	Path  string    `db:"path"`
	Guild string    `db:"guild"`
	Tag   string    `db:"tag"`
}

// PvpRank is one line of the PvP rankings.
type PvpRank struct {
	ID       int64  `db:"id"`
	Name     string `db:"name"`
	Job      string `db:"job"`
	Stage    int16  `db:"stage"`
	Level    int32  `db:"level"`
	Rating   int32  `db:"pvp_rating"`
	Kills    int64  `db:"pvp_kills"`
	Honor    int64  `db:"honor"`
	DuelsWon int64  `db:"duels_won"`

	ArenaKills int64 `db:"arena_kills"`
	BgWon      int64 `db:"bg_won"`
}
