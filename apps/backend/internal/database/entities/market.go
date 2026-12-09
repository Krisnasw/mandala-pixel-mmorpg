package entities

import (
	"encoding/json"
	"time"
)

// Listing is one row of game.market_listings.
type Listing struct {
	ID         int64           `db:"id"`
	SellerID   int64           `db:"seller_id"`
	SellerName string          `db:"seller_name"`
	BuyerID    *int64          `db:"buyer_id"`
	BuyerName  string          `db:"buyer_name"`
	Base       string          `db:"base"`
	Rar        int16           `db:"rar"`
	Qty        int32           `db:"qty"`
	Item       json.RawMessage `db:"item"`   // one item.Item, qty = Qty
	Price      int64           `db:"price"`  // for the whole stack
	Status     string          `db:"status"` // active, sold, cancelled, expired
	CreatedAt  time.Time       `db:"created_at"`
	ExpiresAt  time.Time       `db:"expires_at"`
	ClosedAt   *time.Time      `db:"closed_at"`
}

// ListingFilter selects active, unexpired listings.
type ListingFilter struct {
	SellerID int64    // 0: anyone's
	Bases    []string // nil: any base; empty: none
	MinRar   int
	Sort     string // price_asc, price_desc, newest, ending
	Limit    int
	Offset   int
	Now      time.Time
}

// Claim is one row of game.market_claims: gold or one item waiting for a character at a banker.
type Claim struct {
	ID          int64           `db:"id"`
	CharacterID int64           `db:"character_id"`
	Gold        int64           `db:"gold"`
	Item        json.RawMessage `db:"item"` // nil for a gold claim
	ListingID   *int64          `db:"listing_id"`
	CreatedAt   time.Time       `db:"created_at"`
}

// ListingEvent is a character's history row: a listing they sold (Seller) or a sale they bought.
type ListingEvent struct {
	ID     int64     `db:"id"`
	Base   string    `db:"base"`
	Rar    int16     `db:"rar"`
	Qty    int32     `db:"qty"`
	Price  int64     `db:"price"`
	Status string    `db:"status"`
	Seller bool      `db:"seller"`
	Other  string    `db:"other"` // the buyer (sold) or the seller (bought)
	At     time.Time `db:"happened_at"`
}
