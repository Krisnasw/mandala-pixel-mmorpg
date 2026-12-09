// Command server runs the MYTH LORE backend: HTTP API and realtime world on one port, data in SQLite.
//
//	go run ./cmd/server            # :8081, ./mythlore.db
//	ADDR=:9100 DB=/tmp/x.db go run ./cmd/server
package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/data"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/api"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/game"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/store"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/world"
)

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func main() {
	addr, dbPath := env("ADDR", ":8081"), env("DB", "mythlore.db")

	gd, err := game.Load(data.GameJSON)
	if err != nil {
		log.Fatal(err)
	}
	st, err := store.Open(dbPath)
	if err != nil {
		log.Fatalf("open %s: %v", dbPath, err)
	}
	defer st.Close()

	w := world.New(gd, st)
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() { w.Run(stop); close(done) }()

	srv := &http.Server{Addr: addr, Handler: api.New(st, w, gd), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		log.Printf("mythlore backend on %s (db %s, %d zones, %d monsters)", addr, dbPath, len(gd.Zones), len(gd.Monsters))
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatal(err)
		}
	}()

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	<-sig
	log.Print("shutting down: saving characters")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
	close(stop) // world saves every online character before Run returns
	<-done
}
