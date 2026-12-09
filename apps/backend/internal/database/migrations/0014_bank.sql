-- Personal bank: items and gold a character keeps at any banker, saved with its bag in one transaction.
ALTER TABLE game.characters
    ADD COLUMN bank_gold  bigint NOT NULL DEFAULT 0 CHECK (bank_gold >= 0),
    ADD COLUMN bank_items jsonb  NOT NULL DEFAULT '[]',
    ADD COLUMN bank_log   jsonb  NOT NULL DEFAULT '[]';
