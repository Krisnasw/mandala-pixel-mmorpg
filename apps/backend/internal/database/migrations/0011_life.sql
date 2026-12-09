-- Life state in the client's shape ({"prof", "energy", "food"}); the rest of the client's life object is rebuilt from defaults.
ALTER TABLE game.characters ADD COLUMN life jsonb NOT NULL DEFAULT '{}';
