-- Souls: the five worn souls and each soul slot's level (the souls themselves are items, kept here while worn).
ALTER TABLE game.characters ADD COLUMN souls jsonb NOT NULL DEFAULT '{}';
