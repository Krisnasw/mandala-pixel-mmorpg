-- Parties and dungeon runs outlive a server restart: the world writes one JSON row per party and per
-- persistable dungeon run (kind 'party' or 'run') and reads them back at startup.
CREATE TABLE game.world_state (
  kind       text        NOT NULL CHECK (kind IN ('party', 'run')),
  id         bigint      NOT NULL,
  data       jsonb       NOT NULL,
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (kind, id)
);
