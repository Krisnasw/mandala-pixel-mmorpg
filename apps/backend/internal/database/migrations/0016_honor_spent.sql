-- Honour spent in the honour shop; the client shows honor - honor_spent as what is left to spend, so the
-- lifetime honour (and its ranking) is never reduced by a purchase.
ALTER TABLE game.characters ADD COLUMN honor_spent bigint NOT NULL DEFAULT 0;
