-- Waypoints (and later hidden caches) a character has found, as the client's ids ("wp:eldoria").
-- Everyone starts attuned to Eldoria, as the client assumes (its MDe).
ALTER TABLE game.characters ADD COLUMN discovered jsonb NOT NULL DEFAULT '["wp:eldoria"]';
