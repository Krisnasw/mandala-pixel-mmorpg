package world

import "testing"

func TestAscensionPathAndUltimate(t *testing.T) {
	w, _, c := setup(t)
	c.Job, c.Level, c.Stage = "knight", 100, 2
	conn := &fakeConn{}
	p := w.Join(conn, c)
	a := &w.deps.Data.Abilities.Asc

	w.Handle(p, Input{T: "asc", Op: "path", Key: "warlord"})
	if p.asc.Path != "" || conn.last("no") == nil {
		t.Fatal("a path needs the third class stage")
	}
	w.mu.Lock()
	p.char.Stage = a.Stage
	atk0 := p.stats.Atk
	w.mu.Unlock()
	w.Handle(p, Input{T: "asc", Op: "path", Key: "archmage"})
	if p.asc.Path != "" {
		t.Fatal("another class's path is refused")
	}
	w.Handle(p, Input{T: "asc", Op: "path", Key: "warlord"})
	if p.asc.Path != "warlord" || conn.last("asc") == nil {
		t.Fatalf("the path is chosen: %+v", p.asc)
	}
	if want := float64(int(atk0*1.04*1.04 + 0.5)); p.stats.Atk != want { // two milestones at level 100
		t.Fatalf("warlord atk: %v want %v", p.stats.Atk, want)
	}
	if prog := p.progress(); string(prog.Asc) == "" || prog.Asc[0] != '{' {
		t.Fatal("ascension is saved")
	}

	m := fightSpot(t, w, p, 1)[0]
	m.hp = 1 << 30
	w.Handle(p, Input{T: "use", A: "ult_war_banner", TID: m.id})
	if conn.last("no")["why"] != errUltNotReady.Error() {
		t.Fatal("the ultimate needs a full gauge")
	}
	w.mu.Lock()
	w.gainUlt(p, a.UltMax)
	p.gcdUntil = 0
	w.mu.Unlock()
	if conn.last("ult")["v"] != a.UltMax {
		t.Fatal("the gauge is sent when it fills")
	}
	w.Handle(p, Input{T: "use", A: "ult_divine_judgment", TID: m.id})
	if conn.last("no")["why"] != errNoSkill.Error() {
		t.Fatal("only the chosen path's ultimate")
	}
	hp := m.hp
	w.Handle(p, Input{T: "use", A: "ult_war_banner", TID: m.id})
	if p.ult >= a.UltMax || m.hp >= hp { // emptied, then recharged a little by its own hits
		t.Fatalf("the ultimate fires and empties the gauge: ult %v hp %d->%d", p.ult, hp, m.hp)
	}
}
