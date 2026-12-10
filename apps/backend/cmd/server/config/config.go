// Package config is the server's settings, read from the environment and checked at start, so a bad
// setting stops the binary instead of failing on the first request.
package config

import (
	"errors"
	"os"
	"strconv"
	"strings"
)

// DefaultDatabaseURL is the project-local cluster scripts/devdb.sh starts (trust auth, 127.0.0.1 only).
const DefaultDatabaseURL = "postgres://mythlore@127.0.0.1:5440/mythlore?sslmode=disable"

type Config struct {
	Addr        string   // ADDR, default :8081
	DatabaseURL string   // DATABASE_URL
	BcryptCost  int      // BCRYPT_COST, default 10
	Migrate     bool     // MIGRATE=0 skips applying migrations at start (default on)
	Admins      []string // MYTHLORE_ADMINS: comma-separated account names made admin at start
}

func Load() (Config, error) {
	c := Config{
		Addr:        env("ADDR", ":8081"),
		DatabaseURL: env("DATABASE_URL", DefaultDatabaseURL),
		Migrate:     env("MIGRATE", "1") != "0",
	}
	for _, n := range strings.Split(os.Getenv("MYTHLORE_ADMINS"), ",") {
		if n = strings.TrimSpace(n); n != "" {
			c.Admins = append(c.Admins, n)
		}
	}
	cost, err := strconv.Atoi(env("BCRYPT_COST", "10"))
	if err != nil {
		return c, errors.New("BCRYPT_COST must be a number")
	}
	c.BcryptCost = cost
	return c, c.Validate()
}

func (c Config) Validate() error {
	switch {
	case c.Addr == "":
		return errors.New("ADDR is empty")
	case c.DatabaseURL == "":
		return errors.New("DATABASE_URL is empty")
	case c.BcryptCost < 4 || c.BcryptCost > 14:
		return errors.New("BCRYPT_COST must be 4-14")
	}
	return nil
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
