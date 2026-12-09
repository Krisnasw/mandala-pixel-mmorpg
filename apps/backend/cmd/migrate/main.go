// Command migrate applies pending database migrations and exits (the server also does this at start
// unless MIGRATE=0).
//
//	DATABASE_URL=postgres://... go run ./cmd/migrate
package main

import (
	"context"
	"log"
	"os"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/dbmigrate"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/platform/sqldb"
)

const defaultURL = "postgres://mythlore@127.0.0.1:5440/mythlore?sslmode=disable"

func main() {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		url = defaultURL
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	db, err := sqldb.Open(ctx, url)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	applied, err := dbmigrate.Up(ctx, db)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("applied %d migration(s) %v", len(applied), applied)
}
