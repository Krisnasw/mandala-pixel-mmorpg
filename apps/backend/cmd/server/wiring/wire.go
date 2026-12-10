// Package wiring is the server's composition root: it opens the database, builds repository → usecase →
// handler in order, and runs the HTTP server and the world until the context ends.
package wiring

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math/rand/v2"
	"net/http"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/cmd/server/config"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/cmd/server/handler"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/data"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/dbmigrate"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/gamedata"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/platform/sqldb"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/usecase/character"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/wire"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/world"
)

const shutdownGrace = 5 * time.Second

// Run serves until ctx ends, then stops taking requests, saves every online character and closes the pool.
func Run(ctx context.Context, cfg config.Config) error {
	logger := log.Default()
	gd, err := gamedata.Load(data.GameJSON)
	if err != nil {
		return fmt.Errorf("game data: %w", err)
	}
	db, err := sqldb.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer db.Close()
	if cfg.Migrate {
		applied, err := dbmigrate.Up(ctx, db)
		if err != nil {
			return err
		}
		for _, m := range applied {
			logger.Printf("migrated %s", m)
		}
	}

	authUC, err := wire.Auth(db, cfg.BcryptCost)
	if err != nil {
		return err
	}
	modUC, err := wire.Moderation(db)
	if err != nil {
		return err
	}
	if len(cfg.Admins) > 0 {
		n, err := modUC.GrantAdmins(ctx, cfg.Admins)
		if err != nil {
			return err
		}
		logger.Printf("admins: %d of %d accounts granted", n, len(cfg.Admins))
	}
	gameRepo := wire.GameRepository(db)
	charUC := character.New(gameRepo, gd, time.Now)
	mailUC, err := wire.Mail(db)
	if err != nil {
		return err
	}
	tradeUC, err := wire.Trade(db)
	if err != nil {
		return err
	}
	marketUC, err := wire.Market(db)
	if err != nil {
		return err
	}
	bankUC, err := wire.Bank(db)
	if err != nil {
		return err
	}
	mentorUC, err := wire.Mentor(db)
	if err != nil {
		return err
	}
	guildBankUC, err := wire.GuildBank(db)
	if err != nil {
		return err
	}
	seasonUC, err := wire.Season(db)
	if err != nil {
		return err
	}
	w := world.New(world.Deps{Season: gameRepo, SeasonPay: seasonUC, Data: gd, Progress: gameRepo, Social: gameRepo, Guilds: gameRepo, Mail: mailUC,
		Trades: tradeUC, Market: marketUC, Bank: bankUC, GuildBank: guildBankUC, Mentor: mentorUC, Mod: modUC, Rift: gameRepo, State: gameRepo, Now: time.Now,
		Rand: rand.New(rand.NewPCG(rand.Uint64(), rand.Uint64())), Log: logger})

	if err := w.LoadGuilds(ctx); err != nil {
		return err
	}
	if err := w.LoadState(ctx); err != nil {
		return err
	}
	on, err := modUC.WorldEventsOn(ctx)
	if err != nil {
		return err
	}
	w.SetWorldEvents(on)
	if err := w.LoadMarket(ctx); err != nil {
		return err
	}

	if err := w.LoadTerritories(ctx); err != nil {
		return err
	}

	worldCtx, stopWorld := context.WithCancel(context.Background())
	worldDone := make(chan struct{})
	go func() { w.Run(worldCtx); close(worldDone) }()

	sockets, closeSockets := context.WithCancel(context.Background())
	defer closeSockets()
	srv := &http.Server{Addr: cfg.Addr, Handler: handler.New(sockets, authUC, charUC, modUC, w, logger).Routes(),
		ReadHeaderTimeout: 10 * time.Second}
	serveErr := make(chan error, 1)
	go func() {
		logger.Printf("mythlore backend on %s (%d zones, %d monsters)", cfg.Addr, len(gd.Zones), len(gd.Monsters))
		if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			serveErr <- err
		}
	}()

	select {
	case <-ctx.Done():
	case err = <-serveErr:
	}
	logger.Print("shutting down: saving characters")
	sctx, cancel := context.WithTimeout(context.Background(), shutdownGrace)
	defer cancel()
	_ = srv.Shutdown(sctx)
	closeSockets() // websockets are hijacked, so Shutdown does not end them
	stopWorld()    // the world saves every online character before Run returns
	<-worldDone
	return err
}
