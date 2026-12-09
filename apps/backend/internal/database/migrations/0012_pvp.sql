-- Open PvP record: players defeated, times defeated by a player, and honour (the client's "pvp.me" line).
ALTER TABLE game.characters
    ADD COLUMN pvp_kills  bigint NOT NULL DEFAULT 0,
    ADD COLUMN pvp_deaths bigint NOT NULL DEFAULT 0,
    ADD COLUMN honor      bigint NOT NULL DEFAULT 0;
