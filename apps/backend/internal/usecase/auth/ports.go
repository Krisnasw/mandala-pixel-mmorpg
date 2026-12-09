package auth

import (
	"context"
	"encoding/json"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
)

// Repos is what this usecase needs from storage; the postgres account repository fills it.
type Repos interface {
	CreateAccount(ctx context.Context, username string, passwordHash []byte, at time.Time) (entities.Account, error)
	AccountByUsername(ctx context.Context, username string) (entities.Account, error)
	AccountSettings(ctx context.Context, accountID int64) (json.RawMessage, error)
	SaveAccountSettings(ctx context.Context, accountID int64, settings json.RawMessage) error
	CreateSession(ctx context.Context, tokenHash string, accountID int64, at time.Time) error
	SessionAccountID(ctx context.Context, tokenHash string) (int64, error)
	DeleteSession(ctx context.Context, tokenHash string) error
}

// Store is filled by *persistence.Provider[Repos].
type Store interface {
	Transact(ctx context.Context, fn func(ctx context.Context, tx Repos) error) error
	Repositories() Repos
}

// PasswordHasher is implemented by an adapter (bcrypt in production, a fast fake in tests).
type PasswordHasher interface {
	Hash(password string) ([]byte, error)
	Compare(hash []byte, password string) bool
	// Dummy is a valid hash to compare against for unknown users, so they cost the same time.
	Dummy() []byte
}
