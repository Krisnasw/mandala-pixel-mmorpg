// Package season pays a finished season's ladder rewards: the top of each ladder gets a letter with gold and
// items, once. Claiming the season and sending the letters share one transaction, so a crash in between
// pays everyone or nobody.
package season

import (
	"context"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
)

// Repos is what this usecase needs from storage; the postgres game repository fills it.
type Repos interface {
	ClaimSeason(ctx context.Context, season string, at time.Time) (bool, error)
	LadderTop(ctx context.Context, season, ladder string, me int64, limit int) ([]entities.RankRow, error)
	SendMail(ctx context.Context, m entities.Mail) error
}

// Store is filled by *persistence.Provider[Repos].
type Store interface {
	Transact(ctx context.Context, fn func(ctx context.Context, tx Repos) error) error
}

type UseCase struct {
	store Store
	now   func() time.Time
}

// New builds the usecase. now is injected so tests control time.
func New(s Store, now func() time.Time) *UseCase { return &UseCase{store: s, now: now} }

// Close mails the top `top` of each ladder their reward (letter has subject, body, gold and items; the
// recipient is filled in) and reports how many letters went out. A season already paid sends nothing.
func (uc *UseCase) Close(ctx context.Context, season string, ladders []string, top int,
	letter func(ladder string, rank int) entities.Mail) (sent int, err error) {
	at := uc.now()
	err = uc.store.Transact(ctx, func(ctx context.Context, tx Repos) error {
		sent = 0
		ok, err := tx.ClaimSeason(ctx, season, at)
		if err != nil || !ok {
			return err
		}
		for _, l := range ladders {
			rows, err := tx.LadderTop(ctx, season, l, 0, top)
			if err != nil {
				return err
			}
			for _, r := range rows {
				m := letter(l, int(r.Rank))
				m.ToID, m.CreatedAt = r.ID, at
				if err := tx.SendMail(ctx, m); err != nil {
					return err
				}
				sent++
			}
		}
		return nil
	})
	return sent, err
}
