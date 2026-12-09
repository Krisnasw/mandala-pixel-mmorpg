package market

import (
	"context"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
)

// Repos is what this usecase needs from storage; the postgres game repository fills it.
type Repos interface {
	InsertListing(ctx context.Context, l entities.Listing, maxActive int) (entities.Listing, error)
	Listing(ctx context.Context, id int64) (entities.Listing, error)
	SellListing(ctx context.Context, id, buyer int64, buyerName string, price int64, at time.Time) (entities.Listing, error)
	CancelListing(ctx context.Context, id, seller int64, at time.Time) (entities.Listing, error)
	ExpireListings(ctx context.Context, at time.Time) (int, error)
	SearchListings(ctx context.Context, f entities.ListingFilter) ([]entities.Listing, int, error)
	ListingEvents(ctx context.Context, char int64, limit int) ([]entities.ListingEvent, error)
	RecentSales(ctx context.Context, base string, limit int) (int, float64, error)
	TaxTotals(ctx context.Context, pct int, since time.Time) (total, recent int64, err error)
	AddClaim(ctx context.Context, c entities.Claim) (entities.Claim, error)
	Claims(ctx context.Context, char int64) ([]entities.Claim, error)
	TakeClaims(ctx context.Context, char int64, ids []int64) ([]entities.Claim, error)
	SendMail(ctx context.Context, m entities.Mail) error
	SaveProgress(ctx context.Context, characterID int64, p entities.CharacterProgress, at time.Time) error
}

// Store is filled by *persistence.Provider[Repos]: Transact for operations that must commit together,
// Repositories for reads and single statements.
type Store interface {
	Transact(ctx context.Context, fn func(ctx context.Context, tx Repos) error) error
	Repositories() Repos
}
