package market

import (
	"context"
	"time"

	domain "github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/market"
)

// Stats is the tax collected on all sales and on those of the last seven days.
func (uc *UseCase) Stats(ctx context.Context) (Stats, error) {
	total, week, err := uc.store.Repositories().TaxTotals(ctx, domain.TaxPct, uc.now().Add(-7*24*time.Hour))
	return Stats{Total: total, Week: week}, err
}
