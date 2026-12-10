package entities

// MentorChar is a character as the mentor rules see it.
type MentorChar struct {
	ID        int64  `db:"id"`
	AccountID int64  `db:"account_id"`
	Name      string `db:"name"`
	Level     int    `db:"level"`
	Job       string `db:"job"`
}

// MentorLink is the other side of a mentor bond or a pending request, seen from one character.
type MentorLink struct {
	ID       int64  `db:"id"`
	Name     string `db:"name"`
	Level    int    `db:"level"`
	Job      string `db:"job"`
	Mentor   bool   `db:"mentor"`   // the other one is the mentor
	Incoming bool   `db:"incoming"` // they asked
	Accepted bool   `db:"accepted"`
}

// MentorStats is a character's Mentor Points and what they came from.
type MentorStats struct {
	Points        int   `db:"points"`
	Earned        int   `db:"earned"`
	Graduates     int   `db:"graduates"`
	CooldownUntil int64 `db:"cooldown_until"`
	Sage          bool  `db:"sage"`
}
