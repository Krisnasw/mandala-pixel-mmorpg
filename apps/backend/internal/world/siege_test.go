package world

import (
	"context"
	"testing"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/gamedata"
)

// siegeWorld has Tess and Bran in the guild Night Owls and Cass in Rivals, all level 30 in Frostveil's Depths at
// the banner, on a clock that is 5 minutes into the first siege (the Depths of Frostveil).
func siegeWorld(t *testing.T) (w *World, st *fakeSeason, clock *testClock, a, b, c *Player, ca, cc *fakeConn) {
	t.Helper()
	var fp *fakeProgress
	var ch Character
	w, fp, ch = setup(t)
	_ = fp
	clock = &testClock{now: time.UnixMilli(5 * 60_000)}
	w.deps.Now = clock.Now
	guilds := newFakeGuilds()
	w.deps.Guilds, w.deps.GuildBank = guilds, guilds
	st = newFakeSeason()
	w.deps.Season, w.deps.SeasonPay = st, st
	bx, by := gamedata.TileCenter(w.deps.Data.Siege.Banner.TX), gamedata.TileCenter(w.deps.Data.Siege.Banner.TY)
	ch.Level, ch.Gold, ch.Zone, ch.X, ch.Y, ch.HasPos = 30, 5000, depthZone, bx, by, true
	ca, cb, cc2 := &fakeConn{}, &fakeConn{}, &fakeConn{}
	a = w.Join(ca, ch)
	c2 := ch
	c2.ID, c2.UUID, c2.Name = 2, "u-2", "Bran"
	b = w.Join(cb, c2)
	c3 := ch
	c3.ID, c3.UUID, c3.Name = 3, "u-3", "Cass"
	c = w.Join(cc2, c3)
	cc = cc2
	w.Handle(a, Input{T: "guild", Op: "create", Name: "Night Owls", Tag: "nite", Emblem: emblem})
	w.Handle(c, Input{T: "guild", Op: "create", Name: "Rivals", Tag: "riv", Emblem: emblem})
	g := w.guildOf(a)
	w.Handle(b, Input{T: "guild", Op: "apply", ID: g.ID})
	w.Handle(a, Input{T: "guild", Op: "review", ID: b.char.ID, Accept: true})
	if w.guildOf(b) != g || w.guildOf(c) == nil || w.guildOf(c) == g || a.zone.def.ID != depthZone {
		t.Fatal("two guilds in the Depths")
	}
	return
}

// siegeSecs runs n seconds of the clock, ticking the siege each one.
func siegeSecs(w *World, clock *testClock, n int) {
	for range n {
		clock.Add(time.Second)
		w.mu.Lock()
		w.tickSiege(w.nowMs())
		w.mu.Unlock()
	}
}

func TestSiegeSchedule(t *testing.T) {
	w, _, _, _, _, _, _, _ := siegeWorld(t)
	d := &w.deps.Data.Siege
	zone, start, end, open := w.siegeAt(0)
	if zone != d.Zones[0] || start != 0 || end != d.Ms || !open {
		t.Fatalf("the first slot: %s %d %d %v", zone, start, end, open)
	}
	if _, _, _, open := w.siegeAt(d.Ms); open {
		t.Fatal("closed when its 15 minutes are up")
	}
	zone, start, _, open = w.siegeAt(d.EveryMs*7 + 1000)
	if zone != d.Zones[2] || start != d.EveryMs*7 || !open {
		t.Fatalf("the seventh slot rotates to the third map: %s", zone)
	}
}

func TestSiegeScoringWinnerAndRewards(t *testing.T) {
	w, st, clock, a, b, c, ca, cc := siegeWorld(t)
	b.char.Level = 29 // too low to score
	w.mu.Lock()
	w.tickSiege(w.nowMs()) // the siege opens
	s := w.siege
	w.mu.Unlock()
	if s == nil || s.zone != depthZone || ca.last("ann") == nil || ca.last("siege")["siege"] == nil {
		t.Fatalf("a siege opens with an announcement: %v", ca.last("siege"))
	}
	c.x += 9 * gamedata.TileSize // Cass starts outside the ring
	siegeSecs(w, clock, 30)
	ga, gc := w.guildOf(a), w.guildOf(c)
	if s.pts[ga.ID] != 30 || s.pts[gc.ID] != 0 {
		t.Fatalf("only Tess scores, 29 is too low and Cass is outside: %v", s.pts)
	}
	c.x -= 9 * gamedata.TileSize
	siegeSecs(w, clock, 30)
	if s.pts[ga.ID] != 60 || s.pts[gc.ID] != 30 {
		t.Fatalf("Cass scores once inside: %v", s.pts)
	}
	if !s.joined[a.char.ID] || s.joined[c.char.ID] || a.life.SK != s.end {
		t.Fatalf("a minute in the ring joins, 30 seconds does not: %v", s.joined)
	}
	if a.life.GP.GP != 25 || a.life.GP.W.Ev != 1 || ca.last("sys")["text"] != "You took part in the guild siege: +25 Guild Points." {
		t.Fatalf("the siege's Guild Points: %+v", a.life.GP)
	}
	a.deadUntil = 1 // the dead do not score
	siegeSecs(w, clock, 5)
	a.deadUntil = 0
	if s.pts[ga.ID] != 60 || s.pts[gc.ID] != 35 {
		t.Fatalf("a fallen guild member scores nothing: %v", s.pts)
	}
	if l := ca.last("siege")["siege"].(map[string]any)["scores"].([]any); len(l) != 2 || l[0].(map[string]any)["tag"] != "NITE" {
		t.Fatalf("the board lists the leader first: %v", l)
	}

	clock.Set(time.UnixMilli(w.deps.Data.Siege.Ms + 1))
	w.mu.Lock()
	w.tickSiege(w.nowMs())
	w.mu.Unlock()
	w.saves.Wait()
	if w.siege != nil || ca.last("siege")["siege"] != nil {
		t.Fatal("the siege ends and the board clears")
	}
	tr := w.terr[depthZone]
	if tr == nil || tr.guild != ga.ID || tr.streak != 1 || st.terr[depthZone].GuildID != ga.ID {
		t.Fatalf("Night Owls hold it, saved: %+v", tr)
	}
	held := cc.last("territory")["held"].([]any)[0].(map[string]any)
	if held["zone"] != depthZone || held["tag"] != "NITE" || w.heldBy(ga.ID) != 1 {
		t.Fatalf("everyone is told who holds it: %v", held)
	}
	w.mu.Lock()
	if w.terrBonus(a, false) != 0.3 || w.terrBonus(a, true) != 0.1 || w.terrBonus(c, false) != 0 {
		t.Fatal("the holder's members get +30% EXP and +10% drops on the map; others nothing")
	}
	exp := w.expBonus(a, 1000)
	w.mu.Unlock()
	if exp != 1300 {
		t.Fatalf("EXP with the territory buff: %d", exp)
	}

	// The next slot of this map is five slots later: Night Owls hold it again, then Rivals take it.
	every := w.deps.Data.Siege.EveryMs
	for round, winner := range []*Player{a, c} {
		clock.Set(time.UnixMilli(every*5*int64(round+1) + 1000))
		w.mu.Lock()
		w.tickSiege(w.nowMs())
		w.mu.Unlock()
		for _, p := range []*Player{a, c} {
			p.x = gamedata.TileCenter(w.deps.Data.Siege.Banner.TX) + 9*gamedata.TileSize
		}
		winner.x = gamedata.TileCenter(w.deps.Data.Siege.Banner.TX)
		siegeSecs(w, clock, 10)
		clock.Set(time.UnixMilli(every*5*int64(round+1) + w.deps.Data.Siege.Ms + 1))
		w.mu.Lock()
		w.tickSiege(w.nowMs())
		w.mu.Unlock()
	}
	w.saves.Wait()
	if tr := w.terr[depthZone]; tr.guild != gc.ID || tr.streak != 1 || st.terr[depthZone].GuildID != gc.ID {
		t.Fatalf("Rivals took it: %+v", tr)
	}
	if w.heldBy(ga.ID) != 0 || w.heldBy(gc.ID) != 1 {
		t.Fatal("the count follows the holder")
	}
}

func TestSiegeHoldStreakTieAndEmpty(t *testing.T) {
	w, st, clock, a, b, c, _, _ := siegeWorld(t)
	b.char.Level = 29
	ga, gc := w.guildOf(a), w.guildOf(c)
	// Nobody at the banner: no holder.
	a.x += 9 * gamedata.TileSize
	c.x += 9 * gamedata.TileSize
	w.mu.Lock()
	w.tickSiege(w.nowMs())
	w.mu.Unlock()
	siegeSecs(w, clock, 5)
	clock.Set(time.UnixMilli(w.deps.Data.Siege.Ms + 1))
	w.mu.Lock()
	w.tickSiege(w.nowMs())
	w.mu.Unlock()
	if w.terr[depthZone] != nil {
		t.Fatal("an empty siege holds nothing")
	}
	// Both in the ring for the same time: a tie goes to the lower guild id, then the holder keeps it.
	a.x, c.x = a.x-9*gamedata.TileSize, c.x-9*gamedata.TileSize
	every := w.deps.Data.Siege.EveryMs
	for round := 1; round <= 2; round++ {
		clock.Set(time.UnixMilli(every*5*int64(round) + 1000))
		w.mu.Lock()
		w.tickSiege(w.nowMs())
		w.mu.Unlock()
		siegeSecs(w, clock, 10)
		clock.Set(time.UnixMilli(every*5*int64(round) + w.deps.Data.Siege.Ms + 1))
		w.mu.Lock()
		w.tickSiege(w.nowMs())
		w.mu.Unlock()
	}
	w.saves.Wait()
	if tr := w.terr[depthZone]; tr == nil || tr.guild != ga.ID || tr.streak != 2 || st.terr[depthZone].Streak != 2 {
		t.Fatalf("a tie goes to the lower id and the streak counts: %+v", tr)
	}
	// Holders survive a restart.
	w2, _, _ := setup(t)
	w2.deps.Season = st
	if err := w2.LoadTerritories(context.Background()); err != nil || w2.terr[depthZone].guild != ga.ID || w2.terr[depthZone].streak != 2 {
		t.Fatalf("loaded: %v %+v", err, w2.terr[depthZone])
	}
	_ = gc
}

func TestSiegeDailyGuildPointsAndNoGuild(t *testing.T) {
	w, _, clock, a, b, c, _, _ := siegeWorld(t)
	b.char.Level = 30
	c.life.GP.En = 0
	w.mu.Lock()
	w.guildOfChar[c.char.ID] = 0 // Cass leaves her guild: no points for her
	w.tickSiege(w.nowMs())
	w.mu.Unlock()
	siegeSecs(w, clock, 60)
	s := w.siege
	if !s.joined[a.char.ID] || !s.joined[b.char.ID] || s.joined[c.char.ID] || len(s.pts) != 1 {
		t.Fatalf("members join, a player without a guild does not: %v %v", s.joined, s.pts)
	}
	// The day's fourth siege point gift is the last: a fifth gives none.
	a.life.GP.En, a.life.GP.Ed, a.life.GP.Ek = 4, day(w.nowMs()), 0
	gp := a.life.GP.GP
	w.mu.Lock()
	w.siegeJoined(a, w.guildOf(a), s)
	w.mu.Unlock()
	if a.life.GP.GP != gp {
		t.Fatal("four siege gifts a day")
	}
}
