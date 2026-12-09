// Package bank stores a move between a character's bag and its bank: the bag, gold and bank rows commit in
// one transaction, so a crash can't leave an item or gold in both places or in neither.
package bank

import (
	"context"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/pkg/fault"
)

// Repos is what this usecase needs from storage; the postgres game repository fills it.
type Repos interface {
	SaveProgress(ctx context.Context, characterID int64, p entities.CharacterProgress, at time.Time) error
	SaveBank(ctx context.Context, characterID int64, b entities.Bank) error
}

// Store is filled by *persistence.Provider[Repos].
type Store interface {
	Transact(ctx context.Context, fn func(ctx context.Context, tx Repos) error) error
}

// Change is a character's progress and bank after one move.
type Change struct {
	ID       int64
	Progress entities.CharacterProgress
	Bank     entities.Bank
}

type UseCase struct {
	store Store
	now   func() time.Time
}

// New builds the usecase. now is injected so tests control time.
func New(s Store, now func() time.Time) *UseCase { return &UseCase{store: s, now: now} }

// Commit writes the change in one transaction: all of it or none of it.
func (uc *UseCase) Commit(ctx context.Context, c Change) error {
	if c.ID == 0 {
		return fault.Invalid("Empty bank change")
	}
	at := uc.now()
	return uc.store.Transact(ctx, func(ctx context.Context, tx Repos) error {
		if err := tx.SaveProgress(ctx, c.ID, c.Progress, at); err != nil {
			return err
		}
		return tx.SaveBank(ctx, c.ID, c.Bank)
	})
}
