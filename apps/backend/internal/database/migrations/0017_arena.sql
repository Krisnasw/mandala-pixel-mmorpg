-- Arena and matches: free-for-all arena kills and battleground results (the client's arena_kills, bg_won, bg_lost).
ALTER TABLE game.characters
    ADD COLUMN arena_kills bigint NOT NULL DEFAULT 0,
    ADD COLUMN bg_won      bigint NOT NULL DEFAULT 0,
    ADD COLUMN bg_lost     bigint NOT NULL DEFAULT 0;
