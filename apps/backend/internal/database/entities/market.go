package entities

import (
	"encoding/json"
	"time"
)

type Auction struct {
	ID         int64           `db:"id"`
	SellerID   int64           `db:"seller_id"`
	SellerName string          `db:"seller_name"`
	Item       json.RawMessage `db:"item"`  // item.Item
	Price      int64           `db:"price"` // for the whole stack
	ExpiresAt  time.Time       `db:"expires_at"`
	CreatedAt  time.Time       `db:"created_at"`
}

type AuctionClaim struct {
	CharacterID int64           `db:"character_id"`
	Gold        int64           `db:"gold"`
	Items       json.RawMessage `db:"items"` // []item.Item
}

type AuctionSale struct {
	SellerID *int64          `db:"seller_id"`
	BuyerID  *int64          `db:"buyer_id"`
	Base     string          `db:"base"`
	Item     json.RawMessage `db:"item"`
	Price    int64           `db:"price"`
	At       time.Time       `db:"at"`
}

// Bank is a character's personal bank as stored in game.characters.
type Bank struct {
	Gold  int64
	Items json.RawMessage // []item.Item
	Log   json.RawMessage // newest first
}
