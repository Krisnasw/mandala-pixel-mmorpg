-- Mentor and apprentice pairs, and each character's Mentor Points: they reach offline characters, so they
-- live in the database (like friends).
CREATE TABLE game.mentor_links (
  mentor_id     bigint      NOT NULL REFERENCES game.characters (id) ON DELETE CASCADE,
  apprentice_id bigint      NOT NULL REFERENCES game.characters (id) ON DELETE CASCADE,
  asked_by      bigint      NOT NULL,
  accepted      boolean     NOT NULL DEFAULT false,
  created_at    timestamptz NOT NULL,
  PRIMARY KEY (mentor_id, apprentice_id),
  CHECK (mentor_id <> apprentice_id AND asked_by IN (mentor_id, apprentice_id))
);
CREATE INDEX mentor_links_apprentice_idx ON game.mentor_links (apprentice_id);
-- An apprentice has one mentor at a time.
CREATE UNIQUE INDEX mentor_links_one_bond_idx ON game.mentor_links (apprentice_id) WHERE accepted;

CREATE TABLE game.mentor_stats (
  character_id   bigint  PRIMARY KEY REFERENCES game.characters (id) ON DELETE CASCADE,
  points         integer NOT NULL DEFAULT 0 CHECK (points >= 0),
  earned         integer NOT NULL DEFAULT 0,
  graduates      integer NOT NULL DEFAULT 0,
  cooldown_until bigint  NOT NULL DEFAULT 0, -- ms; an apprentice may take a new mentor after it
  sage           boolean NOT NULL DEFAULT false
);
