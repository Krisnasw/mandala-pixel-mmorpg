package entities

// Territory is the guild holding a Depths map after a siege.
type Territory struct {
	Zone    string `db:"zone"`
	GuildID int64  `db:"guild_id"`
	Since   int64  `db:"since"`
	Streak  int    `db:"streak"`
}
