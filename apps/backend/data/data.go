// Package data embeds game data exported from the client bundle's runtime by tools/extract-data.mjs.
// Regenerate game.json whenever apps/client/site/app/app.js changes.
package data

import _ "embed"

// GameJSON: zones (collision grids), monsters, spawn tables, class stats per level and the EXP curve.
//
//go:embed game.json
var GameJSON []byte
