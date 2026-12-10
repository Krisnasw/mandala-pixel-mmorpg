-- The running world event and its schedule are saved too (one 'wevent' row).
ALTER TABLE game.world_state DROP CONSTRAINT world_state_kind_check;
ALTER TABLE game.world_state ADD CONSTRAINT world_state_kind_check CHECK (kind IN ('party', 'run', 'wevent'));
