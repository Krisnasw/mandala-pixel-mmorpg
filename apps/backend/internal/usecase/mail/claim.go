package mail

import (
	"context"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
)

// Claim marks a letter's attachments taken and saves the recipient's progress (the attachments already
// added) in one transaction. fault.ErrNotFound when there is nothing left to claim; nothing is saved then.
func (uc *UseCase) Claim(ctx context.Context, to, id int64, recipient entities.CharacterProgress) error {
	return uc.store.Transact(ctx, func(ctx context.Context, tx Repos) error {
		if _, err := tx.ClaimMail(ctx, to, id); err != nil {
			return err
		}
		return tx.SaveProgress(ctx, to, recipient, uc.now())
	})
}
