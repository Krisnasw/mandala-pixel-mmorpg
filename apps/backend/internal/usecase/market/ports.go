package market

import (
	"context"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
)

// Repos is what this usecase needs from storage; the postgres game repository fills it.
type Repos interface {
	SaveProgress(ctx context.Context, characterID int64, p entities.CharacterProgress, at time.Time) error
	LoadMarket(ctx context.Context, sales int) ([]entities.Auction, []entities.AuctionClaim, []entities.AuctionSale, error)
	SaveAuction(ctx context.Context, a entities.Auction) error
	DeleteAuction(ctx context.Context, id int64) error
	SaveClaim(ctx context.Context, c entities.AuctionClaim) error
	AddSale(ctx context.Context, s entities.AuctionSale) error
}

// Store is filled by *persistence.Provider[Repos].
type Store interface {
	Transact(ctx context.Context, fn func(ctx context.Context, tx Repos) error) error
}

// Side is one character's progress after the change.
type Side struct {
	ID       int64
	Progress entities.CharacterProgress
}

// Change is everything one market action writes.
type Change struct {
	Progress []Side
	Save     *entities.Auction // a new listing
	Delete   int64             // a listing that ended (sold, cancelled, expired)
	Claims   []entities.AuctionClaim
	Sale     *entities.AuctionSale
}

// Snapshot is the market as stored.
type Snapshot struct {
	Auctions []entities.Auction
	Claims   []entities.AuctionClaim
	Sales    []entities.AuctionSale // oldest first
}
