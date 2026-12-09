package game

import (
	"context"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/platform/sqldb"
)

// LoadMarket returns every listing and claim, and the newest sales (for prices and history).
func (r *Repository) LoadMarket(ctx context.Context, sales int) ([]entities.Auction, []entities.AuctionClaim, []entities.AuctionSale, error) {
	as, err := sqldb.All[entities.Auction](ctx, r.db,
		`SELECT id, seller_id, seller_name, item, price, expires_at, created_at FROM game.auctions ORDER BY id`)
	if err != nil {
		return nil, nil, nil, err
	}
	cs, err := sqldb.All[entities.AuctionClaim](ctx, r.db, `SELECT character_id, gold, items FROM game.auction_claims`)
	if err != nil {
		return nil, nil, nil, err
	}
	ss, err := sqldb.All[entities.AuctionSale](ctx, r.db,
		`SELECT seller_id, buyer_id, base, item, price, at FROM
		 (SELECT * FROM game.auction_sales ORDER BY at DESC, id DESC LIMIT $1) s ORDER BY at, id`, sales)
	return as, cs, ss, err
}

func (r *Repository) SaveAuction(ctx context.Context, a entities.Auction) error {
	_, err := r.db.Exec(ctx,
		`INSERT INTO game.auctions (id, seller_id, seller_name, item, price, expires_at, created_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		a.ID, a.SellerID, a.SellerName, a.Item, a.Price, a.ExpiresAt, a.CreatedAt)
	return err
}

func (r *Repository) DeleteAuction(ctx context.Context, id int64) error {
	_, err := r.db.Exec(ctx, `DELETE FROM game.auctions WHERE id = $1`, id)
	return err
}

// SaveClaim stores what a character has waiting; nothing waiting deletes the row.
func (r *Repository) SaveClaim(ctx context.Context, c entities.AuctionClaim) error {
	items := jsonOr(c.Items, "[]")
	if c.Gold == 0 && string(items) == "[]" {
		_, err := r.db.Exec(ctx, `DELETE FROM game.auction_claims WHERE character_id = $1`, c.CharacterID)
		return err
	}
	_, err := r.db.Exec(ctx,
		`INSERT INTO game.auction_claims (character_id, gold, items) VALUES ($1, $2, $3)
		 ON CONFLICT (character_id) DO UPDATE SET gold = $2, items = $3`, c.CharacterID, c.Gold, items)
	return err
}

func (r *Repository) AddSale(ctx context.Context, s entities.AuctionSale) error {
	_, err := r.db.Exec(ctx,
		`INSERT INTO game.auction_sales (seller_id, buyer_id, base, item, price, at) VALUES ($1, $2, $3, $4, $5, $6)`,
		s.SellerID, s.BuyerID, s.Base, s.Item, s.Price, s.At)
	return err
}
