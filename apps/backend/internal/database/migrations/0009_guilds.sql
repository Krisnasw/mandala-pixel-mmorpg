-- Guilds. The world loads them all at start and is the authority; ids are assigned by the world.
CREATE TABLE game.guilds (
  id         bigint      PRIMARY KEY,
  name       text        NOT NULL,
  tag        text        NOT NULL,
  emblem     jsonb       NOT NULL DEFAULT '{}',
  descr      text        NOT NULL DEFAULT '',
  recruit    text        NOT NULL DEFAULT 'approval',
  min_level  integer     NOT NULL DEFAULT 1,
  motd       text        NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL
);
CREATE UNIQUE INDEX guilds_name_key ON game.guilds (lower(name));
CREATE UNIQUE INDEX guilds_tag_key ON game.guilds (tag);

CREATE TABLE game.guild_members (
  character_id bigint      PRIMARY KEY REFERENCES game.characters (id) ON DELETE CASCADE,
  guild_id     bigint      NOT NULL REFERENCES game.guilds (id) ON DELETE CASCADE,
  rank         smallint    NOT NULL CHECK (rank BETWEEN 0 AND 3),
  joined_at    timestamptz NOT NULL
);
CREATE INDEX guild_members_guild_idx ON game.guild_members (guild_id);

CREATE TABLE game.guild_apps (
  guild_id     bigint      NOT NULL REFERENCES game.guilds (id) ON DELETE CASCADE,
  character_id bigint      NOT NULL REFERENCES game.characters (id) ON DELETE CASCADE,
  created_at   timestamptz NOT NULL,
  PRIMARY KEY (guild_id, character_id)
);
