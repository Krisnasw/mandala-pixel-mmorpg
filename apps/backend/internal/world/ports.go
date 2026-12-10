package world

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/staff"
	guildbank "github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/usecase/guildbank"
	tradeuc "github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/usecase/trade"
)

// Conn is one player's connection, implemented by the websocket transport.
type Conn interface {
	// Send queues one encoded message; false means the client cannot keep up.
	Send(msg []byte) bool
	// Close sends a "kick" with the reason (the client stops reconnecting and shows it), then closes.
	Close(reason string)
}

// progressStore persists where a character is and how far it has come (the postgres game repository).
type progressStore interface {
	SaveProgress(ctx context.Context, characterID int64, p entities.CharacterProgress, at time.Time) error
}

// socialStore holds friends and mail (the postgres game repository); the world calls it off the lock.
type socialStore interface {
	CharacterByName(ctx context.Context, name string) (entities.CharacterRef, error)
	Friends(ctx context.Context, id int64) ([]entities.Friend, error)
	RequestFriend(ctx context.Context, from, to int64, max int, at time.Time) (bool, error)
	AcceptFriend(ctx context.Context, me, from int64) error
	RemoveFriend(ctx context.Context, me, other int64) error
	ListMail(ctx context.Context, to int64, limit int) ([]entities.Mail, error)
	SendMail(ctx context.Context, m entities.Mail) error // a letter that moves nothing out of a saved bag
	ReadMail(ctx context.Context, to, id int64) error
	DeleteMail(ctx context.Context, to, id int64) error
	PvpRanks(ctx context.Context, by string, limit int) ([]entities.PvpRank, error)
	Ranks(ctx context.Context, cat, f string, me int64, limit int) ([]entities.RankRow, error)
	RankCard(ctx context.Context, id int64) (entities.RankCard, error)
}

// trader commits both sides of a finished trade in one transaction (the trade usecase).
type trader interface {
	Settle(ctx context.Context, a, b tradeuc.Side) error
}

// guildBanker commits a guild economy change with the character who paid for it (the guildbank usecase).
type guildBanker interface {
	Commit(ctx context.Context, c guildbank.Change) error
}

// mailer commits a letter's attachments together with the character's progress (the mail usecase).
type mailer interface {
	Send(ctx context.Context, m entities.Mail, sender entities.CharacterProgress) error
	Claim(ctx context.Context, to, id int64, recipient entities.CharacterProgress) error
}

// Rand is the world's randomness (math/rand/v2 in production, seeded in tests).
type Rand interface {
	Float64() float64
	Int64N(n int64) int64
}

// Logger reports errors the world swallows on purpose (a failed background save).
type Logger interface {
	Printf(format string, args ...any)
}

// Character is what the transport hands the world when a player enters.
type Character struct {
	ID                  int64
	UUID                string
	Name                string
	Job                 string
	Stage               int
	Level               int
	Appearance          []byte // raw JSON, sent back to clients as-is
	Exp                 int64
	Gold                int64
	Zone                string
	X, Y                float64
	HasPos              bool
	Inventory           []byte // JSON []item.Item
	Equipment           []byte // JSON map[slot]item.Item
	Discovered          []byte // JSON []string of waypoint ids
	Build               []byte // JSON skill.Build
	Quests              []byte // JSON quest.State
	Rep                 []byte // JSON map[faction]points
	Asc                 []byte // JSON ascension state
	Life                []byte // JSON life state (professions, energy, food)
	Gear                []byte // JSON gear state: armaments (and later sigils, souls)
	Souls               []byte // JSON worn souls and slot levels
	Shop                []byte // JSON shop state: Red Diamonds, free draw day, gacha history, pets
	PvpKills            int64  // open PvP record
	PvpDeaths           int64
	Honor               int64
	HonorSpent          int64
	PvpRating           int // 0 for a character from before ratings: starts at startRating
	DuelsWon, DuelsLost int64
	BankGold            int64
	BankItems, BankLog  []byte // JSON: []item.Item, and the history newest first
	ArenaKills          int64
	BgWon, BgLost       int64
	Sigils              []byte // JSON [6]*item.Item: worn sigils by shape
	Companions          []byte // JSON companion.State: pets, mounts, expeditions
	AccountID           int64
	Role                staff.Role // from the account; the zero value is a player
	Muted, Frozen       bool
}

// UnmarshalJSON reads "id" as an entity id or a string key, and "slot" as an equipment slot name or a
// rune slot number: the client uses both shapes.
func (in *Input) UnmarshalJSON(b []byte) error {
	type plain Input
	aux := struct {
		*plain
		ID   json.RawMessage `json:"id"`
		Slot json.RawMessage `json:"slot"`
		N    json.RawMessage `json:"n"`  // a number, or "max" (soulup)
		Ch   json.RawMessage `json:"ch"` // a chat channel name, or a dye channel number
	}{plain: (*plain)(in)}
	if err := json.Unmarshal(b, &aux); err != nil {
		return err
	}
	if json.Unmarshal(aux.N, &in.N) != nil && string(aux.N) == `"max"` {
		in.N = nMax
	}
	if json.Unmarshal(aux.Ch, &in.Ch) != nil {
		_ = json.Unmarshal(aux.Ch, &in.ChN)
	}
	if in.T == "eco" {
		in.Raw = slices.Clone(b)
	}
	if len(aux.ID) > 0 && json.Unmarshal(aux.ID, &in.ID) != nil {
		_ = json.Unmarshal(aux.ID, &in.Key)
	}
	in.Slot2 = -1
	if len(aux.Slot) > 0 && json.Unmarshal(aux.Slot, &in.Slot2) != nil {
		in.Slot2 = -1
		_ = json.Unmarshal(aux.Slot, &in.Slot)
	}
	return nil
}

// Input is one decoded client message. Unknown types are ignored until the feature exists.
type Input struct {
	T    string  `json:"t"`
	S    int64   `json:"s"`
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
	R    int     `json:"r"`
	ID   int64   `json:"-"` // "id" when it is a number (an entity)
	Key  string  `json:"-"` // "id" when it is a string (a skill, for "learn")
	K    int     `json:"k"`
	C    any     `json:"c"`
	Text string  `json:"text"`
	Ch   string  `json:"ch"`

	// "inv" and "shop" operations
	Op    string   `json:"op"`
	UID   string   `json:"uid"`
	UIDs  []string `json:"uids"`
	Slot  string   `json:"-"` // "slot" when it is a string (equipment)
	Slot2 int      `json:"-"` // "slot" when it is a number (rune or loadout slot); -1 when absent
	Base  string   `json:"base"`
	Qty   int      `json:"qty"`
	By    string   `json:"by"`
	Cat   string   `json:"cat"` // "rank" board
	F     string   `json:"f"`   // "rank" filter

	NPC string `json:"npc"` // "quest" talk

	Ladder string `json:"ladder"` // "season" view: the ladder

	// "use" (skills)
	A    string  `json:"a"`
	TID  int64   `json:"tid"`
	AX   float64 `json:"ax"`
	AY   float64 `json:"ay"`
	Stat string  `json:"stat"` // "asc" mastery
	Name string  `json:"name"` // "asc" loadout save, "party" invite by name
	Mode string  `json:"mode"` // "party" loot mode
	Gold int64   `json:"gold"` // "trade" gold offered, "mail" gold sent

	// "eco" (market)
	Q     json.RawMessage `json:"q"` // the search to answer with after list, buy, cancel or collect
	Price int64           `json:"price"`
	Hours int             `json:"hours"`
	Raw   json.RawMessage `json:"-"` // the whole "eco" message: a search is its own query

	// "finder"
	Dungeon string `json:"dungeon"`
	Boss    string `json:"boss"`

	// "dng"
	Diff string `json:"diff"`
	Yes  bool   `json:"yes"`

	// "rift" enter
	From int `json:"from"` // the checkpoint floor to start the climb from (0: the bottom)

	// "guild"
	B        string          `json:"b"`    // build: the building
	Line     string          `json:"line"` // gbuy: the shop line
	Tag      string          `json:"tag"`
	Emblem   json.RawMessage `json:"emblem"`
	Desc     string          `json:"desc"`
	Recruit  string          `json:"recruit"`
	MinLevel int             `json:"minLevel"`
	Rank     int             `json:"rank"`
	Accept   bool            `json:"accept"`
	Confirm  string          `json:"confirm"`

	// "journal" claim and chest, "life" dgclaim
	Kind string `json:"kind"` // daily, weekly or monthly
	I    int    `json:"i"`    // claim: which mission of the period
	On   bool   `json:"on"`   // dgclaim: spend dungeon entries; "auto": hunting started or stopped

	// "inv" tinker, "life" cook and forge
	Make   string   `json:"make"`   // workshop recipe
	N      int      `json:"n"`      // workshop pieces
	Food   string   `json:"food"`   // cook: steak, soup, pie, juice or drink
	Tier   int      `json:"tier"`   // cook: 1..10; craftsigil: 1..6
	Sym    int      `json:"sym"`    // craftsigil: symbol index
	Shape  int      `json:"shape"`  // craftsigil: shape index
	Ilvl   int      `json:"ilvl"`   // forge: gear level
	Stats  []string `json:"stats"`  // forge: sub-stats in pick order
	Proofs int      `json:"proofs"` // forge: proofs offered

	// "life" home and season
	TX    int `json:"tx"` // place, pickup: the tile
	TY    int `json:"ty"`
	Plot  int `json:"plot"`  // plant, harvest
	Level int `json:"level"` // claim: the season level
	// "comp" exsend: the map and trip length in hours
	Zone string `json:"zone"`
	H    int    `json:"h"`

	// "mail" send (the recipient's name is "to", shared with "obj")
	Subject string   `json:"subject"`
	Body    string   `json:"body"`
	Items   []string `json:"items"` // bag uids, whole stacks
	El      *string  `json:"el"`    // "inv" buyrune, "rune" (null clears the slot)

	Cfg json.RawMessage `json:"cfg"` // "auto" settings, kept as the client sent them

	Faction string `json:"faction"` // "quest" shop: the faction whose shop the purchase is from
	Item    string `json:"item"`    // "mentor" buy: the shop line

	// "obj" teleport target, "mail" recipient
	To string `json:"to"`

	// "life" looks: dye (dye id, ChN the channel 1 or 2), reroll (locks), bless (OK: accept losing the overflow)
	Dye   string `json:"dye"`
	ChN   int    `json:"-"` // "ch" when it is a number
	Locks []int  `json:"locks"`
	OK    bool   `json:"ok"`

	// "life" se (Server Event): a is the tab; d the Privilege day, prem its Premium row; m a milestone level or "all"
	D    int             `json:"d"`
	Prem bool            `json:"prem"`
	M    json.RawMessage `json:"m"`
	// "mod" arg (a name and a reason); "annpref" hide
	Arg  string `json:"arg"`
	Hide bool   `json:"hide"`
}
