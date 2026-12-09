package world

import (
	"context"
	"encoding/json"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
	marketuc "github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/usecase/market"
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
}

// trader commits both sides of a finished trade in one transaction (the trade usecase).
type trader interface {
	Settle(ctx context.Context, a, b tradeuc.Side) error
}

// mailer commits a letter's attachments together with the character's progress (the mail usecase).
type mailer interface {
	Send(ctx context.Context, m entities.Mail, sender entities.CharacterProgress) error
	Claim(ctx context.Context, to, id int64, recipient entities.CharacterProgress) error
}

// marketeer is the auction house (the market usecase): each call that moves gold or items commits the market
// rows and the character's progress together; the world calls it off the lock.
type marketeer interface {
	List(ctx context.Context, in marketuc.ListInput) (marketuc.Listing, error)
	Buy(ctx context.Context, in marketuc.BuyInput) (marketuc.Sale, error)
	Cancel(ctx context.Context, seller, id int64) (marketuc.Claim, error)
	Collect(ctx context.Context, in marketuc.CollectInput) error
	Refund(ctx context.Context, char, gold int64, items []item.Item) error
	Claims(ctx context.Context, char int64) ([]marketuc.Claim, error)
	Search(ctx context.Context, char int64, q marketuc.Query) (marketuc.Page, error)
	History(ctx context.Context, char int64) ([]marketuc.HistoryRow, error)
	Fair(ctx context.Context, it item.Item) (marketuc.Fair, error)
	Stats(ctx context.Context) (marketuc.Stats, error)
	Sweep(ctx context.Context) (int, error)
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
	ID         int64
	UUID       string
	Name       string
	Job        string
	Stage      int
	Level      int
	Appearance []byte // raw JSON, sent back to clients as-is
	Exp        int64
	Gold       int64
	Zone       string
	X, Y       float64
	HasPos     bool
	Inventory  []byte // JSON []item.Item
	Equipment  []byte // JSON map[slot]item.Item
	Discovered []byte // JSON []string of waypoint ids
	Build      []byte // JSON skill.Build
	Quests     []byte // JSON quest.State
	Rep        []byte // JSON map[faction]points
	Asc        []byte // JSON ascension state
	Life       []byte // JSON life state (professions, energy, food)
}

// marketQueryIn is the search a list, buy, cancel or collect asks to see the result of.
type marketQueryIn struct {
	Mine   bool   `json:"mine"`
	Text   string `json:"text"`
	Cat    string `json:"cat"`
	MinRar int    `json:"minRar"`
	Sort   string `json:"sort"`
	Page   int    `json:"page"`
}

// UnmarshalJSON reads "id" as an entity id or a string key, and "slot" as an equipment slot name or a
// rune slot number: the client uses both shapes.
func (in *Input) UnmarshalJSON(b []byte) error {
	type plain Input
	aux := struct {
		*plain
		ID   json.RawMessage `json:"id"`
		Slot json.RawMessage `json:"slot"`
	}{plain: (*plain)(in)}
	if err := json.Unmarshal(b, &aux); err != nil {
		return err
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

	NPC string `json:"npc"` // "quest" talk

	// "use" (skills)
	A    string  `json:"a"`
	TID  int64   `json:"tid"`
	AX   float64 `json:"ax"`
	AY   float64 `json:"ay"`
	Stat string  `json:"stat"` // "asc" mastery
	Name string  `json:"name"` // "asc" loadout save, "party" invite by name
	Mode string  `json:"mode"` // "party" loot mode
	Gold int64   `json:"gold"` // "trade" gold offered, "mail" gold sent

	// "guild"
	Tag      string          `json:"tag"`
	Emblem   json.RawMessage `json:"emblem"`
	Desc     string          `json:"desc"`
	Recruit  string          `json:"recruit"`
	MinLevel int             `json:"minLevel"`
	Rank     int             `json:"rank"`
	Accept   bool            `json:"accept"`
	Confirm  string          `json:"confirm"`

	// "inv" tinker, "life" cook and forge
	Make   string   `json:"make"`   // workshop recipe
	N      int      `json:"n"`      // workshop pieces
	Food   string   `json:"food"`   // cook: steak, soup, pie, juice or drink
	Tier   int      `json:"tier"`   // cook: 1..10
	Ilvl   int      `json:"ilvl"`   // forge: gear level
	Stats  []string `json:"stats"`  // forge: sub-stats in pick order
	Proofs int      `json:"proofs"` // forge: proofs offered

	// "eco" (the banker's auction house): search filters, list price and duration, and the query to echo back
	Cat    string         `json:"cat"`
	MinRar int            `json:"minRar"`
	Sort   string         `json:"sort"`
	Page   int            `json:"page"`
	Mine   bool           `json:"mine"`
	Price  int64          `json:"price"`
	Hours  int            `json:"hours"`
	Q      *marketQueryIn `json:"q"`

	// "mail" send (the recipient's name is "to", shared with "obj")
	Subject string   `json:"subject"`
	Body    string   `json:"body"`
	Items   []string `json:"items"` // bag uids, whole stacks
	El      *string  `json:"el"`    // "inv" buyrune, "rune" (null clears the slot)

	Cfg json.RawMessage `json:"cfg"` // "auto" settings, kept as the client sent them

	// "obj" teleport target, "mail" recipient
	To string `json:"to"`
}
