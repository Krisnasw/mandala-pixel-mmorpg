// Command server runs the Mandala - Realm of Conquest backend: HTTP API and realtime world on one port, data in Postgres.
//
//	scripts/devdb.sh start && go run ./cmd/server     # :8081 against the local cluster on :5440
//	ADDR=:9100 DATABASE_URL=postgres://... go run ./cmd/server
package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/cmd/server/config"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/cmd/server/wiring"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := wiring.Run(ctx, cfg); err != nil {
		log.Fatal(err)
	}
}
