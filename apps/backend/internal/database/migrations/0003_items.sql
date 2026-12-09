-- Inventory and equipment as JSON documents of the client's item shape. They are only ever read and
-- written whole by the world, so documents beat an item table until items trade between characters.
ALTER TABLE game.characters
  ADD COLUMN inventory jsonb NOT NULL DEFAULT '[]',
  ADD COLUMN equipment jsonb NOT NULL DEFAULT '{}';
