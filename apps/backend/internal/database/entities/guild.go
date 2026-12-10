package entities

import (
	"encoding/json"
	"time"
)

type Guild struct {
	ID        int64           `db:"id"`
	Name      string          `db:"name"`
	Tag       string          `db:"tag"`
	Emblem    json.RawMessage `db:"emblem"`
	Desc      string          `db:"descr"`
	Recruit   string          `db:"recruit"`
	MinLevel  int             `db:"min_level"`
	Motd      string          `db:"motd"`
	CreatedAt time.Time       `db:"created_at"`
	Bank      int64           `db:"bank"` // changed by delta only (AddGuildBank)
	Tier      int             `db:"tier"`
	Level     int             `db:"level"`
	Exp       int64           `db:"exp"`
	Buildings json.RawMessage `db:"buildings"` // {"barracks": level, ...}
	Goals     json.RawMessage `db:"goals"`     // {"week": n, "p": [..]}: this week's goal progress
}

// GuildMember is a member or an applicant, with the character's name and level.
type GuildMember struct {
	GuildID     int64     `db:"guild_id"`
	CharacterID int64     `db:"character_id"`
	Name        string    `db:"name"`
	Level       int       `db:"level"`
	Rank        int       `db:"rank"` // 0 leader .. 3 recruit; unused for applicants
	At          time.Time `db:"at"`
}

// GuildLog is one line of a guild's activity log.
type GuildLog struct {
	GuildID int64     `db:"guild_id"`
	Text    string    `db:"text"`
	At      time.Time `db:"at"`
}
