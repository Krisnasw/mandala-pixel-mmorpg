package character

import (
	"context"
	"encoding/json"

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

// Classes is the class catalog (the game data exported from the client).
type Classes interface {
	HasJob(id string) bool
	// StarterGear is a new character's bag and equipment as stored JSON.
	StarterGear(job string, weapon int) (inventory, equipment json.RawMessage, err error)
}
