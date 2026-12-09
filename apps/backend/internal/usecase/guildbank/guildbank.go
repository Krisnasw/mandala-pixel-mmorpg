// Package guildbank commits what a guild's economy changes together with the character who paid for it: a
// deposit or donation saves the character's gold and the bank (or log) in one transaction, so a crash can't
// leave the gold gone and the bank unchanged, or the other way round.
package guildbank

import (
	"context"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/pkg/fault"
)

// LogKeep is how many lines of a guild's log are kept.
const LogKeep = 50

// Repos is what this usecase needs from storage; the postgres game repository fills it.
type Repos interface {
	SaveProgress(ctx context.Context, characterID int64, p entities.CharacterProgress, at time.Time) error
	AddGuildBank(ctx context.Context, id, delta int64) error
	SaveGuildEconomy(ctx context.Context, g entities.Guild) error
	AddGuildLog(ctx context.Context, l entities.GuildLog, keep int) error
}

// Store is filled by *persistence.Provider[Repos].
type Store interface {
	Transact(ctx context.Context, fn func(ctx context.Context, tx Repos) error) error
}

// Side is one character's progress after the change.
type Side struct {
	ID       int64
	Progress entities.CharacterProgress
}

// Change is everything one guild economy action writes.
type Change struct {
	Progress *Side           // the character who paid or was paid
	GuildID  int64           // the guild Bank, Eco and Log belong to
	Bank     int64           // added to the bank (negative spends)
	Eco      *entities.Guild // tier, level, exp and buildings, written whole
	Log      string          // a line for the guild log
}

type UseCase struct {
	store Store
	now   func() time.Time
}

// New builds the usecase. now is injected so tests control time.
func New(s Store, now func() time.Time) *UseCase { return &UseCase{store: s, now: now} }

// Commit writes a change in one transaction: all of it or none of it.
func (uc *UseCase) Commit(ctx context.Context, c Change) error {
	if c.Progress == nil && c.Bank == 0 && c.Eco == nil && c.Log == "" {
		return fault.Invalid("Empty guild change")
	}
	at := uc.now()
	return uc.store.Transact(ctx, func(ctx context.Context, tx Repos) error {
		if c.Progress != nil {
			if err := tx.SaveProgress(ctx, c.Progress.ID, c.Progress.Progress, at); err != nil {
				return err
			}
		}
		if c.Bank != 0 {
			if err := tx.AddGuildBank(ctx, c.GuildID, c.Bank); err != nil {
				return err
			}
		}
		if c.Eco != nil {
			if err := tx.SaveGuildEconomy(ctx, *c.Eco); err != nil {
				return err
			}
		}
		if c.Log != "" {
			return tx.AddGuildLog(ctx, entities.GuildLog{GuildID: c.GuildID, Text: c.Log, At: at}, LogKeep)
		}
		return nil
	})
}
