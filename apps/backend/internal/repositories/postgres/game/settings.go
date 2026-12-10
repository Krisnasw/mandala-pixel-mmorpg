package game

import (
	"context"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/platform/sqldb"
)

type settingRow struct {
	Value string `db:"value"`
}

// Setting returns a server-wide switch, "" when it was never set.
func (r *Repository) Setting(ctx context.Context, key string) (string, error) {
	rows, err := sqldb.All[settingRow](ctx, r.db, `SELECT value FROM game.settings WHERE key = $1`, key)
	if err != nil || len(rows) == 0 {
		return "", err
	}
	return rows[0].Value, nil
}

// SetSetting writes a server-wide switch.
func (r *Repository) SetSetting(ctx context.Context, key, value string) error {
	_, err := r.db.Exec(ctx, `INSERT INTO game.settings (key, value) VALUES ($1, $2)
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`, key, value)
	return err
}
