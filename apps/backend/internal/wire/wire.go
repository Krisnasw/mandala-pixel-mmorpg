// Package wire has the constructors more than one binary needs: they bind a usecase's repositories to
// the database and build it from plain values. No setting is read here.
package wire

import (
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/pkg/password"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/platform/persistence"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/platform/sqldb"
	accountrepo "github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/repositories/postgres/account"
	gamerepo "github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/repositories/postgres/game"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/usecase/auth"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/usecase/bank"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/usecase/guildbank"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/usecase/mail"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/usecase/market"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/usecase/mentor"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/usecase/moderation"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/usecase/season"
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

// modRepos is the account and game repositories as one: restoring a character and logging it commit together.
type modRepos struct {
	*accountRepo
	*gameRepo
}

type (
	accountRepo = accountrepo.Repository
	gameRepo    = gamerepo.Repository
)

// Moderation builds the moderation usecase (staff commands, audit log, ban state).
func Moderation(db *sqldb.DB) (*moderation.UseCase, error) {
	p, err := persistence.NewProvider(db, func(tx *sqldb.DB) moderation.Repos {
		return modRepos{accountrepo.New(tx), gamerepo.New(tx)}
	})
	if err != nil {
		return nil, err
	}
	return moderation.New(p, time.Now), nil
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

// Bank builds the bank usecase (bag and bank saved together).
func Bank(db *sqldb.DB) (*bank.UseCase, error) {
	p, err := persistence.NewProvider(db, func(tx *sqldb.DB) bank.Repos { return gamerepo.New(tx) })
	if err != nil {
		return nil, err
	}
	return bank.New(p, time.Now), nil
}

// Market builds the market usecase (listings, sales and claims saved with the bags they touch).
func Market(db *sqldb.DB) (*market.UseCase, error) {
	p, err := persistence.NewProvider(db, func(tx *sqldb.DB) market.Repos { return gamerepo.New(tx) })
	if err != nil {
		return nil, err
	}
	return market.New(p, time.Now), nil
}

// GuildBank builds the guild economy usecase (deposits and donations saved with the character who paid).
func GuildBank(db *sqldb.DB) (*guildbank.UseCase, error) {
	p, err := persistence.NewProvider(db, func(tx *sqldb.DB) guildbank.Repos { return gamerepo.New(tx) })
	if err != nil {
		return nil, err
	}
	return guildbank.New(p, time.Now), nil
}

// Mentor builds the mentor usecase (bonds, Mentor Points and the shop saved with the bag).
func Mentor(db *sqldb.DB) (*mentor.UseCase, error) {
	p, err := persistence.NewProvider(db, func(tx *sqldb.DB) mentor.Repos { return gamerepo.New(tx) })
	if err != nil {
		return nil, err
	}
	return mentor.New(p, time.Now), nil
}

// Season builds the season usecase (a finished season's ladder rewards, mailed once).
func Season(db *sqldb.DB) (*season.UseCase, error) {
	p, err := persistence.NewProvider(db, func(tx *sqldb.DB) season.Repos { return gamerepo.New(tx) })
	if err != nil {
		return nil, err
	}
	return season.New(p, time.Now), nil
}
