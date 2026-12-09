package trade

import (
	"context"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/pkg/fault"
)

// Settle saves both traders in one transaction.
func (uc *UseCase) Settle(ctx context.Context, a, b Side) error {
	if a.ID == 0 || b.ID == 0 || a.ID == b.ID {
		return fault.Invalid("Bad trade")
	}
	at := uc.now()
	return uc.store.Transact(ctx, func(ctx context.Context, tx Repos) error {
		if err := tx.SaveProgress(ctx, a.ID, a.Progress, at); err != nil {
			return err
		}
		return tx.SaveProgress(ctx, b.ID, b.Progress, at)
	})
}
