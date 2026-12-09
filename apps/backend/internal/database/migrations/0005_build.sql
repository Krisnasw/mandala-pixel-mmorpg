-- Learned skills, talents and runes, in the client's build shape ({"skills": {...}, "runes": {...}}).
ALTER TABLE game.characters ADD COLUMN build jsonb NOT NULL DEFAULT '{}';
