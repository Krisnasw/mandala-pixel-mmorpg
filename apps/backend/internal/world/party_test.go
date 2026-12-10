package world

import "testing"

func partyOfTwo(t *testing.T) (*World, *Player, *Player, *fakeConn, *fakeConn) {
	t.Helper()
	w, _, c := setup(t)
	c.Job, c.Level = "cleric", 30
	c.Build = []byte(`{"skills":{"mend":3}}`)
	ca, cb := &fakeConn{}, &fakeConn{}
	a := w.Join(ca, c)
	c2 := c
	c2.ID, c2.UUID, c2.Name, c2.Job, c2.Build = 2, "u-2", "Bran", "knight", nil
	b := w.Join(cb, c2)
	w.Handle(a, Input{T: "party", Op: "invite", Name: "bran"})
	if cb.last("pinv")["from"] != "Tess" {
		t.Fatalf("the invite reaches Bran: %v", ca.last("no"))
	}
	w.Handle(b, Input{T: "party", Op: "accept"})
	if a.party == 0 || a.party != b.party {
		t.Fatal("both are in one party")
	}
	pv, _ := ca.last("party")["party"].(map[string]any)
	if pv == nil || pv["leader"] != float64(a.char.ID) || len(pv["members"].([]any)) != 2 {
		t.Fatalf("the party view: %v", ca.last("party"))
	}
	return w, a, b, ca, cb
}

func TestPartyInviteHealAndLeave(t *testing.T) {
	w, a, b, ca, cb := partyOfTwo(t)
	w.mu.Lock()
	b.x, b.y = a.x+40, a.y
	b.hp = 1
	w.mu.Unlock()
	w.Handle(a, Input{T: "use", A: "mend", TID: b.char.ID})
	if b.hp <= 1 {
		t.Fatalf("mend heals the chosen ally: %v %v", b.hp, ca.last("no"))
	}

	w.Handle(b, Input{T: "party", Op: "kick", ID: a.char.ID})
	if ca.last("no") == nil && cb.last("no")["why"] != errNotLeader.Error() {
		t.Fatal("only the leader kicks")
	}
	w.Handle(a, Input{T: "party", Op: "promote", ID: b.char.ID})
	if w.partyOf(a).leader != b.char.ID {
		t.Fatal("promoted")
	}
	w.Handle(a, Input{T: "chat", Ch: "party", Text: "hi"})
	if cb.last("chat")["ch"] != "party" {
		t.Fatal("party chat reaches members")
	}
	w.Handle(a, Input{T: "party", Op: "leave"})
	if a.party != 0 || b.party != 0 || len(w.parties) != 0 {
		t.Fatal("a party of one ends")
	}
}

func TestPartySharesKillsAndAuras(t *testing.T) {
	w, a, b, _, _ := partyOfTwo(t)
	m := fightSpot(t, w, a, 1)[0]
	w.mu.Lock()
	b.x, b.y = a.x+40, a.y
	expA, expB := a.char.Exp, b.char.Exp
	m.hp = 1
	p := a
	p.zone.hurtMonster(m, p, 5, w.nowMs())
	w.mu.Unlock()
	if a.char.Exp == expA || b.char.Exp == expB {
		t.Fatalf("both members near the kill gain EXP: %d->%d %d->%d", expA, a.char.Exp, expB, b.char.Exp)
	}

	w.mu.Lock()
	a.char.Level, a.char.Stage = 40, 2
	a.build.Skills["aura.on"] = 9 // devotion (cleric, list index 8)
	w.tickAura(a, w.nowMs())
	buffed := b.fx.byID("fortify") != nil
	w.mu.Unlock()
	if w.deps.Data.Abilities.Auras.List[8].ID != "devotion" {
		t.Skip("data changed")
	}
	if !buffed {
		t.Fatal("the aura reaches party members in range")
	}
}

func TestLeavingTheGameKeepsThePartyForOthers(t *testing.T) {
	w, a, b, _, cb := partyOfTwo(t)
	w.Leave(a)
	pt := w.parties[b.party]
	if pt == nil || pt.leader != b.char.ID || len(pt.members) != 2 {
		t.Fatalf("the leader logs off: Bran leads, Tess stays listed: %+v", pt)
	}
	pv := cb.last("party")["party"].(map[string]any)
	if pv["members"].([]any)[0].(map[string]any)["on"] != false {
		t.Fatal("shown as offline")
	}
	w.Leave(b)
	if len(w.parties) != 1 || w.parties[b.party] == nil || w.parties[b.party].emptyAt == 0 {
		t.Fatal("the party waits for its members, until the grace runs out")
	}
}
