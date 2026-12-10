package game

import (
	"context"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/platform/sqldb"
)

// RiftRecord keeps a character's best climb of a week: a higher floor wins, then the faster one.
func (r *Repository) RiftRecord(ctx context.Context, week, id int64, floor, secs, party int) error {
	_, err := r.db.Exec(ctx,
		`INSERT INTO game.rift_scores (week, character_id, floor, secs, party) VALUES ($1, $2, $3, $4, $5)
		 ON CONFLICT (week, character_id) DO UPDATE SET floor = EXCLUDED.floor, secs = EXCLUDED.secs, party = EXCLUDED.party
		 WHERE EXCLUDED.floor > game.rift_scores.floor
		    OR (EXCLUDED.floor = game.rift_scores.floor AND EXCLUDED.secs < game.rift_scores.secs)`,
		week, id, floor, secs, party)
	return err
}

// RiftTop is the week's ladder, best first.
func (r *Repository) RiftTop(ctx context.Context, week int64, limit int) ([]entities.RiftRow, error) {
	return sqldb.All[entities.RiftRow](ctx, r.db,
		`SELECT row_number() OVER (ORDER BY s.floor DESC, s.secs, s.character_id) AS rk, c.id, c.name, c.job, c.stage,
		        s.floor AS v, s.secs, s.party
		 FROM game.rift_scores s JOIN game.characters c ON c.id = s.character_id WHERE s.week = $1
		 ORDER BY rk LIMIT $2`, week, limit)
}

// DriftRecord stores a character's run of the day; a day has one, a second write changes nothing.
func (r *Repository) DriftRecord(ctx context.Context, day, id int64, waves, secs int) error {
	_, err := r.db.Exec(ctx,
		`INSERT INTO game.drift_scores (day, character_id, waves, secs) VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING`,
		day, id, waves, secs)
	return err
}

// DriftBoard is the day's board, best first, plus the row of character me wherever it stands.
func (r *Repository) DriftBoard(ctx context.Context, day, me int64, limit int) ([]entities.RiftRow, error) {
	return sqldb.All[entities.RiftRow](ctx, r.db,
		`SELECT * FROM (SELECT row_number() OVER (ORDER BY s.waves DESC, s.secs, s.character_id) AS rk, c.id, c.name, c.job,
		        c.stage, s.waves AS v, s.secs, 1::bigint AS party
		 FROM game.drift_scores s JOIN game.characters c ON c.id = s.character_id WHERE s.day = $1) t
		 WHERE rk <= $3 OR id = $2 ORDER BY rk`, day, me, limit)
}

// DriftReward mails the day's top characters their letters (golds[i] and items[i], a JSON item list, for
// rank i+1) and marks them rewarded, in one statement: a rank is never paid twice or lost between the two.
func (r *Repository) DriftReward(ctx context.Context, day int64, subject, body string, golds []int64, items []string) (int64, error) {
	tag, err := r.db.Exec(ctx,
		`WITH top AS (
		   UPDATE game.drift_scores s SET rewarded = true
		   FROM (SELECT character_id, row_number() OVER (ORDER BY waves DESC, secs, character_id) AS rk
		         FROM game.drift_scores WHERE day = $1 AND waves > 0) r
		   WHERE s.day = $1 AND s.character_id = r.character_id AND r.rk <= cardinality($4::bigint[]) AND NOT s.rewarded
		   RETURNING s.character_id, r.rk)
		 INSERT INTO game.mail (to_id, from_id, from_name, subject, body, gold, items, created_at)
		 SELECT character_id, NULL, 'Rift Seer', format($2::text, rk), $3, ($4::bigint[])[rk], (($5::text[])[rk])::jsonb, now()
		 FROM top`, day, subject, body, golds, items)
	return tag.RowsAffected(), err
}
