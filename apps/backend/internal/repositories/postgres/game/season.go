package game

import (
	"context"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/platform/sqldb"
)

// LadderScore adds n to a character's score on a ladder this season, or raises it to n when max.
func (r *Repository) LadderScore(ctx context.Context, season, ladder string, id, n int64, max bool) error {
	set := `ladder_scores.score + excluded.score`
	if max {
		set = `greatest(ladder_scores.score, excluded.score)`
	}
	_, err := r.db.Exec(ctx,
		`INSERT INTO game.ladder_scores (season, ladder, character_id, score) VALUES ($1, $2, $3, $4)
		 ON CONFLICT (season, ladder, character_id) DO UPDATE SET score = `+set, season, ladder, id, n)
	return err
}

// LadderTop lists a ladder's best scores, plus the row of character me wherever it stands (V is the score).
func (r *Repository) LadderTop(ctx context.Context, season, ladder string, me int64, limit int) ([]entities.RankRow, error) {
	return sqldb.All[entities.RankRow](ctx, r.db,
		`SELECT * FROM (SELECT c.id, c.name, c.job, c.stage, s.score AS v, 0::bigint AS v2,
		   row_number() OVER (ORDER BY s.score DESC, s.character_id) AS rk, count(*) OVER () AS total
		 FROM game.ladder_scores s JOIN game.characters c ON c.id = s.character_id
		 WHERE s.season = $1 AND s.ladder = $2) r WHERE rk <= $3 OR id = $4 ORDER BY rk`, season, ladder, limit, me)
}

// ClaimSeason marks a season paid; false when it already was, so its rewards go out once.
func (r *Repository) ClaimSeason(ctx context.Context, season string, at time.Time) (bool, error) {
	tag, err := r.db.Exec(ctx,
		`INSERT INTO game.ladder_paid (season, paid_at) VALUES ($1, $2) ON CONFLICT DO NOTHING`, season, at)
	return err == nil && tag.RowsAffected() > 0, err
}

func (r *Repository) Territories(ctx context.Context) ([]entities.Territory, error) {
	return sqldb.All[entities.Territory](ctx, r.db, `SELECT zone, guild_id, since, streak FROM game.territories`)
}

func (r *Repository) SaveTerritory(ctx context.Context, t entities.Territory) error {
	_, err := r.db.Exec(ctx,
		`INSERT INTO game.territories (zone, guild_id, since, streak) VALUES ($1, $2, $3, $4)
		 ON CONFLICT (zone) DO UPDATE SET guild_id = $2, since = $3, streak = $4`, t.Zone, t.GuildID, t.Since, t.Streak)
	return err
}
