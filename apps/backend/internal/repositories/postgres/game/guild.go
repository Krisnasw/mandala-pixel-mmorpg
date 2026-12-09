package game

import (
	"context"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/platform/sqldb"
)

// LoadGuilds returns every guild, its members and its applicants (the world holds them all).
func (r *Repository) LoadGuilds(ctx context.Context) ([]entities.Guild, []entities.GuildMember, []entities.GuildMember, error) {
	gs, err := sqldb.All[entities.Guild](ctx, r.db,
		`SELECT id, name, tag, emblem, descr, recruit, min_level, motd, created_at FROM game.guilds ORDER BY id`)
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

// SaveGuild inserts or updates a guild's settings.
func (r *Repository) SaveGuild(ctx context.Context, g entities.Guild) error {
	_, err := r.db.Exec(ctx,
		`INSERT INTO game.guilds (id, name, tag, emblem, descr, recruit, min_level, motd, created_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		 ON CONFLICT (id) DO UPDATE SET emblem = $4, descr = $5, recruit = $6, min_level = $7, motd = $8`,
		g.ID, g.Name, g.Tag, jsonOr(g.Emblem, "{}"), g.Desc, g.Recruit, g.MinLevel, g.Motd, g.CreatedAt)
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
