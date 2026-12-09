package character

import (
	"context"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
)

// repos is filled by the postgres game repository.
type repos interface {
	ListCharacters(ctx context.Context, accountID int64) ([]entities.Character, error)
	Character(ctx context.Context, accountID, id int64) (entities.Character, error)
	CountCharacters(ctx context.Context, accountID int64) (int, error)
	CreateCharacter(ctx context.Context, c entities.Character) (entities.Character, error)
	DeleteCharacter(ctx context.Context, accountID, id int64) error
}

// Classes reports which class ids exist (the game data exported from the client).
type Classes interface {
	HasJob(id string) bool
}
