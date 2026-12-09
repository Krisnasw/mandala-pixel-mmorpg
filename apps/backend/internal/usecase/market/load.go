package market

import "context"

// Load reads every listing and claim and the newest sales.
func (uc *UseCase) Load(ctx context.Context, sales int) (Snapshot, error) {
	var s Snapshot
	err := uc.store.Transact(ctx, func(ctx context.Context, tx Repos) error {
		var err error
		s.Auctions, s.Claims, s.Sales, err = tx.LoadMarket(ctx, sales)
		return err
	})
	return s, err
}
