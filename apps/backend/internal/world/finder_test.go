package world

import (
	"testing"
	"time"
)

// finderCrew joins n level-12 players (ids 1..n) and returns them with their connections.
func finderCrew(t *testing.T, w *World, c Character, n int) ([]*Player, []*fakeConn) {
	t.Helper()
	var ps []*Player
	var cs []*fakeConn
	for i := 1; i <= n; i++ {
		cc := c
		cc.ID, cc.UUID, cc.Name, cc.Level = int64(i), "u-"+string(rune('a'+i)), "P"+string(rune('a'+i)), 12
		conn := &fakeConn{}
		ps, cs = append(ps, w.Join(conn, cc)), append(cs, conn)
	}
	return ps, cs
}

func (w *World) tickFinderAt() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.tickFinder(w.nowMs())
}

func TestFinderQueueRefusalsAndLeave(t *testing.T) {
	w, _, c := dungeonWorld(t)
	ps, cs := finderCrew(t, w, c, 2)
	a := ps[0]
	join := func(p *Player, d, diff string) { w.Handle(p, Input{T: "finder", Op: "join", Dungeon: d, Diff: diff}) }

	join(a, "nope", "")
	if cs[0].last("no")["why"] != errNoDungeon.Error() {
		t.Fatalf("unknown dungeon: %v", cs[0].last("no"))
	}
	join(a, "ruins", "chaos")
	if cs[0].last("no")["why"] != errDungeonDiff.Error() {
		t.Fatalf("unknown difficulty: %v", cs[0].last("no"))
	}
	w.mu.Lock()
	a.char.Level = 9
	w.mu.Unlock()
	join(a, "ruins", "normal")
	if cs[0].last("no")["why"] != "Requires level 10" {
		t.Fatalf("level 10 needed: %v", cs[0].last("no"))
	}
	w.mu.Lock()
	a.char.Level = 12
	w.mu.Unlock()

	join(a, "ruins", "normal")
	f := cs[0].last("finder")
	if q, _ := f["q"].(map[string]any); q["dungeon"] != "ruins" || q["diff"] != "normal" || f["counts"].(map[string]any)["ruins:normal"] != 1.0 {
		t.Fatalf("queued: %v", f)
	}
	join(ps[1], "ruins", "normal")
	if cs[0].last("finder")["counts"].(map[string]any)["ruins:normal"] != 2.0 {
		t.Fatal("the other one waiting sees the count rise")
	}
	w.Handle(a, Input{T: "finder", Op: "leave"})
	f = cs[0].last("finder")
	if f["q"] != nil || f["counts"].(map[string]any)["ruins:normal"] != 1.0 {
		t.Fatalf("left the queue: %v", f)
	}

	w.Handle(ps[0], Input{T: "party", Op: "invite", ID: 2})
	w.Handle(ps[1], Input{T: "party", Op: "accept"})
	join(ps[0], "ruins", "normal")
	if cs[0].last("no")["why"] != errFinderParty.Error() {
		t.Fatalf("a party goes to the gate itself: %v", cs[0].last("no"))
	}
	w.Handle(ps[1], Input{T: "finder", Op: "leave"})
}

func TestFinderFormsGroups(t *testing.T) {
	w, clock, c := dungeonWorld(t)
	ps, cs := finderCrew(t, w, c, 5)
	for _, p := range ps[:2] {
		w.Handle(p, Input{T: "finder", Op: "join", Dungeon: "ruins"})
	}
	w.tickFinderAt()
	if ps[0].run != nil {
		t.Fatal("two wait for more at first")
	}
	clock.Add((finderWaitMs + 1) * time.Millisecond)
	w.tickFinderAt()
	if ps[0].run == nil || ps[0].run != ps[1].run || ps[0].party == 0 || ps[0].party != ps[1].party || ps[0].run.size != 2 {
		t.Fatal("two or more go after the wait, as a party in one run")
	}
	if cs[0].last("finder")["q"] != nil {
		t.Fatal("their queue is cleared")
	}

	// a full group goes at once; a fifth waits
	for _, p := range ps[2:] {
		w.Handle(p, Input{T: "finder", Op: "join", Dungeon: "ruins", Diff: "hard"})
		clock.Add(time.Millisecond) // the oldest go first
	}
	w.tickFinderAt()
	if ps[2].run != nil {
		t.Fatal("three are not a full group yet")
	}
	w.mu.Lock()
	extra := c
	extra.ID, extra.UUID, extra.Name, extra.Level = 9, "u-9", "Pi", 12
	w.mu.Unlock()
	nine := w.Join(&fakeConn{}, extra)
	w.Handle(nine, Input{T: "finder", Op: "join", Dungeon: "ruins", Diff: "hard"})
	clock.Add(time.Millisecond)
	w.mu.Lock()
	extra.ID, extra.UUID, extra.Name = 10, "u-10", "Pj"
	w.mu.Unlock()
	ten := w.Join(&fakeConn{}, extra)
	w.Handle(ten, Input{T: "finder", Op: "join", Dungeon: "ruins", Diff: "hard"})
	w.tickFinderAt()
	if ps[2].run == nil || ps[2].run.size != 4 || ps[2].run.diff != "hard" {
		t.Fatal("four go at once")
	}
	if len(w.fq) != 1 {
		t.Fatalf("the fifth keeps waiting: %v", w.fq)
	}
}

func TestWorldBossFinder(t *testing.T) {
	w, _, c := dungeonWorld(t)
	ps, cs := finderCrew(t, w, c, 3)
	a, b, d := ps[0], ps[1], ps[2]
	w.Handle(a, Input{T: "finder", Op: "wblist", Boss: "no_such_boss"})
	if cs[0].last("no")["why"] != errNoBossList.Error() {
		t.Fatalf("unknown boss: %v", cs[0].last("no"))
	}
	w.Handle(a, Input{T: "finder", Op: "wblist", Boss: "act:raid"})
	if cs[0].last("no")["why"] != "Requires level 60" {
		t.Fatalf("activity level: %v", cs[0].last("no"))
	}
	w.Handle(a, Input{T: "finder", Op: "wblist", Boss: "act:guild_siege"})
	w.mu.Lock()
	a.char.Level = 40
	w.mu.Unlock()
	w.Handle(a, Input{T: "finder", Op: "wblist", Boss: "act:guild_siege"})
	if cs[0].last("no")["why"] != errNeedGuild.Error() {
		t.Fatalf("a siege needs a guild: %v", cs[0].last("no"))
	}
	boss := w.deps.Data.WorldBosses.List[0].Type
	w.Handle(a, Input{T: "finder", Op: "wblist", Boss: boss})
	f := cs[0].last("wbfind")
	list := f["list"].([]any)
	if f["mine"] != boss || len(list) != 1 || list[0].(map[string]any)["leader"] != a.char.Name {
		t.Fatalf("listed: %v", f)
	}
	w.Handle(b, Input{T: "finder", Op: "wbstate"})
	if bl := cs[1].last("wbfind"); bl["mine"] != nil || len(bl["list"].([]any)) != 1 {
		t.Fatalf("another sees it: %v", bl)
	}

	w.Handle(b, Input{T: "finder", Op: "wbjoin", ID: 77})
	if cs[1].last("no")["why"] != errNoListing.Error() {
		t.Fatal("no such listing")
	}
	w.Handle(b, Input{T: "finder", Op: "wbjoin", ID: a.char.ID})
	if a.party == 0 || a.party != b.party || len(w.parties[a.party].members) != 2 || w.parties[a.party].leader != a.char.ID {
		t.Fatal("joining founds the leader's party and joins it")
	}
	if cs[1].last("wbfind")["mine"] != boss {
		t.Fatal("the joiner sees its listing")
	}
	w.Handle(b, Input{T: "finder", Op: "wbjoin", ID: a.char.ID})
	if cs[1].last("no")["why"] != errLeaveFirst.Error() {
		t.Fatal("leave first")
	}
	w.Handle(b, Input{T: "finder", Op: "wblist", Boss: boss})
	if cs[1].last("no")["why"] != errNotLeader.Error() {
		t.Fatal("only the leader lists")
	}

	// a full party refuses; unlisting and a leader who left drop the listing
	for i := int64(3); i <= 5; i++ {
		w.mu.Lock()
		w.parties[a.party].members = append(w.parties[a.party].members, 100+i)
		w.mu.Unlock()
	}
	w.Handle(d, Input{T: "finder", Op: "wbjoin", ID: a.char.ID})
	if cs[2].last("no")["why"] != errPartyFull.Error() {
		t.Fatalf("full: %v", cs[2].last("no"))
	}
	w.Handle(a, Input{T: "finder", Op: "wbunlist"})
	if len(cs[0].last("wbfind")["list"].([]any)) != 0 || cs[0].last("wbfind")["mine"] != nil {
		t.Fatal("unlisted")
	}
	w.Handle(d, Input{T: "finder", Op: "wblist", Boss: boss})
	w.Leave(d)
	w.Handle(a, Input{T: "finder", Op: "wbstate"})
	if len(cs[0].last("wbfind")["list"].([]any)) != 0 {
		t.Fatal("a leader who logs off takes the listing with them")
	}
}

func TestPartyMerge(t *testing.T) {
	w, clock, c := dungeonWorld(t)
	ps, cs := finderCrew(t, w, c, 6)
	team := func(l, m *Player) {
		w.Handle(l, Input{T: "party", Op: "invite", ID: m.char.ID})
		w.Handle(m, Input{T: "party", Op: "accept"})
	}
	team(ps[0], ps[1])
	team(ps[2], ps[3])
	a, a2, b, b2, solo := ps[0], ps[1], ps[2], ps[3], ps[4]

	w.Handle(a2, Input{T: "party", Op: "merge", ID: b2.char.ID})
	if cs[1].last("no")["why"] != errNotLeader.Error() {
		t.Fatal("only a leader asks")
	}
	w.Handle(a, Input{T: "party", Op: "merge", ID: ps[5].char.ID})
	if cs[0].last("no")["why"] != errNoMerge.Error() {
		t.Fatal("a lone player is invited, not merged")
	}
	w.Handle(a, Input{T: "party", Op: "merge", ID: b2.char.ID})
	ask := cs[2].last("pmerge")
	if ask == nil || ask["from"] != a.char.Name || ask["id"] != float64(a.char.ID) || ask["n"] != 2.0 || cs[3].last("pmerge") != nil {
		t.Fatalf("the target's leader is asked, not the member: %v", ask)
	}
	w.Handle(b2, Input{T: "party", Op: "mergeyes"})
	if cs[3].last("no")["why"] != errMergeGone.Error() {
		t.Fatal("only the asked leader answers")
	}
	w.Handle(b, Input{T: "party", Op: "mergeyes"})
	if a.party != b.party || a2.party != b.party || len(w.parties[b.party].members) != 4 || w.parties[b.party].leader != b.char.ID {
		t.Fatal("everyone joins the asked party, whose leader stays")
	}
	if len(w.parties) != 1 {
		t.Fatalf("the old party is gone: %d", len(w.parties))
	}

	// too many together; a decline; an expired ask
	w.Handle(solo, Input{T: "party", Op: "merge", ID: b.char.ID})
	if solo.party != 0 {
		t.Fatal("asking never moves anyone before the answer")
	}
	w.Handle(b, Input{T: "party", Op: "mergeno"})
	if cs[4].last("sys") == nil || solo.party != 0 {
		t.Fatal("declined")
	}
	w.Handle(solo, Input{T: "party", Op: "merge", ID: b.char.ID})
	clock.Add((mergeAskMs + 1) * time.Millisecond)
	w.Handle(b, Input{T: "party", Op: "mergeyes"})
	if cs[2].last("no")["why"] != errMergeGone.Error() || solo.party != 0 {
		t.Fatal("an old ask lapses")
	}
	w.Handle(solo, Input{T: "party", Op: "merge", ID: b.char.ID})
	w.Handle(b, Input{T: "party", Op: "mergeyes"})
	if len(w.parties[b.party].members) != 5 {
		t.Fatal("a lone player can be merged in")
	}
	w.Handle(ps[5], Input{T: "party", Op: "merge", ID: b.char.ID})
	if want := "Together you would be 6; a party holds at most 5"; cs[5].last("no")["why"] != want {
		t.Fatalf("too many: %v", cs[5].last("no"))
	}
}

func TestNearbyListsLeaders(t *testing.T) {
	w, _, c := dungeonWorld(t)
	ps, cs := finderCrew(t, w, c, 3)
	w.mu.Lock()
	for _, p := range ps {
		p.x, p.y = ps[0].x, ps[0].y
	}
	w.mu.Unlock()
	w.Handle(ps[1], Input{T: "party", Op: "invite", ID: 3})
	w.Handle(ps[2], Input{T: "party", Op: "accept"})
	w.Handle(ps[0], Input{T: "party", Op: "nearby"})
	rows := cs[0].last("pnear")["list"].([]any)
	for _, r := range rows {
		r := r.(map[string]any)
		if r["id"] == 2.0 && (r["leader"] != true || r["party"] != 2.0 || r["hostile"] != false) {
			t.Fatalf("the leader's row: %v", r)
		}
		if r["id"] == 3.0 && r["leader"] != false {
			t.Fatalf("a member is not the leader: %v", r)
		}
	}
	if len(rows) != 2 {
		t.Fatalf("two others near: %v", rows)
	}
}
