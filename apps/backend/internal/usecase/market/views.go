package market

import (
	"encoding/json"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
	domain "github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/market"
)

// Query is one search of the auction house. Mine lists the caller's own active listings.
type Query struct {
	Mine   bool
	Text   string
	Cat    string
	MinRar int
	Sort   string
	Page   int
}

// Normalize clamps a client's query to what the search accepts, so it can be echoed back as it was run.
func (q Query) Normalize() Query {
	q.Text = domain.TrimText(q.Text)
	q.MinRar = max(0, min(6, q.MinRar))
	q.Page = max(0, min(100_000, q.Page))
	if !domain.ValidSort(q.Sort) {
		q.Sort = "price_asc"
	}
	if q.Mine {
		q.Text, q.Cat, q.MinRar = "", "", 0
	}
	return q
}

// DefaultQuery is what the client browses before the player types anything.
var DefaultQuery = Query{Sort: "price_asc"}

// Listing is an active listing as the client shows it.
type Listing struct {
	ID      int64
	Item    item.Item
	Price   int64
	Seller  string
	Expires time.Time
	Mine    bool
}

// Claims is what waits for a character at the banker.
type Claims struct {
	Gold  int64
	Items int
}

// Page is one page of a search with the caller's claims.
type Page struct {
	List   []Listing
	Total  int
	Page   int
	Claims Claims
}

// Claim is one thing to collect: gold, or one item.
type Claim struct {
	ID   int64
	Gold int64
	Item *item.Item
}

// HistoryRow is one line of the history tab.
type HistoryRow struct {
	ID     int64
	Base   string
	Rar    int
	Qty    int
	Sold   bool // the caller's own listing (true) or a purchase (false)
	Status string
	Other  string
	At     time.Time
	Price  int64
}

// Fair is the price guide for an item.
type Fair struct {
	Avg     int64 // average price per unit of recent sales, 0 with none
	N       int
	Fair    int64 // per unit
	Floor   int64
	Ceiling int64
	Rare    bool
}

// Stats is the tax panel: what the market has collected.
type Stats struct {
	Total int64
	Week  int64
}

// Sale is the outcome of a purchase.
type Sale struct {
	ListingID  int64
	SellerID   int64
	SellerName string
	Item       item.Item
	Price      int64
	Tax        int64
	Net        int64 // what the seller receives
	Claim      Claim // the item, waiting in the buyer's claims
}

func decodeItem(raw json.RawMessage) (item.Item, error) {
	var it item.Item
	err := json.Unmarshal(raw, &it)
	return it, err
}

func claimView(c entities.Claim) (Claim, error) {
	v := Claim{ID: c.ID, Gold: c.Gold}
	if len(c.Item) > 0 {
		it, err := decodeItem(c.Item)
		if err != nil {
			return v, err
		}
		v.Item = &it
	}
	return v, nil
}
