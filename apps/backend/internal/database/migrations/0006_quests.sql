-- Quest log in the client's shape ({"active", "done", "hist", "fs"}) and faction reputation ({faction: points}).
ALTER TABLE game.characters ADD COLUMN quests jsonb NOT NULL DEFAULT '{}',
                            ADD COLUMN rep jsonb NOT NULL DEFAULT '{}';
