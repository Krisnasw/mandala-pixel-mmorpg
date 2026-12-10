// Package staff is who may run which moderation command. Pure: the role comes from the account.
package staff

type Role string

const (
	Player Role = "player"
	Mod    Role = "mod"
	Admin  Role = "admin"
)

// needs is the lowest role for each command the client sends as {t:"mod", op}.
var needs = map[string]Role{
	"mute": Mod, "unmute": Mod, "kick": Mod, "audit": Mod,
	"ban": Admin, "unban": Admin, "restore": Admin, "freeze": Admin, "unfreeze": Admin, "events": Admin,
}

func (r Role) rank() int {
	switch r {
	case Mod:
		return 1
	case Admin:
		return 2
	}
	return 0
}

// Staff is true for a moderator or an admin; it also gates the debug overlay.
func (r Role) Staff() bool { return r.rank() > 0 }

// Can reports whether a role may run op; an unknown op is never allowed.
func Can(r Role, op string) bool {
	n, ok := needs[op]
	return ok && r.rank() >= n.rank()
}
