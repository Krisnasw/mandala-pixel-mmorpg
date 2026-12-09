package market

import (
	"context"
	"math"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
	domain "github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/market"
)

// Fair is the price guide for one of it: the average of the last sales of the same base per unit, or three
// times the minimum price when nothing sold yet.
func (uc *UseCase) Fair(ctx context.Context, it item.Item) (Fair, error) {
	n, avg, err := uc.store.Repositories().RecentSales(ctx, it.Base, domain.FairSales)
	if err != nil {
		return Fair{}, err
	}
	one := it
	one.Qty = 1
	out := Fair{N: n, Floor: uc.rules.Floor(one), Ceiling: uc.rules.Ceiling(one), Rare: uc.rules.Rare(one)}
	out.Fair = 3 * out.Floor
	if n > 0 {
		out.Avg = int64(math.Round(avg))
		out.Fair = out.Avg
	}
	return out, nil
}
