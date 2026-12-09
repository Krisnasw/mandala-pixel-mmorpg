package entities

import (
	"encoding/json"
	"time"
)

// CharacterRef is a character found by name.
type CharacterRef struct {
	ID   int64  `db:"id"`
	Name string `db:"name"`
}

// Friend is the other side of a friendship or a pending request, seen from one character.
type Friend struct {
	ID       int64  `db:"id"`
	Name     string `db:"name"`
	Level    int    `db:"level"`
	Job      string `db:"job"`
	Incoming bool   `db:"incoming"` // they asked
	Accepted bool   `db:"accepted"`
}

// Mail is one letter; gold and items are attached until claimed.
type Mail struct {
	ID        int64           `db:"id"`
	ToID      int64           `db:"to_id"`
	FromID    *int64          `db:"from_id"`
	FromName  string          `db:"from_name"`
	Subject   string          `db:"subject"`
	Body      string          `db:"body"`
	Gold      int64           `db:"gold"`
	Items     json.RawMessage `db:"items"` // []item.Item
	Read      bool            `db:"read"`
	Claimed   bool            `db:"claimed"`
	CreatedAt time.Time       `db:"created_at"`
}
