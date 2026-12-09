package market

import (
	"context"
	"errors"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/pkg/fault"
)

// Cancel closes the seller's active listing as cancelled and puts its item in the seller's claims, in one
// transaction (the claim is what keeps the item safe if the seller's bag is full or the write after fails).
// "Unknown listing" when it is not theirs or does not exist, "no longer available" when it already closed.
func (uc *UseCase) Cancel(ctx context.Context, seller, id int64) (Claim, error) {
	now := uc.now()
	var out Claim
	err := uc.store.Transact(ctx, func(ctx context.Context, tx Repos) error {
		l, err := tx.CancelListing(ctx, id, seller, now)
		if errors.Is(err, fault.ErrNotFound) {
			if cur, err := tx.Listing(ctx, id); err == nil && cur.SellerID == seller {
				return errGone
			}
			return fault.Invalid("Unknown listing")
		}
		if err != nil {
			return err
		}
		c, err := tx.AddClaim(ctx, entities.Claim{CharacterID: seller, Item: l.Item, ListingID: &l.ID, CreatedAt: now})
		if err != nil {
			return err
		}
		out, err = claimView(c)
		return err
	})
	return out, err
}
