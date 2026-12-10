-- Companions: pets, mounts and expeditions in the client's shape ({"pets": [], "pet": "", "mounts": [], "riding": "", "ex": [], "exl": []}).
ALTER TABLE game.characters ADD COLUMN companions jsonb NOT NULL DEFAULT '{}';
