-- Ascension in the client's shape ({"path", "mastery", "extra", "loadouts", "awake"}).
ALTER TABLE game.characters ADD COLUMN ascension jsonb NOT NULL DEFAULT '{}';
