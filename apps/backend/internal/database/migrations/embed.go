// Package migrations embeds the SQL migrations, applied in file-name order by dbmigrate.
// A migration that shipped is never edited: a change is a new file with the next number.
package migrations

import "embed"

//go:embed *.sql
var FS embed.FS
