package game

import (
	"context"
	"errors"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/pkg/fault"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/platform/sqldb"
)

const mentorCharCols = `id, account_id, name, level, job`

func (r *Repository) MentorChar(ctx context.Context, id int64) (entities.MentorChar, error) {
	c, err := sqldb.One[entities.MentorChar](ctx, r.db, `SELECT `+mentorCharCols+` FROM game.characters WHERE id = $1`, id)
	return c, notFound(err)
}

func (r *Repository) MentorCharByName(ctx context.Context, name string) (entities.MentorChar, error) {
	c, err := sqldb.One[entities.MentorChar](ctx, r.db,
		`SELECT `+mentorCharCols+` FROM game.characters WHERE lower(name) = lower($1)`, name)
	return c, notFound(err)
}

// MentorLinks lists id's bonds and pending requests either way.
func (r *Repository) MentorLinks(ctx context.Context, id int64) ([]entities.MentorLink, error) {
	return sqldb.All[entities.MentorLink](ctx, r.db,
		`SELECT c.id, c.name, c.level, c.job, l.mentor_id = c.id AS mentor, l.asked_by = c.id AS incoming, l.accepted
		 FROM game.mentor_links l
		 JOIN game.characters c ON c.id = CASE WHEN l.mentor_id = $1 THEN l.apprentice_id ELSE l.mentor_id END
		 WHERE l.mentor_id = $1 OR l.apprentice_id = $1
		 ORDER BY lower(c.name)`, id)
}

// AddMentorRequest records a pending request; false when the pair already has a row.
func (r *Repository) AddMentorRequest(ctx context.Context, mentor, apprentice, askedBy int64, at time.Time) (bool, error) {
	tag, err := r.db.Exec(ctx,
		`INSERT INTO game.mentor_links (mentor_id, apprentice_id, asked_by, created_at) VALUES ($1, $2, $3, $4)
		 ON CONFLICT DO NOTHING`, mentor, apprentice, askedBy, at)
	return err == nil && tag.RowsAffected() > 0, err
}

// BondMentor accepts a request if the mentor has fewer than slots apprentices and the apprentice no mentor,
// and drops the apprentice's other requests. It reports whether the bond was made.
func (r *Repository) BondMentor(ctx context.Context, mentor, apprentice int64, slots int) (bool, error) {
	tag, err := r.db.Exec(ctx,
		`UPDATE game.mentor_links SET accepted = true
		 WHERE mentor_id = $1 AND apprentice_id = $2 AND NOT accepted
		   AND (SELECT count(*) FROM game.mentor_links WHERE mentor_id = $1 AND accepted) < $3
		   AND NOT EXISTS (SELECT 1 FROM game.mentor_links WHERE apprentice_id = $2 AND accepted)`, mentor, apprentice, slots)
	if err != nil || tag.RowsAffected() == 0 {
		return false, err
	}
	_, err = r.db.Exec(ctx, `DELETE FROM game.mentor_links WHERE apprentice_id = $1 AND NOT accepted`, apprentice)
	return true, err
}

// DropMentorLink removes a bond or request either way and reports what it removed.
func (r *Repository) DropMentorLink(ctx context.Context, a, b int64) (found, accepted bool, err error) {
	rows, err := r.db.Query(ctx,
		`DELETE FROM game.mentor_links WHERE (mentor_id = $1 AND apprentice_id = $2) OR (mentor_id = $2 AND apprentice_id = $1)
		 RETURNING accepted`, a, b)
	if err != nil {
		return false, false, err
	}
	defer rows.Close()
	for rows.Next() {
		found = true
		if err = rows.Scan(&accepted); err != nil {
			return false, false, err
		}
	}
	return found, accepted, rows.Err()
}

// MentorStats is zero for a character that never had any.
func (r *Repository) MentorStats(ctx context.Context, id int64) (entities.MentorStats, error) {
	s, err := sqldb.One[entities.MentorStats](ctx, r.db,
		`SELECT points, earned, graduates, cooldown_until, sage FROM game.mentor_stats WHERE character_id = $1`, id)
	if errors.Is(err, sqldb.ErrNotFound) {
		return entities.MentorStats{}, nil
	}
	return s, err
}

// AddMentorStats adds points (counted as earned) and graduates.
func (r *Repository) AddMentorStats(ctx context.Context, id int64, points, graduates int) error {
	_, err := r.db.Exec(ctx,
		`INSERT INTO game.mentor_stats (character_id, points, earned, graduates) VALUES ($1, $2, $2, $3)
		 ON CONFLICT (character_id) DO UPDATE SET points = game.mentor_stats.points + $2,
		   earned = game.mentor_stats.earned + $2, graduates = game.mentor_stats.graduates + $3`, id, points, graduates)
	return err
}

func (r *Repository) SetMentorCooldown(ctx context.Context, id, until int64) error {
	_, err := r.db.Exec(ctx,
		`INSERT INTO game.mentor_stats (character_id, cooldown_until) VALUES ($1, $2)
		 ON CONFLICT (character_id) DO UPDATE SET cooldown_until = $2`, id, until)
	return err
}

// SpendMentorPoints takes cost points (and marks the Sage title when sage); fault.ErrConflict when short.
func (r *Repository) SpendMentorPoints(ctx context.Context, id int64, cost int, sage bool) error {
	tag, err := r.db.Exec(ctx,
		`UPDATE game.mentor_stats SET points = points - $2, sage = sage OR $3 WHERE character_id = $1 AND points >= $2`,
		id, cost, sage)
	if err == nil && tag.RowsAffected() == 0 {
		return fault.ErrConflict
	}
	return err
}
