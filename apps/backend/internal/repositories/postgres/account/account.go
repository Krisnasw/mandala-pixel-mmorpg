// Package account is the SQL for the account schema (accounts, sessions). It runs on the handle it is
// given and never begins a transaction.
package account

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/pkg/fault"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/platform/sqldb"
)

type Repository struct{ db *sqldb.DB }

func New(db *sqldb.DB) *Repository { return &Repository{db: db} }

const accountCols = `id, username, password_hash, settings, created_at, role, banned, muted, frozen`

func (r *Repository) CreateAccount(ctx context.Context, username string, passwordHash []byte, at time.Time) (entities.Account, error) {
	a, err := sqldb.One[entities.Account](ctx, r.db,
		`INSERT INTO account.accounts (username, password_hash, created_at) VALUES ($1, $2, $3)
		 RETURNING `+accountCols, username, passwordHash, at)
	if sqldb.IsUniqueViolation(err, "accounts_username_key") {
		return a, fault.Conflict("Username taken")
	}
	return a, err
}

func (r *Repository) AccountByUsername(ctx context.Context, username string) (entities.Account, error) {
	a, err := sqldb.One[entities.Account](ctx, r.db,
		`SELECT `+accountCols+` FROM account.accounts WHERE lower(username) = lower($1)`, username)
	return a, notFound(err)
}

func (r *Repository) AccountSettings(ctx context.Context, accountID int64) (json.RawMessage, error) {
	v, err := sqldb.Scalar[json.RawMessage](ctx, r.db, `SELECT settings FROM account.accounts WHERE id = $1`, accountID)
	return v, notFound(err)
}

func (r *Repository) SaveAccountSettings(ctx context.Context, accountID int64, settings json.RawMessage) error {
	_, err := r.db.Exec(ctx, `UPDATE account.accounts SET settings = $2 WHERE id = $1`, accountID, settings)
	return err
}

func (r *Repository) CreateSession(ctx context.Context, tokenHash string, accountID int64, at time.Time) error {
	_, err := r.db.Exec(ctx,
		`INSERT INTO account.sessions (token_hash, account_id, created_at) VALUES ($1, $2, $3)`, tokenHash, accountID, at)
	return err
}

func (r *Repository) SessionAccountID(ctx context.Context, tokenHash string) (int64, error) {
	id, err := sqldb.Scalar[int64](ctx, r.db, `SELECT account_id FROM account.sessions WHERE token_hash = $1`, tokenHash)
	return id, notFound(err)
}

func (r *Repository) DeleteSession(ctx context.Context, tokenHash string) error {
	_, err := r.db.Exec(ctx, `DELETE FROM account.sessions WHERE token_hash = $1`, tokenHash)
	return err
}

func (r *Repository) AccountByID(ctx context.Context, id int64) (entities.Account, error) {
	a, err := sqldb.One[entities.Account](ctx, r.db, `SELECT `+accountCols+` FROM account.accounts WHERE id = $1`, id)
	return a, notFound(err)
}

// SetStanding writes the three moderation flags together.
func (r *Repository) SetStanding(ctx context.Context, id int64, banned, muted, frozen bool) error {
	_, err := r.db.Exec(ctx, `UPDATE account.accounts SET banned = $2, muted = $3, frozen = $4 WHERE id = $1`, id, banned, muted, frozen)
	return err
}

// SetRole sets the role of the account named username; false when there is none.
func (r *Repository) SetRole(ctx context.Context, username, role string) (bool, error) {
	t, err := r.db.Exec(ctx, `UPDATE account.accounts SET role = $2 WHERE lower(username) = lower($1)`, username, role)
	return t.RowsAffected() > 0, err
}

func (r *Repository) DeleteAccountSessions(ctx context.Context, id int64) error {
	_, err := r.db.Exec(ctx, `DELETE FROM account.sessions WHERE account_id = $1`, id)
	return err
}

func (r *Repository) AddModLog(ctx context.Context, m entities.ModLog) error {
	_, err := r.db.Exec(ctx, `INSERT INTO account.mod_log (actor_id, actor, op, target, detail, created_at) VALUES ($1, $2, $3, $4, $5, $6)`,
		m.ActorID, m.Actor, m.Op, m.Target, m.Detail, m.CreatedAt)
	return err
}

// ModLog is the newest limit actions, newest first.
func (r *Repository) ModLog(ctx context.Context, limit int) ([]entities.ModLog, error) {
	return sqldb.All[entities.ModLog](ctx, r.db,
		`SELECT id, actor_id, actor, op, target, detail, created_at FROM account.mod_log ORDER BY id DESC LIMIT $1`, limit)
}

func notFound(err error) error {
	if errors.Is(err, sqldb.ErrNotFound) {
		return fault.ErrNotFound
	}
	return err
}
