package market

import "context"

// Sweep closes the listings that ran out and moves their items to the sellers' claims. It is safe to call
// at any time and from any number of places: one statement does both, and a listing is closed once.
func (uc *UseCase) Sweep(ctx context.Context) (int, error) {
	return uc.store.Repositories().ExpireListings(ctx, uc.now())
}

// sweep is the lazy form: every read that shows claims or listings first closes what ended.
func (uc *UseCase) sweep(ctx context.Context) error {
	_, err := uc.Sweep(ctx)
	return err
}
