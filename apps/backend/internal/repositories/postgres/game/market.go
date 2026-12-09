package game

import (
	"context"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/pkg/fault"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/platform/sqldb"
)

const listingCols = `id, seller_id, seller_name, buyer_id, buyer_name, base, rar, qty, item, price, status, created_at, expires_at, closed_at`

const claimCols = `id, character_id, gold, item, listing_id, created_at`

// InsertListing stores a new active listing unless the seller already has maxActive. The seller's row is
// locked first, so two listings made at once cannot both pass the count; the lock lasts to the end of the
// caller's transaction. fault.ErrConflict when the seller is at the limit.
func (r *Repository) InsertListing(ctx context.Context, l entities.Listing, maxActive int) (entities.Listing, error) {
	if _, err := sqldb.Scalar[int64](ctx, r.db, `SELECT id FROM game.characters WHERE id = $1 FOR UPDATE`, l.SellerID); err != nil {
		return l, notFound(err)
	}
	out, err := sqldb.One[entities.Listing](ctx, r.db,
		`INSERT INTO game.market_listings (seller_id, seller_name, base, rar, qty, item, price, created_at, expires_at)
		 SELECT $1, $2, $3, $4, $5, $6, $7, $8, $9
		 WHERE (SELECT count(*) FROM game.market_listings WHERE seller_id = $1 AND status = 'active') < $10
		 RETURNING `+listingCols,
		l.SellerID, l.SellerName, l.Base, l.Rar, l.Qty, l.Item, l.Price, l.CreatedAt, l.ExpiresAt, maxActive)
	if err = notFound(err); err == fault.ErrNotFound {
		return l, fault.ErrConflict // no row inserted: the seller is at the limit
	}
	return out, err
}

func (r *Repository) Listing(ctx context.Context, id int64) (entities.Listing, error) {
	l, err := sqldb.One[entities.Listing](ctx, r.db, `SELECT `+listingCols+` FROM game.market_listings WHERE id = $1`, id)
	return l, notFound(err)
}

// SellListing closes an active, unexpired listing as sold to buyer, only if it still costs price and the
// buyer is not its seller. The conditional update is the arbiter between buyers: a second one waits for the
// first's transaction, then no longer matches. fault.ErrNotFound when it did not match.
func (r *Repository) SellListing(ctx context.Context, id, buyer int64, buyerName string, price int64, at time.Time) (entities.Listing, error) {
	l, err := sqldb.One[entities.Listing](ctx, r.db,
		`UPDATE game.market_listings SET status = 'sold', buyer_id = $2, buyer_name = $3, closed_at = $5
		 WHERE id = $1 AND status = 'active' AND price = $4 AND expires_at > $5 AND seller_id <> $2
		 RETURNING `+listingCols, id, buyer, buyerName, price, at)
	return l, notFound(err)
}

// CancelListing closes an active listing of seller as cancelled. fault.ErrNotFound when it did not match.
func (r *Repository) CancelListing(ctx context.Context, id, seller int64, at time.Time) (entities.Listing, error) {
	l, err := sqldb.One[entities.Listing](ctx, r.db,
		`UPDATE game.market_listings SET status = 'cancelled', closed_at = $3
		 WHERE id = $1 AND seller_id = $2 AND status = 'active'
		 RETURNING `+listingCols, id, seller, at)
	return l, notFound(err)
}

// ExpireListings closes every active listing past its end and puts its item in the seller's claims, in one
// statement. It returns how many it closed.
func (r *Repository) ExpireListings(ctx context.Context, at time.Time) (int, error) {
	tag, err := r.db.Exec(ctx,
		`WITH due AS (
		   UPDATE game.market_listings SET status = 'expired', closed_at = $1
		   WHERE status = 'active' AND expires_at <= $1
		   RETURNING id, seller_id, item)
		 INSERT INTO game.market_claims (character_id, item, listing_id, created_at)
		 SELECT seller_id, item, id, $1 FROM due`, at)
	return int(tag.RowsAffected()), err
}

// SearchListings pages active, unexpired listings and counts all that match.
func (r *Repository) SearchListings(ctx context.Context, f entities.ListingFilter) ([]entities.Listing, int, error) {
	order := map[string]string{
		"price_asc":  "price ASC, id ASC",
		"price_desc": "price DESC, id ASC",
		"newest":     "id DESC",
		"ending":     "expires_at ASC, id ASC",
	}[f.Sort]
	if order == "" {
		order = "price ASC, id ASC"
	}
	const where = ` FROM game.market_listings
		 WHERE status = 'active' AND expires_at > $1 AND ($2::bigint = 0 OR seller_id = $2)
		   AND ($3::text[] IS NULL OR base = ANY($3)) AND rar >= $4`
	total, err := sqldb.Scalar[int](ctx, r.db, `SELECT count(*)`+where, f.Now, f.SellerID, f.Bases, f.MinRar)
	if err != nil {
		return nil, 0, err
	}
	list, err := sqldb.All[entities.Listing](ctx, r.db,
		`SELECT `+listingCols+where+` ORDER BY `+order+` LIMIT $5 OFFSET $6`,
		f.Now, f.SellerID, f.Bases, f.MinRar, f.Limit, f.Offset)
	return list, total, err
}

// ListingEvents is a character's newest listings as seller and purchases as buyer, newest first.
func (r *Repository) ListingEvents(ctx context.Context, char int64, limit int) ([]entities.ListingEvent, error) {
	return sqldb.All[entities.ListingEvent](ctx, r.db,
		`(SELECT id, base, rar, qty, price, status, true AS seller,
		         CASE WHEN status = 'sold' THEN buyer_name ELSE '' END AS other,
		         COALESCE(closed_at, created_at) AS happened_at
		    FROM game.market_listings WHERE seller_id = $1)
		 UNION ALL
		 (SELECT id, base, rar, qty, price, status, false, seller_name, closed_at
		    FROM game.market_listings WHERE buyer_id = $1 AND status = 'sold')
		 ORDER BY happened_at DESC, id DESC LIMIT $2`, char, limit)
}

// RecentSales is how many of the newest limit sales of a base there are and their average price per unit.
func (r *Repository) RecentSales(ctx context.Context, base string, limit int) (int, float64, error) {
	var n int
	var avg float64
	err := r.db.QueryRow(ctx,
		`SELECT count(*)::int, COALESCE(avg(price::float8 / qty), 0)::float8
		 FROM (SELECT price, qty FROM game.market_listings WHERE base = $1 AND status = 'sold'
		       ORDER BY closed_at DESC, id DESC LIMIT $2) s`, base, limit).Scan(&n, &avg)
	return n, avg, err
}

// TaxTotals is the market tax paid on every sale and on those closed since the given time.
func (r *Repository) TaxTotals(ctx context.Context, pct int, since time.Time) (total, recent int64, err error) {
	err = r.db.QueryRow(ctx,
		`SELECT COALESCE(sum(price * $1 / 100), 0)::bigint,
		        COALESCE(sum(price * $1 / 100) FILTER (WHERE closed_at >= $2), 0)::bigint
		 FROM game.market_listings WHERE status = 'sold'`, pct, since).Scan(&total, &recent)
	return total, recent, err
}

// AddClaim stores gold or an item for a character to collect.
func (r *Repository) AddClaim(ctx context.Context, c entities.Claim) (entities.Claim, error) {
	var item any
	if len(c.Item) > 0 {
		item = []byte(c.Item)
	}
	return sqldb.One[entities.Claim](ctx, r.db,
		`INSERT INTO game.market_claims (character_id, gold, item, listing_id, created_at)
		 VALUES ($1, $2, $3, $4, $5) RETURNING `+claimCols, c.CharacterID, c.Gold, item, c.ListingID, c.CreatedAt)
}

// Claims lists what a character can collect, oldest first.
func (r *Repository) Claims(ctx context.Context, char int64) ([]entities.Claim, error) {
	return sqldb.All[entities.Claim](ctx, r.db,
		`SELECT `+claimCols+` FROM game.market_claims WHERE character_id = $1 ORDER BY id`, char)
}

// TakeClaims deletes the character's claims with these ids and returns them. A claim someone already took
// is simply missing from the result, so the same claim is never handed out twice; callers compare counts.
func (r *Repository) TakeClaims(ctx context.Context, char int64, ids []int64) ([]entities.Claim, error) {
	return sqldb.All[entities.Claim](ctx, r.db,
		`DELETE FROM game.market_claims WHERE character_id = $1 AND id = ANY($2) RETURNING `+claimCols, char, ids)
}
