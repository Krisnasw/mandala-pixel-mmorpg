// Package wire has the constructors more than one binary needs: they bind a usecase's repositories to
// the database and build it from plain values. No setting is read here.
package wire

import (
	"time"

	domain "github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/market"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/pkg/password"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/platform/persistence"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/platform/sqldb"
	accountrepo "github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/repositories/postgres/account"
	gamerepo "github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/repositories/postgres/game"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/usecase/auth"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/usecase/mail"
	marketuc "github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/usecase/market"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/usecase/trade"
)

// Auth builds the auth usecase on the account repository with a bcrypt hasher of the given cost.
func Auth(db *sqldb.DB, bcryptCost int) (*auth.UseCase, error) {
	h, err := password.NewBcrypt(bcryptCost)
	if err != nil {
		return nil, err
	}
	p, err := persistence.NewProvider(db, func(tx *sqldb.DB) auth.Repos { return accountrepo.New(tx) })
	if err != nil {
		return nil, err
	}
	return auth.New(p, h, time.Now), nil
}

// GameRepository is the game schema's repository on the pool (characters, progress).
func GameRepository(db *sqldb.DB) *gamerepo.Repository { return gamerepo.New(db) }

// Mail builds the mail usecase (letters that move items and gold) on the game repository.
func Mail(db *sqldb.DB) (*mail.UseCase, error) {
	p, err := persistence.NewProvider(db, func(tx *sqldb.DB) mail.Repos { return gamerepo.New(tx) })
	if err != nil {
		return nil, err
	}
	return mail.New(p, time.Now), nil
}

// Trade builds the trade usecase (both sides of a trade saved together) on the game repository.
func Trade(db *sqldb.DB) (*trade.UseCase, error) {
	p, err := persistence.NewProvider(db, func(tx *sqldb.DB) trade.Repos { return gamerepo.New(tx) })
	if err != nil {
		return nil, err
	}
	return trade.New(p, time.Now), nil
}

// Market builds the auction house usecase (listings, purchases, claims) on the game repository.
func Market(db *sqldb.DB, rules *domain.Rules) (*marketuc.UseCase, error) {
	p, err := persistence.NewProvider(db, func(tx *sqldb.DB) marketuc.Repos { return gamerepo.New(tx) })
	if err != nil {
		return nil, err
	}
	return marketuc.New(p, rules, time.Now), nil
}
