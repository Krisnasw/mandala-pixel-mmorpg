-- Staff roles and moderation state live on the account (they must survive characters and sockets),
-- every moderation action is logged, and a deleted character is archived so staff can restore it.
ALTER TABLE account.accounts
  ADD COLUMN role   text    NOT NULL DEFAULT 'player' CHECK (role IN ('player', 'mod', 'admin')),
  ADD COLUMN banned boolean NOT NULL DEFAULT false,
  ADD COLUMN muted  boolean NOT NULL DEFAULT false,
  ADD COLUMN frozen boolean NOT NULL DEFAULT false;

CREATE TABLE account.mod_log (
  id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  actor_id   bigint      NOT NULL,
  actor      text        NOT NULL,
  op         text        NOT NULL,
  target     text        NOT NULL,
  detail     text        NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL
);

-- snapshot is the whole characters row (to_jsonb), put back as it was by "restore".
CREATE TABLE game.deleted_characters (
  id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  account_id bigint      NOT NULL,
  name       text        NOT NULL,
  snapshot   jsonb       NOT NULL,
  deleted_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX deleted_characters_name_idx ON game.deleted_characters (lower(name));
