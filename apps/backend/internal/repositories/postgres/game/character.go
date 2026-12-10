// Package game is the SQL for the game schema (characters, and later inventories). It runs on the handle
// it is given and never begins a transaction.
package game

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

const characterCols = `id, account_id, uuid, name, job, stage, appearance, level, exp, gold, zone, pos_x, pos_y, inventory, equipment, discovered, build, quests, rep, ascension, life, gear, pvp_kills, pvp_deaths, honor, honor_spent, pvp_rating, duels_won, duels_lost, bank_gold, bank_items, bank_log, arena_kills, bg_won, bg_lost, sigils, souls, shop, companions, created_at, updated_at`

func (r *Repository) ListCharacters(ctx context.Context, accountID int64) ([]entities.Character, error) {
	return sqldb.All[entities.Character](ctx, r.db,
		`SELECT `+characterCols+` FROM game.characters WHERE account_id = $1 ORDER BY id`, accountID)
}

// Character returns the character only if accountID owns it.
func (r *Repository) Character(ctx context.Context, accountID, id int64) (entities.Character, error) {
	c, err := sqldb.One[entities.Character](ctx, r.db,
		`SELECT `+characterCols+` FROM game.characters WHERE id = $1 AND account_id = $2`, id, accountID)
	return c, notFound(err)
}

func (r *Repository) CountCharacters(ctx context.Context, accountID int64) (int, error) {
	return sqldb.Scalar[int](ctx, r.db, `SELECT count(*) FROM game.characters WHERE account_id = $1`, accountID)
}

func (r *Repository) CreateCharacter(ctx context.Context, c entities.Character) (entities.Character, error) {
	out, err := sqldb.One[entities.Character](ctx, r.db,
		`INSERT INTO game.characters (account_id, uuid, name, job, stage, appearance, level, inventory, equipment,
		 life, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $11, $10, $10) RETURNING `+characterCols,
		c.AccountID, c.UUID, c.Name, c.Job, c.Stage, c.Appearance, c.Level, jsonOr(c.Inventory, "[]"),
		jsonOr(c.Equipment, "{}"), c.CreatedAt, jsonOr(c.Life, "{}"))
	if sqldb.IsUniqueViolation(err, "characters_name_key") {
		return out, fault.Conflict("Name taken")
	}
	return out, err
}

// DeleteCharacter deletes only a character accountID owns; deleting someone else's is a no-op. The row is
// archived in the same statement so staff can restore it.
func (r *Repository) DeleteCharacter(ctx context.Context, accountID, id int64) error {
	_, err := r.db.Exec(ctx, `WITH d AS (DELETE FROM game.characters WHERE id = $1 AND account_id = $2 RETURNING *)
		INSERT INTO game.deleted_characters (account_id, name, snapshot) SELECT account_id, name, to_jsonb(d) FROM d`, id, accountID)
	return err
}

// CharacterAccount is the account that owns the character with this name.
func (r *Repository) CharacterAccount(ctx context.Context, name string) (int64, error) {
	id, err := sqldb.Scalar[int64](ctx, r.db, `SELECT account_id FROM game.characters WHERE lower(name) = lower($1)`, name)
	return id, notFound(err)
}

// RestoreCharacter puts the newest archived character of that name back as it was and returns its account.
// "Name taken" if someone created that name since.
func (r *Repository) RestoreCharacter(ctx context.Context, name string) (int64, error) {
	id, err := sqldb.Scalar[int64](ctx, r.db,
		`WITH a AS (DELETE FROM game.deleted_characters WHERE id = (SELECT id FROM game.deleted_characters
		   WHERE lower(name) = lower($1) ORDER BY id DESC LIMIT 1) RETURNING snapshot)
		 INSERT INTO game.characters OVERRIDING SYSTEM VALUE
		 SELECT (jsonb_populate_record(NULL::game.characters, snapshot)).* FROM a RETURNING account_id`, name)
	if sqldb.IsUniqueViolation(err, "characters_name_key") {
		return 0, fault.Conflict("Name taken")
	}
	return id, notFound(err)
}

func (r *Repository) SaveProgress(ctx context.Context, id int64, p entities.CharacterProgress, at time.Time) error {
	_, err := r.db.Exec(ctx,
		`UPDATE game.characters SET level = $2, exp = $3, gold = $4, zone = $5, pos_x = $6, pos_y = $7,
		 inventory = $8, equipment = $9, discovered = $10, build = $12, quests = $13, rep = $14, stage = $15, ascension = $16, life = $17, pvp_kills = $18, pvp_deaths = $19, honor = $20, pvp_rating = $21, duels_won = $22, duels_lost = $23, honor_spent = $24, arena_kills = $25, bg_won = $26, bg_lost = $27, gear = $28, sigils = $29, souls = $30, shop = $31, companions = $32, updated_at = $11
		 WHERE id = $1`, id, p.Level, p.Exp, p.Gold, p.Zone, p.PosX, p.PosY, jsonOr(p.Inventory, "[]"),
		jsonOr(p.Equipment, "{}"), jsonOr(p.Discovered, `["wp:eldoria"]`), at,
		jsonOr(p.Build, "{}"), jsonOr(p.Quests, "{}"), jsonOr(p.Rep, "{}"), max(1, p.Stage), jsonOr(p.Asc, "{}"), jsonOr(p.Life, "{}"), p.PvpKills, p.PvpDeaths, p.Honor, p.PvpRating, p.DuelsWon, p.DuelsLost, p.HonorSpent, p.ArenaKills, p.BgWon, p.BgLost, jsonOr(p.Gear, "{}"), jsonOr(p.Sigils, "[]"), jsonOr(p.Souls, "{}"), jsonOr(p.Shop, "{}"), jsonOr(p.Companions, "{}"))
	return err
}

// SaveBank stores a character's bank; it runs in the same transaction as the bag it was moved from.
func (r *Repository) SaveBank(ctx context.Context, id int64, b entities.Bank) error {
	_, err := r.db.Exec(ctx, `UPDATE game.characters SET bank_gold = $2, bank_items = $3, bank_log = $4 WHERE id = $1`,
		id, b.Gold, jsonOr(b.Items, "[]"), jsonOr(b.Log, "[]"))
	return err
}

// rankCols are the columns the PvP rankings sort by (the client's tabs); anything else is refused.
var rankCols = map[string]string{"rating": "pvp_rating", "kills": "pvp_kills", "duels_won": "duels_won", "honor": "honor",
	"arena_kills": "arena_kills", "bg_won": "bg_won"}

// PvpRanks lists the top characters by one ranking column, ties to the older character.
func (r *Repository) PvpRanks(ctx context.Context, by string, limit int) ([]entities.PvpRank, error) {
	col, ok := rankCols[by]
	if !ok {
		return nil, fault.Invalid("Unknown ranking")
	}
	return sqldb.All[entities.PvpRank](ctx, r.db,
		`SELECT id, name, job, stage, level, pvp_rating, pvp_kills, honor, duels_won, arena_kills, bg_won FROM game.characters
		 ORDER BY `+col+` DESC, id LIMIT $1`, limit)
}

// jsonOr keeps a NOT NULL jsonb column valid when the caller has nothing to store.
func jsonOr(v json.RawMessage, empty string) json.RawMessage {
	if len(v) == 0 {
		return json.RawMessage(empty)
	}
	return v
}

func notFound(err error) error {
	if errors.Is(err, sqldb.ErrNotFound) {
		return fault.ErrNotFound
	}
	return err
}
