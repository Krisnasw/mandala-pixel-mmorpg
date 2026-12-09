package market

import (
	"context"
	"errors"
	"fmt"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
	domain "github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/market"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/pkg/fault"
)

var errGone = fault.Invalid("That listing is no longer available")

// BuyInput is a purchase the buyer's world already paid for in memory: Progress is the buyer's progress
// with Price taken out of their gold.
type BuyInput struct {
	Buyer     int64
	BuyerName string
	ListingID int64
	Price     int64
	Progress  entities.CharacterProgress
}

// Buy closes the listing as sold (only if it is still active, unexpired, not the buyer's own and still
// costs Price), queues the seller's gold and the buyer's item as claims, writes the seller's letter, and
// saves the buyer's progress, all in one transaction. The listing row is the arbiter between buyers: of
// two racing for it exactly one matches, the other gets "That listing is no longer available" and
// nothing of theirs is saved. The item waits in the buyer's claims; the world then collects it into the
// bag, or leaves it there when the bag is full.
func (uc *UseCase) Buy(ctx context.Context, in BuyInput) (Sale, error) {
	if in.Buyer == 0 || in.ListingID == 0 || in.Price < 1 {
		return Sale{}, errGone
	}
	now := uc.now()
	var sale Sale
	err := uc.store.Transact(ctx, func(ctx context.Context, tx Repos) error {
		l, err := tx.SellListing(ctx, in.ListingID, in.Buyer, in.BuyerName, in.Price, now)
		if errors.Is(err, fault.ErrNotFound) {
			return errGone
		}
		if err != nil {
			return err
		}
		it, err := decodeItem(l.Item)
		if err != nil {
			return fmt.Errorf("listing %d: %w", l.ID, err)
		}
		tax := domain.Tax(l.Price)
		net := l.Price - tax
		if _, err := tx.AddClaim(ctx, entities.Claim{CharacterID: l.SellerID, Gold: net, ListingID: &l.ID, CreatedAt: now}); err != nil {
			return err
		}
		c, err := tx.AddClaim(ctx, entities.Claim{CharacterID: in.Buyer, Item: l.Item, ListingID: &l.ID, CreatedAt: now})
		if err != nil {
			return err
		}
		label := uc.rules.Label(it)
		pct := domain.TaxPct
		letter := entities.Mail{ToID: l.SellerID, FromName: "Auction House", Subject: "Sold: " + label,
			Body: fmt.Sprintf("%s bought your %s for %d gold. Market tax (%d%%): %d gold. You receive %d gold: collect it at any banker.",
				in.BuyerName, label, l.Price, pct, tax, net),
			CreatedAt: now}
		if err := tx.SendMail(ctx, letter); err != nil {
			return err
		}
		if err := tx.SaveProgress(ctx, in.Buyer, in.Progress, now); err != nil {
			return err
		}
		cv, err := claimView(c)
		if err != nil {
			return err
		}
		sale = Sale{ListingID: l.ID, SellerID: l.SellerID, SellerName: l.SellerName, Item: it, Price: l.Price, Tax: tax, Net: net, Claim: cv}
		return nil
	})
	return sale, err
}
