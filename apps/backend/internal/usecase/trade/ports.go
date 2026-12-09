package trade

import (
	"context"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
)

// Repos is what this usecase needs from storage; the postgres game repository fills it.
type Repos interface {
	SaveProgress(ctx context.Context, characterID int64, p entities.CharacterProgress, at time.Time) error
}

// Store is filled by *persistence.Provider[Repos].
type Store interface {
	Transact(ctx context.Context, fn func(ctx context.Context, tx Repos) error) error
}

// Side is one trader after the swap.
type Side struct {
	ID       int64
	Progress entities.CharacterProgress
}
