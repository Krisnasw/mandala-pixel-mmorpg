-- The guild's weekly goals: {"week": n, "p": [progress per goal]} (the client's emptyGoals shape).
ALTER TABLE game.guilds ADD COLUMN goals jsonb NOT NULL DEFAULT '{}';
