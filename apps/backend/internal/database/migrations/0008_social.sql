-- Friends and mail: they reach characters that are offline, so they live in the database.
CREATE TABLE game.friends (
  from_id    bigint      NOT NULL REFERENCES game.characters (id) ON DELETE CASCADE,
  to_id      bigint      NOT NULL REFERENCES game.characters (id) ON DELETE CASCADE,
  accepted   boolean     NOT NULL DEFAULT false,
  created_at timestamptz NOT NULL,
  PRIMARY KEY (from_id, to_id),
  CHECK (from_id <> to_id)
);
CREATE INDEX friends_to_id_idx ON game.friends (to_id);

CREATE TABLE game.mail (
  id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  to_id      bigint      NOT NULL REFERENCES game.characters (id) ON DELETE CASCADE,
  from_id    bigint      REFERENCES game.characters (id) ON DELETE SET NULL,
  from_name  text        NOT NULL,
  subject    text        NOT NULL,
  body       text        NOT NULL DEFAULT '',
  gold       bigint      NOT NULL DEFAULT 0 CHECK (gold >= 0),
  items      jsonb       NOT NULL DEFAULT '[]',
  read       boolean     NOT NULL DEFAULT false,
  claimed    boolean     NOT NULL DEFAULT false,
  created_at timestamptz NOT NULL
);
CREATE INDEX mail_to_id_idx ON game.mail (to_id, id DESC);
