package pvp

import "testing"

func TestRuleOfAndRuleAt(t *testing.T) {
	cases := []struct {
		depth, duel, sanct bool
		rule, at           Rule
	}{
		{false, false, false, Safe, Safe},
		{false, true, false, Duel, Duel},
		{true, false, false, Open, Open},
		{true, false, true, Open, Safe}, // the sanctuary of the Depths is safe (sz)
		{true, true, false, Open, Open}, // a Depths map is open even if it were on the duel list (rB checks depth first)
	}
	for _, c := range cases {
		r := RuleOf(c.depth, c.duel)
		if r != c.rule || RuleAt(r, c.sanct) != c.at {
			t.Errorf("%+v: rule %q at %q", c, r, RuleAt(r, c.sanct))
		}
	}
}

func TestCleanModeAndModeBlock(t *testing.T) {
	for in, want := range map[string]Mode{"peaceful": Peaceful, "prepared": Prepared, "predator": Predator, "": Prepared, "berserk": Prepared} {
		if got := CleanMode(in); got != want {
			t.Errorf("CleanMode(%q) = %q, want %q", in, got, want)
		}
	}
	cases := []struct {
		m       Mode
		hostile bool
		blocked bool
	}{
		{Peaceful, true, true}, {Peaceful, false, true},
		{Prepared, true, false}, {Prepared, false, true},
		{Predator, true, false}, {Predator, false, false},
	}
	for _, c := range cases {
		if got := ModeBlock(c.m, c.hostile) != ""; got != c.blocked {
			t.Errorf("ModeBlock(%s, hostile=%v) blocked = %v, want %v", c.m, c.hostile, got, c.blocked)
		}
	}
}

func TestBlock(t *testing.T) {
	const now = 100_000
	me := Fighter{ID: 1}
	foe := Fighter{ID: 2}
	with := func(f Fighter, edit func(*Fighter)) Fighter { edit(&f); return f }
	cases := []struct {
		name string
		e, a Fighter
		rule Rule
		want string
	}{
		{"open ground", me, foe, Open, ""},
		{"yourself", me, me, Open, "You cannot attack yourself"},
		{"safe zone", me, foe, Safe, "Fighting other players is not allowed here"},
		{"duel zone", me, foe, Duel, "Only duels are allowed here"},
		{"party", with(me, func(f *Fighter) { f.Party = 7 }), with(foe, func(f *Fighter) { f.Party = 7 }), Open, "You cannot attack a member of your party"},
		{"different parties", with(me, func(f *Fighter) { f.Party = 7 }), with(foe, func(f *Fighter) { f.Party = 8 }), Open, ""},
		{"guild", with(me, func(f *Fighter) { f.Guild = 3 }), with(foe, func(f *Fighter) { f.Guild = 3 }), Open, "You cannot attack a member of your guild"},
		{"no guild is not a guild", me, foe, Open, ""},
		{"attacker in town", with(me, func(f *Fighter) { f.InTown = true }), foe, Open, "Fighting is not allowed in town"},
		{"victim in town", me, with(foe, func(f *Fighter) { f.InTown = true }), Open, "Fighting is not allowed in town"},
		{"victim in the sanctuary", me, with(foe, func(f *Fighter) { f.InSanctuary = true }), Open, "That player is in the sanctuary"},
		{"tagged victim in the sanctuary", me, with(foe, func(f *Fighter) { f.InSanctuary = true; f.TagUntil = now + 1 }), Open, ""},
		{"expired tag in the sanctuary", me, with(foe, func(f *Fighter) { f.InSanctuary = true; f.TagUntil = now }), Open, "That player is in the sanctuary"},
		{"fighting from the sanctuary", with(me, func(f *Fighter) { f.InSanctuary = true }), foe, Open, "You cannot fight from the sanctuary"},
		{"tagged attacker in the sanctuary", with(me, func(f *Fighter) { f.InSanctuary = true; f.TagUntil = now + 1 }), foe, Open, ""},
		{"tagged victim outside lets a sanctuary attacker hit", with(me, func(f *Fighter) { f.InSanctuary = true }), with(foe, func(f *Fighter) { f.TagUntil = now + 1 }), Open, ""},
		{"shielded victim", me, with(foe, func(f *Fighter) { f.ShieldUntil = now + 1 }), Open, "That player is protected for a moment"},
	}
	for _, c := range cases {
		if got := Block(c.e, c.a, c.rule, now); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestWeakVictimAndHonour(t *testing.T) {
	if !WeakVictim(50, 40) || WeakVictim(50, 41) || !WeakVictim(50, 1) {
		t.Fatal("a victim 10 or more levels below is weak (VCe: victim <= killer - 10)")
	}
	cases := []struct {
		name               string
		killer, victim     int
		lastKill, now, out int64
	}{
		{"first kill", 50, 50, 0, 1_000, HonorPerKill},
		{"weak victim pays nothing", 50, 40, 0, 1_000, 0},
		{"same victim within 10 minutes", 50, 50, 1_000, 1_000 + RepeatMs - 1, 0},
		{"same victim after 10 minutes", 50, 50, 1_000, 1_000 + RepeatMs, HonorPerKill},
		{"a higher level victim", 50, 70, 0, 1_000, HonorPerKill},
	}
	for _, c := range cases {
		if got := int64(KillHonor(c.killer, c.victim, c.lastKill, c.now)); got != c.out {
			t.Errorf("%s: %d, want %d", c.name, got, c.out)
		}
	}
}

func TestStreakAndRating(t *testing.T) {
	streak, started := 0, 0
	for range 7 {
		var b bool
		streak, b = Streak(streak)
		if b {
			started++
			if streak != BountyStreak {
				t.Fatalf("the bounty starts at streak %d, not %d", BountyStreak, streak)
			}
		}
	}
	if started != 1 {
		t.Fatalf("a bounty starts once per streak, got %d", started)
	}
	if RatingDelta(1000, 1000) != 12 || RatingDelta(1400, 1000) != 2 || RatingDelta(1000, 1400) != 22 || RatingDelta(3000, 0) != 1 {
		t.Fatalf("rating deltas: %d %d %d %d", RatingDelta(1000, 1000), RatingDelta(1400, 1000), RatingDelta(1000, 1400), RatingDelta(3000, 0))
	}
}
