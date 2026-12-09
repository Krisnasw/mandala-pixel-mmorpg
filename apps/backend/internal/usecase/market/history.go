package market

import (
	"context"

	domain "github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/market"
)

// History is the character's newest listings and purchases, newest first.
func (uc *UseCase) History(ctx context.Context, char int64) ([]HistoryRow, error) {
	if err := uc.sweep(ctx); err != nil {
		return nil, err
	}
	rows, err := uc.store.Repositories().ListingEvents(ctx, char, domain.HistoryRows)
	if err != nil {
		return nil, err
	}
	out := make([]HistoryRow, 0, len(rows))
	for _, r := range rows {
		out = append(out, HistoryRow{ID: r.ID, Base: r.Base, Rar: int(r.Rar), Qty: int(r.Qty), Sold: r.Seller, Status: r.Status,
			Other: r.Other, At: r.At, Price: r.Price})
	}
	return out, nil
}
