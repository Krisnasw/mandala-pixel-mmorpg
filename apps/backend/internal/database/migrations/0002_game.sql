-- Characters and the progress the world saves for them.
CREATE SCHEMA IF NOT EXISTS game;

CREATE TABLE game.characters (
  id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  account_id bigint      NOT NULL REFERENCES account.accounts (id) ON DELETE CASCADE,
  uuid       uuid        NOT NULL UNIQUE,
  name       text        NOT NULL,
  job        text        NOT NULL,
  stage      smallint    NOT NULL DEFAULT 1 CHECK (stage >= 1),
  appearance jsonb       NOT NULL DEFAULT '{}',
  level      integer     NOT NULL DEFAULT 1 CHECK (level >= 1),
  exp        bigint      NOT NULL DEFAULT 0 CHECK (exp >= 0),
  gold       bigint      NOT NULL DEFAULT 0 CHECK (gold >= 0),
  zone       text        NOT NULL DEFAULT '',
  pos_x      double precision,
  pos_y      double precision,
  created_at timestamptz NOT NULL,
  updated_at timestamptz NOT NULL
);
CREATE UNIQUE INDEX characters_name_key ON game.characters (lower(name));
CREATE INDEX characters_account_id_idx ON game.characters (account_id);
