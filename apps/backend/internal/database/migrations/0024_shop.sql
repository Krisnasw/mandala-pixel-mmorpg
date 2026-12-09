-- Game shop: Red Diamond balance, the day of the last free Pet Gacha draw, draw history and the pets drawn.
ALTER TABLE game.characters ADD COLUMN shop jsonb NOT NULL DEFAULT '{}';
