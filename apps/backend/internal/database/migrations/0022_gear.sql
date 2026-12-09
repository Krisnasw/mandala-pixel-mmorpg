-- Per-character gear state in the client's shape ({"arm": {slot: level}, ...}); sigils and souls share it.
ALTER TABLE game.characters ADD COLUMN gear jsonb NOT NULL DEFAULT '{}';
