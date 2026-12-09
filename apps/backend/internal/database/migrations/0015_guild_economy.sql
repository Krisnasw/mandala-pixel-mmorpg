-- Guild economy: bank, tier, level, experience and building levels on the guild; a capped activity log beside it.
-- Bank only ever changes by a delta (deposits commit with a character's bag in another queue than the guild's
-- own writes), the rest is written whole by the guild write queue.
ALTER TABLE game.guilds
  ADD COLUMN bank      bigint  NOT NULL DEFAULT 0 CHECK (bank >= 0),
  ADD COLUMN tier      integer NOT NULL DEFAULT 1,
  ADD COLUMN level     integer NOT NULL DEFAULT 1,
  ADD COLUMN exp       bigint  NOT NULL DEFAULT 0,
  ADD COLUMN buildings jsonb   NOT NULL DEFAULT '{}';

CREATE TABLE game.guild_log (
  id       bigserial   PRIMARY KEY,
  guild_id bigint      NOT NULL REFERENCES game.guilds (id) ON DELETE CASCADE,
  text     text        NOT NULL,
  at       timestamptz NOT NULL
);
CREATE INDEX guild_log_guild_idx ON game.guild_log (guild_id, id DESC);
