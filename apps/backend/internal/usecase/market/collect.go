package market

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/pkg/fault"
)

// Claims lists everything waiting for the character (after closing the listings that ended).
func (uc *UseCase) Claims(ctx context.Context, char int64) ([]Claim, error) {
	if err := uc.sweep(ctx); err != nil {
		return nil, err
	}
	rows, err := uc.store.Repositories().Claims(ctx, char)
	if err != nil {
		return nil, err
	}
	out := make([]Claim, 0, len(rows))
	for _, r := range rows {
		v, err := claimView(r)
		if err != nil {
			return nil, fmt.Errorf("claim %d: %w", r.ID, err)
		}
		out = append(out, v)
	}
	return out, nil
}

// CollectInput is claims the world already added to the character in memory: Progress is the character's
// progress with their gold and items.
type CollectInput struct {
	Char     int64
	IDs      []int64
	Progress entities.CharacterProgress
}

// Collect deletes the claims and saves the character's progress in one transaction. The delete is the
// guard against paying twice: a claim somebody else already took matches nothing, the count comes up short,
// the whole transaction rolls back and the caller takes its additions back out.
func (uc *UseCase) Collect(ctx context.Context, in CollectInput) error {
	if in.Char == 0 || len(in.IDs) == 0 {
		return fault.Invalid("Nothing to collect")
	}
	return uc.store.Transact(ctx, func(ctx context.Context, tx Repos) error {
		got, err := tx.TakeClaims(ctx, in.Char, in.IDs)
		if err != nil {
			return err
		}
		if len(got) != len(in.IDs) {
			return fault.Conflict("Nothing to collect")
		}
		return tx.SaveProgress(ctx, in.Char, in.Progress, uc.now())
	})
}

// Refund puts gold and items back in a character's claims. The world uses it when a listing or purchase
// failed to commit after the player had already left, so what was taken from them is not lost.
func (uc *UseCase) Refund(ctx context.Context, char, gold int64, items []item.Item) error {
	now := uc.now()
	return uc.store.Transact(ctx, func(ctx context.Context, tx Repos) error {
		if gold > 0 {
			if _, err := tx.AddClaim(ctx, entities.Claim{CharacterID: char, Gold: gold, CreatedAt: now}); err != nil {
				return err
			}
		}
		for _, it := range items {
			it.UID = ""
			raw, err := json.Marshal(it)
			if err != nil {
				return err
			}
			if _, err := tx.AddClaim(ctx, entities.Claim{CharacterID: char, Item: raw, CreatedAt: now}); err != nil {
				return err
			}
		}
		return nil
	})
}
