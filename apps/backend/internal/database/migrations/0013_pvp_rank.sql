-- PvP rankings: the duel record and the rating it moves (the client's pvprank columns).
ALTER TABLE game.characters
    ADD COLUMN pvp_rating integer NOT NULL DEFAULT 1000,
    ADD COLUMN duels_won  bigint  NOT NULL DEFAULT 0,
    ADD COLUMN duels_lost bigint  NOT NULL DEFAULT 0;
