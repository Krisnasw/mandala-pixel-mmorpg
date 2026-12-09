package game

import (
	"context"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/platform/sqldb"
)

func (r *Repository) CharacterByName(ctx context.Context, name string) (entities.CharacterRef, error) {
	c, err := sqldb.One[entities.CharacterRef](ctx, r.db,
		`SELECT id, name FROM game.characters WHERE lower(name) = lower($1)`, name)
	return c, notFound(err)
}

// Friends lists id's friends and pending requests either way.
func (r *Repository) Friends(ctx context.Context, id int64) ([]entities.Friend, error) {
	return sqldb.All[entities.Friend](ctx, r.db,
		`SELECT c.id, c.name, c.level, c.job, f.to_id = $1 AS incoming, f.accepted
		 FROM game.friends f
		 JOIN game.characters c ON c.id = CASE WHEN f.from_id = $1 THEN f.to_id ELSE f.from_id END
		 WHERE f.from_id = $1 OR f.to_id = $1
		 ORDER BY lower(c.name)`, id)
}

// RequestFriend asks to; if to already asked from, that request is accepted instead. A request is
// not made while from has max or more entries. It reports whether anything changed.
func (r *Repository) RequestFriend(ctx context.Context, from, to int64, max int, at time.Time) (bool, error) {
	tag, err := r.db.Exec(ctx,
		`UPDATE game.friends SET accepted = true WHERE from_id = $2 AND to_id = $1 AND NOT accepted`, from, to)
	if err != nil || tag.RowsAffected() > 0 {
		return err == nil, err
	}
	tag, err = r.db.Exec(ctx,
		`INSERT INTO game.friends (from_id, to_id, created_at)
		 SELECT $1, $2, $3
		 WHERE (SELECT count(*) FROM game.friends WHERE from_id = $1 OR to_id = $1) < $4
		   AND NOT EXISTS (SELECT 1 FROM game.friends WHERE from_id = $2 AND to_id = $1)
		 ON CONFLICT DO NOTHING`, from, to, at, max)
	return err == nil && tag.RowsAffected() > 0, err
}

// AcceptFriend accepts from's request to me.
func (r *Repository) AcceptFriend(ctx context.Context, me, from int64) error {
	_, err := r.db.Exec(ctx, `UPDATE game.friends SET accepted = true WHERE from_id = $1 AND to_id = $2`, from, me)
	return err
}

// RemoveFriend ends a friendship or a request either way (remove, decline, cancel).
func (r *Repository) RemoveFriend(ctx context.Context, me, other int64) error {
	_, err := r.db.Exec(ctx,
		`DELETE FROM game.friends WHERE (from_id = $1 AND to_id = $2) OR (from_id = $2 AND to_id = $1)`, me, other)
	return err
}

const mailCols = `id, to_id, from_id, from_name, subject, body, gold, items, read, claimed, created_at`

func (r *Repository) ListMail(ctx context.Context, to int64, limit int) ([]entities.Mail, error) {
	return sqldb.All[entities.Mail](ctx, r.db,
		`SELECT `+mailCols+` FROM game.mail WHERE to_id = $1 ORDER BY id DESC LIMIT $2`, to, limit)
}

func (r *Repository) SendMail(ctx context.Context, m entities.Mail) error {
	_, err := r.db.Exec(ctx,
		`INSERT INTO game.mail (to_id, from_id, from_name, subject, body, gold, items, created_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		m.ToID, m.FromID, m.FromName, m.Subject, m.Body, m.Gold, jsonOr(m.Items, "[]"), m.CreatedAt)
	return err
}

func (r *Repository) ReadMail(ctx context.Context, to, id int64) error {
	_, err := r.db.Exec(ctx, `UPDATE game.mail SET read = true WHERE id = $1 AND to_id = $2`, id, to)
	return err
}

// ClaimMail marks a letter's attachments taken and returns it; ErrNotFound when there is nothing
// left to claim, so the same attachment is never handed out twice.
func (r *Repository) ClaimMail(ctx context.Context, to, id int64) (entities.Mail, error) {
	m, err := sqldb.One[entities.Mail](ctx, r.db,
		`UPDATE game.mail SET claimed = true, read = true
		 WHERE id = $1 AND to_id = $2 AND NOT claimed AND (gold > 0 OR items <> '[]'::jsonb)
		 RETURNING `+mailCols, id, to)
	return m, notFound(err)
}

// UnclaimMail puts attachments back when they did not fit in the bag after all.
func (r *Repository) UnclaimMail(ctx context.Context, to, id int64) error {
	_, err := r.db.Exec(ctx, `UPDATE game.mail SET claimed = false WHERE id = $1 AND to_id = $2`, id, to)
	return err
}

// DeleteMail deletes a letter whose attachments are claimed or that had none.
func (r *Repository) DeleteMail(ctx context.Context, to, id int64) error {
	_, err := r.db.Exec(ctx,
		`DELETE FROM game.mail WHERE id = $1 AND to_id = $2 AND (claimed OR (gold = 0 AND items = '[]'::jsonb))`, id, to)
	return err
}
