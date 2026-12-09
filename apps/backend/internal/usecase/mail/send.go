package mail

import (
	"context"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/pkg/fault"
)

// Send stores a letter and its sender's progress (attachments, gold and postage already taken out) in
// one transaction.
func (uc *UseCase) Send(ctx context.Context, m entities.Mail, sender entities.CharacterProgress) error {
	if m.FromID == nil || m.ToID == 0 || m.Gold < 0 {
		return fault.Invalid("Bad letter")
	}
	from := *m.FromID
	return uc.store.Transact(ctx, func(ctx context.Context, tx Repos) error {
		if err := tx.SendMail(ctx, m); err != nil {
			return err
		}
		return tx.SaveProgress(ctx, from, sender, uc.now())
	})
}
