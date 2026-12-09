-- Sigils worn in the six shaped slots (a JSON array of 6 items or nulls); the sigil items themselves live
-- in the bag, so moving one is a single character-row write with the bag.
ALTER TABLE game.characters ADD COLUMN sigils jsonb NOT NULL DEFAULT '[]';
