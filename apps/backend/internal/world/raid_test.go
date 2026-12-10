package world

import (
	"testing"
	"time"
)

func raider(w *World, c Character, id int64, name string) (*Player, *fakeConn) {
	c.ID, c.UUID, c.Name, c.Level = id, "u-"+name, name, 100
	conn := &fakeConn{}
	return w.Join(conn, c), conn
}

func lastGroups(c *fakeConn) []map[string]any {
	out := []map[string]any{}
	for _, g := range c.last("raidlobby")["list"].([]any) {
		out = append(out, g.(map[string]any))
	}
	return out
}

// openRaid has Tess open a group that Bran joins.
func openRaid(w *World, c Character) (*Player, *Player, *fakeConn) {
	a, ca := raider(w, c, 1, "Tess")
	b, _ := raider(w, c, 2, "Bran")
	w.Handle(a, Input{T: "raid", Op: "open"})
	w.Handle(b, Input{T: "raid", Op: "join", ID: int64(lastGroups(ca)[0]["id"].(float64))})
	return a, b, ca
}

// clearWave kills the current stage's monsters (listed first: a clear spawns the next stage into the same map).
func clearWave(w *World, p *Player) {
	r := p.run
	var hit []*monster
	for _, m := range r.z.monsters {
		if m.stage == r.stage+1 && m.alive() {
			hit = append(hit, m)
		}
	}
	for _, m := range hit {
		r.z.hurtMonster(m, p, m.hp, w.nowMs())
	}
}

// winRaid clears both waves and the boss.
func winRaid(w *World, p *Player) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for range 3 {
		clearWave(w, p)
	}
}

func TestRaidLobbyLifecycleAndRefusals(t *testing.T) {
	w, _, c := dungeonWorld(t)
	low := c
	low.ID, low.UUID, low.Name, low.Level = 9, "u-low", "Low", 59
	lc := &fakeConn{}
	lp := w.Join(lc, low)
	w.Handle(lp, Input{T: "raid", Op: "open"})
	if lc.last("no")["why"] != "Requires level 60" {
		t.Fatalf("below the raid level: %v", lc.last("no"))
	}

	w.deps.Data.Raid.Max = 2
	a, ca := raider(w, c, 1, "Tess")
	w.Handle(a, Input{T: "raid", Op: "open"})
	list := lastGroups(ca)
	if len(list) != 1 || list[0]["leader"] != "Tess" || list[0]["avg"] != 100.0 {
		t.Fatalf("one group led by Tess: %v", list)
	}
	w.Handle(a, Input{T: "raid", Op: "open"})
	if ca.last("no")["why"] != errRaidGroup.Error() {
		t.Fatal("one group at a time")
	}
	id := int64(list[0]["id"].(float64))
	b, cb := raider(w, c, 2, "Bran")
	w.Handle(b, Input{T: "raid", Op: "start"})
	if cb.last("no")["why"] != errRaidNoGrp.Error() {
		t.Fatal("no group, no start")
	}
	w.Handle(b, Input{T: "raid", Op: "join", ID: id + 99})
	if cb.last("no")["why"] != errRaidNone.Error() {
		t.Fatal("no such group")
	}
	w.Handle(b, Input{T: "raid", Op: "join", ID: id})
	if got := lastGroups(cb)[0]["members"].([]any); len(got) != 2 {
		t.Fatalf("Bran joined: %v", got)
	}
	d, cd := raider(w, c, 3, "Dara")
	w.Handle(d, Input{T: "raid", Op: "join", ID: id})
	if cd.last("no")["why"] != errRaidFull.Error() {
		t.Fatal("full group")
	}
	w.Handle(b, Input{T: "raid", Op: "start"})
	if cb.last("no")["why"] != errRaidLeader.Error() {
		t.Fatal("only the leader starts")
	}
	w.Handle(a, Input{T: "raid", Op: "leave"})
	if got := lastGroups(cb)[0]["leader"]; got != "Bran" {
		t.Fatalf("the next member leads: %v", got)
	}
	w.Leave(b) // logging off empties the group
	w.Handle(d, Input{T: "raid", Op: "list"})
	if len(lastGroups(cd)) != 0 {
		t.Fatal("an empty group is gone")
	}
}

func TestRaidStartWavesBossAndLimit(t *testing.T) {
	w, clock, c := dungeonWorld(t)
	a, b, ca := openRaid(w, c)
	w.Handle(a, Input{T: "raid", Op: "start"})
	r := a.run
	if r == nil || r.raid == nil || r != b.run || a.zone.def.ID != "d_raid" || len(w.raids) != 0 {
		t.Fatalf("both raiders are in the raid zone: %v", ca.last("no"))
	}
	if r.raid.boss != "raid_shadow" || r.left() != raidWaveSize(1, 2) {
		t.Fatalf("week one's boss and its first wave: %s %d", r.raid.boss, r.left())
	}
	if run := ca.last("raid")["run"].(map[string]any); run["players"] != 2.0 || run["stage"] != 1.0 || run["state"] != "active" {
		t.Fatalf("the tracker: %v", run)
	}
	if ca.last("dng") != nil {
		t.Fatal("a raid is not a dungeon tracker")
	}
	w.mu.Lock()
	clearWave(w, a)
	if r.stage != 1 || r.left() != raidWaveSize(2, 2) {
		t.Fatalf("second wave: %d %d", r.stage, r.left())
	}
	clearWave(w, a)
	if r.stage != 2 || !r.final || r.left() != 1 {
		t.Fatal("the boss comes at once")
	}
	for _, m := range r.z.monsters {
		if m.alive() && m.def.ID == "raid_shadow" {
			if want := int(float64(w.deps.Data.Monsters["raid_shadow"].HP)*raidHPScale(2) + 0.5); m.def.HP != want {
				t.Fatalf("boss health for two raiders: %d, want %d", m.def.HP, want)
			}
		}
	}
	w.mu.Unlock()

	clock.Add(raidLimitMs * time.Millisecond)
	w.tickDungeons(w.nowMs())
	if run := ca.last("raid")["run"].(map[string]any); run["state"] != "over" {
		t.Fatalf("not won in time: %v", run)
	}
	clock.Add(time.Duration(w.deps.Data.Dungeons.CloseMs) * time.Millisecond)
	w.tickDungeons(w.nowMs())
	if a.run != nil || a.zone.def.ID == "d_raid" || ca.last("raid")["run"] != nil || len(w.runs) != 0 {
		t.Fatal("the raid closes and sends everyone out")
	}
	if a.life.RW.RD != 0 {
		t.Fatal("a lost raid pays nothing")
	}
}

func TestRaidWinPaysOncePerDayWithDivine(t *testing.T) {
	w, clock, c := dungeonWorld(t)
	w.deps.Rand = constRand(0) // every chance hits, so the Divine roll does
	a, _, _ := openRaid(w, c)
	conn := a.conn.(*fakeConn)
	w.Handle(a, Input{T: "raid", Op: "start"})
	winRaid(w, a)
	if !a.run.raid.won || a.life.RW.RD != 1 {
		t.Fatalf("won and rewarded: %v", a.life.RW)
	}
	divine := func() (n int) {
		for _, it := range a.bag.Inv {
			if it.Rar == w.deps.Data.Items.Divine {
				n++
			}
		}
		return n
	}
	if divine() != 1 {
		t.Fatalf("one Divine piece: %d", divine())
	}
	if run := conn.last("raid")["run"].(map[string]any); run["state"] != "won" || run["stage"] != 3.0 {
		t.Fatalf("the tracker shows the win: %v", run)
	}
	if rw := conn.last("life")["life"].(map[string]any)["rw"].(map[string]any); rw["rd"] != float64(1) {
		t.Fatalf("the client sees its raid reward spent: %v", rw["rd"])
	}

	// A second clear the same UTC day gives nothing.
	clock.Add(time.Duration(w.deps.Data.Dungeons.CloseMs) * time.Millisecond)
	w.tickDungeons(w.nowMs())
	w.Handle(a, Input{T: "raid", Op: "open"})
	w.Handle(a, Input{T: "raid", Op: "start"})
	winRaid(w, a)
	if divine() != 1 || a.life.RW.RD != 1 { // the wave monsters still drop their own loot
		t.Fatal("one rewarded clear a day")
	}

	// The next day pays again.
	clock.Add(time.Duration(w.deps.Data.Dungeons.CloseMs) * time.Millisecond)
	w.tickDungeons(w.nowMs())
	clock.Add(24 * time.Hour)
	w.Handle(a, Input{T: "raid", Op: "open"})
	w.Handle(a, Input{T: "raid", Op: "start"})
	winRaid(w, a)
	if a.life.RW.RD != 1 || divine() != 2 {
		t.Fatalf("a new day, a new reward: rd %d, divine %d", a.life.RW.RD, divine())
	}
}

func TestRaidNoDivineWhenTheRollMisses(t *testing.T) {
	w, _, c := dungeonWorld(t)
	w.deps.Rand = constRand(0.99)
	a, _, _ := openRaid(w, c)
	w.Handle(a, Input{T: "raid", Op: "start"})
	winRaid(w, a)
	for _, it := range a.bag.Inv {
		if it.Rar == w.deps.Data.Items.Divine {
			t.Fatalf("no Divine piece: %+v", it)
		}
	}
	if a.life.RW.RD != 1 {
		t.Fatal("still rewarded")
	}
}

func TestRaidBossOfWeek(t *testing.T) {
	w, _, _ := dungeonWorld(t)
	for i, want := range []string{"raid_shadow", "raid_briar", "raid_tyrant", "raid_unmaker", "raid_shadow"} {
		if got := w.raidBossOfWeek(int64(i)*raidWeekMs + 5); got != want {
			t.Fatalf("week %d: %s, want %s", i, got, want)
		}
	}
}
