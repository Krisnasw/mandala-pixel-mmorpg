package staff

import "testing"

func TestCan(t *testing.T) {
	for _, tc := range []struct {
		role Role
		op   string
		want bool
	}{
		{Player, "mute", false}, {Player, "audit", false}, {"", "kick", false},
		{Mod, "mute", true}, {Mod, "kick", true}, {Mod, "audit", true}, {Mod, "ban", false}, {Mod, "restore", false},
		{Admin, "ban", true}, {Admin, "restore", true}, {Admin, "freeze", true}, {Admin, "nuke", false},
	} {
		if got := Can(tc.role, tc.op); got != tc.want {
			t.Errorf("Can(%q, %q) = %v, want %v", tc.role, tc.op, got, tc.want)
		}
	}
	if Player.Staff() || !Mod.Staff() || !Admin.Staff() {
		t.Error("only mod and admin are staff")
	}
}
