package market

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
	domain "github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/market"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/pkg/fault"
)

// ListInput is a listing the seller's world already took out of the bag: Item is the stack listed (Qty is
// the amount) and Progress is the seller's progress without it.
type ListInput struct {
	Seller     int64
	SellerName string
	Item       item.Item
	Price      int64 // for the whole stack
	Hours      int
	Progress   entities.CharacterProgress
}

// List stores the listing and the seller's progress (item out of the bag) in one transaction. Rule
// violations are fault.Invalid with the client's own texts; the seller being at the limit is a conflict.
func (uc *UseCase) List(ctx context.Context, in ListInput) (Listing, error) {
	it := in.Item
	switch {
	case in.Seller == 0 || it.Qty < 1 || uc.rules.Name(it.Base) == "":
		return Listing{}, fault.Invalid("Item not found in your bag")
	case it.Bd != 0:
		return Listing{}, fault.Invalid("Bound items cannot be sold")
	case !domain.ValidHours(in.Hours):
		return Listing{}, fault.Invalid("Listings last 12, 24 or 48 hours")
	}
	if msg := uc.rules.CheckPrice(it, in.Price); msg != "" {
		return Listing{}, fault.Invalid(msg)
	}
	now := uc.now()
	it.UID = "" // the bag's uid means nothing on the market; buyers get a fresh one
	raw, err := json.Marshal(it)
	if err != nil {
		return Listing{}, err
	}
	var out entities.Listing
	err = uc.store.Transact(ctx, func(ctx context.Context, tx Repos) error {
		var err error
		out, err = tx.InsertListing(ctx, entities.Listing{SellerID: in.Seller, SellerName: in.SellerName, Base: it.Base,
			Rar: int16(it.Rar), Qty: int32(it.Qty), Item: raw, Price: in.Price, CreatedAt: now,
			ExpiresAt: now.Add(time.Duration(in.Hours) * time.Hour)}, domain.MaxListings)
		if err != nil {
			return err
		}
		return tx.SaveProgress(ctx, in.Seller, in.Progress, now)
	})
	if errors.Is(err, fault.ErrConflict) {
		return Listing{}, fault.Conflict(fmt.Sprintf("You can have at most %d listings", domain.MaxListings))
	}
	if err != nil {
		return Listing{}, err
	}
	return listingView(out, in.Seller)
}

// listingView decodes a stored listing for viewer; the item gets a uid of its own ("ah<id>") for the client's lists.
func listingView(l entities.Listing, viewer int64) (Listing, error) {
	it, err := decodeItem(l.Item)
	if err != nil {
		return Listing{}, fmt.Errorf("listing %d: %w", l.ID, err)
	}
	it.UID = "ah" + strconv.FormatInt(l.ID, 10)
	return Listing{ID: l.ID, Item: it, Price: l.Price, Seller: l.SellerName, Expires: l.ExpiresAt, Mine: l.SellerID == viewer}, nil
}
