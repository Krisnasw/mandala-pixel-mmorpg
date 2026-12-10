package game

import (
	"context"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/platform/sqldb"
)

// LoadState returns every persisted row of a kind ("party" or "run").
func (r *Repository) LoadState(ctx context.Context, kind string) ([]entities.StateRow, error) {
	return sqldb.All[entities.StateRow](ctx, r.db, `SELECT id, data FROM game.world_state WHERE kind = $1 ORDER BY id`, kind)
}

// SaveState writes one row, replacing the last version.
func (r *Repository) SaveState(ctx context.Context, kind string, id int64, data []byte) error {
	_, err := r.db.Exec(ctx,
		`INSERT INTO game.world_state (kind, id, data) VALUES ($1, $2, $3)
		 ON CONFLICT (kind, id) DO UPDATE SET data = EXCLUDED.data, updated_at = now()`, kind, id, data)
	return err
}

// DeleteState drops one row.
func (r *Repository) DeleteState(ctx context.Context, kind string, id int64) error {
	_, err := r.db.Exec(ctx, `DELETE FROM game.world_state WHERE kind = $1 AND id = $2`, kind, id)
	return err
}
