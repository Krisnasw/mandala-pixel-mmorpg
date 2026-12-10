-- Season ladders: one score per character, ladder and month (UTC "YYYY-MM"); a month's rewards are mailed once
-- when it ends (ladder_paid says which months were). Territories: the guild that holds each Depths map after
-- its last siege, which survives a restart.
CREATE TABLE game.ladder_scores (
  season       text   NOT NULL,
  ladder       text   NOT NULL,
  character_id bigint NOT NULL REFERENCES game.characters (id) ON DELETE CASCADE,
  score        bigint NOT NULL CHECK (score >= 0),
  PRIMARY KEY (season, ladder, character_id)
);
CREATE INDEX ladder_scores_rank_idx ON game.ladder_scores (season, ladder, score DESC);

CREATE TABLE game.ladder_paid (
  season  text        PRIMARY KEY,
  paid_at timestamptz NOT NULL
);

CREATE TABLE game.territories (
  zone     text   PRIMARY KEY,
  guild_id bigint NOT NULL REFERENCES game.guilds (id) ON DELETE CASCADE,
  since    bigint NOT NULL, -- ms: when the guild took it
  streak   integer NOT NULL DEFAULT 1 -- sieges held in a row
);
