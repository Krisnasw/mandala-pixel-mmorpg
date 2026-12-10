package game

import (
	"context"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/platform/sqldb"
)

// LoadGuilds returns every guild, its members and its applicants (the world holds them all).
func (r *Repository) LoadGuilds(ctx context.Context) ([]entities.Guild, []entities.GuildMember, []entities.GuildMember, error) {
	gs, err := sqldb.All[entities.Guild](ctx, r.db,
		`SELECT id, name, tag, emblem, descr, recruit, min_level, motd, created_at, bank, tier, level, exp, buildings, goals FROM game.guilds ORDER BY id`)
	if err != nil {
		return nil, nil, nil, err
	}
	ms, err := sqldb.All[entities.GuildMember](ctx, r.db,
		`SELECT m.guild_id, m.character_id, c.name, c.level, m.rank, m.joined_at AS at
		 FROM game.guild_members m JOIN game.characters c ON c.id = m.character_id ORDER BY m.joined_at, m.character_id`)
	if err != nil {
		return nil, nil, nil, err
	}
	as, err := sqldb.All[entities.GuildMember](ctx, r.db,
		`SELECT a.guild_id, a.character_id, c.name, c.level, 3 AS rank, a.created_at AS at
		 FROM game.guild_apps a JOIN game.characters c ON c.id = a.character_id ORDER BY a.created_at`)
	return gs, ms, as, err
}

// SaveGuild inserts a guild or updates its settings; economy columns are only set on insert (see SaveGuildEconomy).
func (r *Repository) SaveGuild(ctx context.Context, g entities.Guild) error {
	_, err := r.db.Exec(ctx,
		`INSERT INTO game.guilds (id, name, tag, emblem, descr, recruit, min_level, motd, created_at, tier, level, exp, buildings)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
		 ON CONFLICT (id) DO UPDATE SET emblem = $4, descr = $5, recruit = $6, min_level = $7, motd = $8`,
		g.ID, g.Name, g.Tag, jsonOr(g.Emblem, "{}"), g.Desc, g.Recruit, g.MinLevel, g.Motd, g.CreatedAt,
		max(g.Tier, 1), max(g.Level, 1), g.Exp, jsonOr(g.Buildings, "{}"))
	return err
}

// GuildLogs returns each guild's newest lines, oldest first.
func (r *Repository) GuildLogs(ctx context.Context, perGuild int) ([]entities.GuildLog, error) {
	return sqldb.All[entities.GuildLog](ctx, r.db,
		`SELECT guild_id, text, at FROM (
		   SELECT id, guild_id, text, at, row_number() OVER (PARTITION BY guild_id ORDER BY id DESC) AS n FROM game.guild_log) l
		 WHERE n <= $1 ORDER BY id`, perGuild)
}

// AddGuildBank moves gold in (or out) of the bank by a delta, so writes from different queues never undo each other.
func (r *Repository) AddGuildBank(ctx context.Context, id, delta int64) error {
	_, err := r.db.Exec(ctx, `UPDATE game.guilds SET bank = bank + $2 WHERE id = $1`, id, delta)
	return err
}

// SaveGuildEconomy writes the guild's tier, level, experience, buildings and goal progress (never the bank).
func (r *Repository) SaveGuildEconomy(ctx context.Context, g entities.Guild) error {
	_, err := r.db.Exec(ctx, `UPDATE game.guilds SET tier = $2, level = $3, exp = $4, buildings = $5, goals = $6 WHERE id = $1`,
		g.ID, g.Tier, g.Level, g.Exp, jsonOr(g.Buildings, "{}"), jsonOr(g.Goals, "{}"))
	return err
}

// AddGuildLog appends a log line and keeps the newest keep lines of the guild.
func (r *Repository) AddGuildLog(ctx context.Context, l entities.GuildLog, keep int) error {
	if _, err := r.db.Exec(ctx, `INSERT INTO game.guild_log (guild_id, text, at) VALUES ($1, $2, $3)`, l.GuildID, l.Text, l.At); err != nil {
		return err
	}
	_, err := r.db.Exec(ctx,
		`DELETE FROM game.guild_log WHERE guild_id = $1 AND id NOT IN (SELECT id FROM game.guild_log WHERE guild_id = $1 ORDER BY id DESC LIMIT $2)`,
		l.GuildID, keep)
	return err
}

func (r *Repository) DeleteGuild(ctx context.Context, id int64) error {
	_, err := r.db.Exec(ctx, `DELETE FROM game.guilds WHERE id = $1`, id)
	return err
}

// SetGuildMember adds a member or changes their rank; joining clears their applications.
func (r *Repository) SetGuildMember(ctx context.Context, m entities.GuildMember) error {
	if _, err := r.db.Exec(ctx, `DELETE FROM game.guild_apps WHERE character_id = $1`, m.CharacterID); err != nil {
		return err
	}
	_, err := r.db.Exec(ctx,
		`INSERT INTO game.guild_members (character_id, guild_id, rank, joined_at) VALUES ($1, $2, $3, $4)
		 ON CONFLICT (character_id) DO UPDATE SET guild_id = $2, rank = $3`,
		m.CharacterID, m.GuildID, m.Rank, m.At)
	return err
}

func (r *Repository) RemoveGuildMember(ctx context.Context, characterID int64) error {
	_, err := r.db.Exec(ctx, `DELETE FROM game.guild_members WHERE character_id = $1`, characterID)
	return err
}

func (r *Repository) AddGuildApp(ctx context.Context, a entities.GuildMember) error {
	_, err := r.db.Exec(ctx,
		`INSERT INTO game.guild_apps (guild_id, character_id, created_at) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`,
		a.GuildID, a.CharacterID, a.At)
	return err
}

func (r *Repository) RemoveGuildApp(ctx context.Context, guildID, characterID int64) error {
	_, err := r.db.Exec(ctx, `DELETE FROM game.guild_apps WHERE guild_id = $1 AND character_id = $2`, guildID, characterID)
	return err
}
