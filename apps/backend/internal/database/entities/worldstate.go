package entities

import "encoding/json"

// StateRow is one persisted party or dungeon run (game.world_state); Data is the world's own JSON.
type StateRow struct {
	ID   int64           `db:"id"`
	Data json.RawMessage `db:"data"`
}
