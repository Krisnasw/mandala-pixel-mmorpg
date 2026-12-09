package market

import (
	"context"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/pkg/fault"
)

// Commit writes a change in one transaction: all of it or none of it.
func (uc *UseCase) Commit(ctx context.Context, c Change) error {
	if c.Save == nil && c.Delete == 0 && len(c.Claims) == 0 && c.Sale == nil && len(c.Progress) == 0 {
		return fault.Invalid("Empty market change")
	}
	at := uc.now()
	return uc.store.Transact(ctx, func(ctx context.Context, tx Repos) error {
		for _, s := range c.Progress {
			if err := tx.SaveProgress(ctx, s.ID, s.Progress, at); err != nil {
				return err
			}
		}
		if c.Save != nil {
			if err := tx.SaveAuction(ctx, *c.Save); err != nil {
				return err
			}
		}
		if c.Delete != 0 {
			if err := tx.DeleteAuction(ctx, c.Delete); err != nil {
				return err
			}
		}
		for _, cl := range c.Claims {
			if err := tx.SaveClaim(ctx, cl); err != nil {
				return err
			}
		}
		if c.Sale != nil {
			return tx.AddSale(ctx, *c.Sale)
		}
		return nil
	})
}
