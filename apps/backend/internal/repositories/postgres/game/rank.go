package game

import (
	"context"
	"slices"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/pkg/fault"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/platform/sqldb"
)

// rankBoard is one leaderboard: the value (v) and its companion (v2) as SQL, the rows that qualify, and the
// filter values it takes. Client input only reaches SQL as the $3 argument, after the whitelist below.
type rankBoard struct {
	v, v2, where string
	filters      []string // allowed values of f; nil when the board has none
}

const lifeLv = `coalesce((life->'prof'->$3::text->>'lv')::bigint, 0)`

var (
	rankClasses = []string{"knight", "mage", "ranger", "assassin", "cleric", "berserker"} // the client's kr
	rankProfs   = []string{"mining", "herbalism", "fishing", "smithing"}                  // G9
	rankBoards  = map[string]rankBoard{
		"level":  {"level", "exp", "$3::text = 'all' OR job = $3::text", append([]string{"all"}, rankClasses...)},
		"stage":  {"stage", "level", "job = $3::text", rankClasses},
		"pvp":    {"pvp_rating", "0", "$3::text IS NOT NULL", nil},
		"honor":  {"honor", "0", "honor > 0 AND $3::text IS NOT NULL", nil},
		"wealth": {"gold", "0", "gold > 0 AND $3::text IS NOT NULL", nil},
		"life":   {lifeLv, `coalesce((life->'prof'->$3::text->>'xp')::bigint, 0)`, lifeLv + " > 0", rankProfs},
	}
)

// Ranks lists a leaderboard's top rows, plus the row of character me wherever it stands (the client pins it).
func (r *Repository) Ranks(ctx context.Context, cat, f string, me int64, limit int) ([]entities.RankRow, error) {
	b, ok := rankBoards[cat]
	if !ok || (b.filters != nil && !slices.Contains(b.filters, f)) {
		return nil, fault.Invalid("Unknown ranking")
	}
	return sqldb.All[entities.RankRow](ctx, r.db,
		`SELECT * FROM (SELECT t.*, row_number() OVER (ORDER BY v DESC, v2 DESC, id) AS rk, count(*) OVER () AS total
		 FROM (SELECT id, name, job, stage, `+b.v+` AS v, `+b.v2+` AS v2 FROM game.characters WHERE `+b.where+`) t) r
		 WHERE rk <= $1 OR id = $2 ORDER BY rk`, limit, me, f)
}

// RankCard is the card behind a leaderboard row.
func (r *Repository) RankCard(ctx context.Context, id int64) (entities.RankCard, error) {
	c, err := sqldb.One[entities.RankCard](ctx, r.db,
		`SELECT c.name, c.job, c.stage, c.level, c.uuid, coalesce(c.ascension->>'path', '') AS path,
		 coalesce(g.name, '') AS guild, coalesce(g.tag, '') AS tag
		 FROM game.characters c LEFT JOIN game.guild_members m ON m.character_id = c.id
		 LEFT JOIN game.guilds g ON g.id = m.guild_id WHERE c.id = $1`, id)
	return c, notFound(err)
}
