package world

import (
	"testing"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/journal"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/gamedata"
)

const dayDur = 24 * time.Hour

// jrWorld is one level-30 player on a settable clock that starts on a Monday (UTC day 4 is a Monday).
func jrWorld(t *testing.T) (*World, *Player, *fakeConn, *testClock) {
	t.Helper()
	w, _, c := setup(t)
	clock := &testClock{now: time.UnixMilli(4 * 86_400_000)}
	w.deps.Now = clock.Now
	c.Level = 30
	conn := &fakeConn{}
	p := w.Join(conn, c)
	return w, p, conn, clock
}

func jrRefused(conn *fakeConn, want error) bool { return conn.last("no")["why"] == want.Error() }

func TestJournalLoginStreak(t *testing.T) {
	w, p, conn, clock := jrWorld(t)
	r := w.jr()
	j := conn.last("journal")["j"].(map[string]any)
	if l := j["l"].(map[string]any); l["streak"] != 1.0 || l["claimed"] != false {
		t.Fatalf("a first login starts the streak: %v", l)
	}
	gold, potions := p.char.Gold, p.bag.CountBase("hp_potion")
	w.Handle(p, Input{T: "journal", Op: "login"})
	if want := r.LoginGold(0, 30); p.char.Gold != gold+want || p.bag.CountBase("hp_potion") != potions+5 {
		t.Fatalf("day 1 pays %d gold and 5 hp potions: %d", want, p.char.Gold-gold)
	}
	w.Handle(p, Input{T: "journal", Op: "login"})
	if !jrRefused(conn, errLoginDone) {
		t.Fatal("once a day")
	}
	for day := 2; day <= 8; day++ { // a login every day: the streak runs 1..7 and starts over
		clock.Add(dayDur)
		w.sendJournal(p)
		if want := (day-1)%7 + 1; p.life.J.L.Streak != want || p.life.J.L.Claimed {
			t.Fatalf("day %d streak %d, want %d", day, p.life.J.L.Streak, want)
		}
	}
	if p.life.J.C["login"] != 8 {
		t.Fatalf("logins are counted: %d", p.life.J.C["login"])
	}
	clock.Add(2 * dayDur) // a missed day breaks it
	w.sendJournal(p)
	if p.life.J.L.Streak != 1 || p.life.J.L.Claimed {
		t.Fatalf("a missed day starts over: %+v", p.life.J.L)
	}
}

func TestJournalMissionsChestsAndRollover(t *testing.T) {
	w, p, conn, clock := jrWorld(t)
	r := w.jr()
	s := &p.life.J
	if len(s.D.M) != r.Per["daily"] || len(s.W.M) != r.Per["weekly"] || len(s.Mo.M) != r.Per["monthly"] {
		t.Fatalf("every period starts with its missions: %d %d %d", len(s.D.M), len(s.W.M), len(s.Mo.M))
	}
	for _, m := range s.D.M {
		if def, _ := r.Mission(m.ID); !counted[def.Kind] {
			t.Fatalf("only kinds this server counts are drawn: %s", m.ID)
		}
	}
	s.D.M = []journal.Mission{{ID: "d_kill"}, {ID: "d_elite"}}
	w.Handle(p, Input{T: "journal", Op: "claim", Kind: "daily", I: 0})
	if !jrRefused(conn, errMissionOpen) {
		t.Fatal("a mission must be finished")
	}
	w.Handle(p, Input{T: "journal", Op: "chest", Kind: "daily"})
	if !jrRefused(conn, errChestShut) {
		t.Fatal("the chest wants every mission")
	}
	w.track(p, "kill", 1000)
	if s.D.M[0].P != 200 || s.C["kill"] != 1000 || s.D.M[1].P != 0 {
		t.Fatalf("progress is capped at the target and counts per kind: %+v %v", s.D.M, s.C)
	}
	gold, exp := p.char.Gold, p.char.Exp
	w.Handle(p, Input{T: "journal", Op: "claim", Kind: "daily", I: 0})
	rw := r.MissionReward("daily", 30, "kill")
	if p.char.Gold != gold+rw.Gold || p.char.Exp <= exp || !s.D.M[0].Done || s.C["mission"] != 1 {
		t.Fatalf("the claim pays gold %d and EXP %d: gold %d", rw.Gold, rw.Exp, p.char.Gold-gold)
	}
	w.Handle(p, Input{T: "journal", Op: "claim", Kind: "daily", I: 0})
	if !jrRefused(conn, errClaimed) {
		t.Fatal("claimed once")
	}
	w.Handle(p, Input{T: "journal", Op: "claim", Kind: "daily", I: 9})
	if !jrRefused(conn, errNoMission) {
		t.Fatal("no such mission")
	}
	w.track(p, "elite", 5)
	stones := p.bag.CountBase(item.StoneItem)
	w.Handle(p, Input{T: "journal", Op: "chest", Kind: "daily"})
	if !s.D.C || p.char.Gold <= gold+rw.Gold || p.bag.CountBase(item.StoneItem) != stones+3 {
		t.Fatal("the finished day opens its chest: 3 stones")
	}
	w.Handle(p, Input{T: "journal", Op: "chest", Kind: "daily"})
	if !jrRefused(conn, errClaimed) {
		t.Fatal("the chest opens once")
	}
	if got := conn.last("journal")["j"].(map[string]any)["d"].(map[string]any); got["c"] != true {
		t.Fatalf("the client is told: %v", got)
	}

	// Tomorrow: new daily missions, the week and month stay.
	weekAt, monthAt := s.W.At, s.Mo.At
	clock.Add(dayDur)
	w.sendJournal(p)
	if s.D.At != journal.Day(w.nowMs()) || s.D.C || s.D.M[0].Done || s.W.At != weekAt || s.Mo.At != monthAt {
		t.Fatalf("a new day: %+v", s.D)
	}
	// Next Monday: a new week (and the day after Sunday is its first day).
	clock.Add(6 * dayDur)
	w.sendJournal(p)
	if s.W.At != weekAt+1 {
		t.Fatalf("a new week: %d -> %d", weekAt, s.W.At)
	}
	// Level 30 gets the armament shard in the daily chest.
	if r.ChestReward("daily", 30).Items[1].Base != "arm_shard" {
		t.Fatal("arm shard from level 30")
	}
}

func TestJournalAchievementsTitlesAndSurvivesRestart(t *testing.T) {
	w, p, conn, _ := jrWorld(t)
	s := &p.life.J
	w.Handle(p, Input{T: "journal", Op: "title", Key: "kill_1k"})
	if !jrRefused(conn, errNoTitle) {
		t.Fatal("a title must be earned")
	}
	atk := p.stats.Atk
	w.track(p, "kill", 1000)
	if !slicesHas(s.A, "kill_100") || !slicesHas(s.A, "kill_1k") || slicesHas(s.A, "kill_10k") || !slicesHas(s.A, "level_30") {
		t.Fatalf("achievements follow the counters: %v", s.A)
	}
	w.Handle(p, Input{T: "journal", Op: "title", Key: "kill_1k"})
	if s.Ti != "kill_1k" || p.stats.Atk <= atk {
		t.Fatalf("the title's +1%% attack: %v -> %v", atk, p.stats.Atk)
	}
	w.Handle(p, Input{T: "journal", Op: "title", Key: ""})
	if s.Ti != "" || p.stats.Atk != atk {
		t.Fatal("no title takes the bonus away")
	}
	w.Handle(p, Input{T: "journal", Op: "title", Key: "kill_1k"})
	w.saves.Wait()
	w.mu.Lock()
	saved := p.progress()
	w.mu.Unlock()
	ch := p.char
	ch.Life = saved.Life
	w.Leave(p)
	q := w.Join(&fakeConn{}, ch)
	if q.life.J.Ti != "kill_1k" || q.life.J.C["kill"] != 1000 || len(q.life.J.D.M) == 0 {
		t.Fatalf("the journal is kept: %+v", q.life.J)
	}
}

func TestJournalCodexBonus(t *testing.T) {
	w, p, _, _ := jrWorld(t)
	r := w.jr()
	zone := "eldoria"
	for _, id := range r.CodexSets[zone] {
		p.life.J.K[id] = w.codexNeed(id)
	}
	last := r.CodexSets[zone][0]
	p.life.J.K[last]-- // one kill short of the card
	hp := p.stats.MaxHP
	m := &monster{def: w.deps.Data.Monsters[last]}
	w.trackKill(p, m, []*Player{p})
	if p.life.J.C["codex"] != 1 || p.stats.MaxHP <= hp {
		t.Fatalf("a finished region counts and adds its bonus: %v %v", p.life.J.C, p.stats.MaxHP)
	}
}

func TestJournalDailyStoneFlag(t *testing.T) {
	w, p, conn, clock := jrWorld(t)
	sd := func() float64 {
		return conn.last("journal")["j"].(map[string]any)["s"].(map[string]any)["sd"].(float64)
	}
	w.sendJournal(p)
	if sd() != -1 {
		t.Fatalf("not taken yet: %v", sd())
	}
	w.Handle(p, Input{T: "inv", Op: "dailystone"})
	if sd() != float64(journal.Day(w.nowMs())) {
		t.Fatalf("the journal reports today as taken: %v", sd())
	}
	clock.Add(dayDur)
	w.sendJournal(p)
	if sd() == float64(journal.Day(w.nowMs())) {
		t.Fatal("tomorrow it can be taken again")
	}
}

func TestOmenOfTheDay(t *testing.T) {
	w, p, conn, clock := jrWorld(t)
	r := w.jr()
	om := conn.last("omen")
	if om["id"] != r.OmenAt(w.nowMs()).ID || om["end"] != float64(5*86_400_000) {
		t.Fatalf("the omen of the day ends at midnight UTC: %v", om)
	}
	// Find the days of two omens and check their numbers.
	for d := int64(0); d < 40; d++ {
		clock.now = time.UnixMilli(d * 86_400_000)
		switch r.OmenAt(w.nowMs()).ID {
		case "lucky_forge":
			if got := w.upgradeChance(50); got != 52 {
				t.Fatalf("Lucky Forge adds 2 points: %v", got)
			}
			if got := w.upgradeChance(99); got != 100 {
				t.Fatalf("and never passes 100: %v", got)
			}
		case "merchants_star":
			if w.omenMul("merchants_star", "sell") != 1.05 {
				t.Fatal("merchants pay 5% more")
			}
		case "fair_winds":
			if w.omenQty(10, "fair_winds", "gather") < 10 {
				t.Fatal("never fewer")
			}
		default:
			if w.upgradeChance(50) != 50 {
				t.Fatal("other days leave the chance alone")
			}
		}
	}
	w.tickJournal(clock.now.UnixMilli())
	if conn.last("omen")["id"] != r.OmenAt(w.nowMs()).ID {
		t.Fatal("a new day announces its omen")
	}
	_ = p
}

func TestDungeonEntries(t *testing.T) {
	w, clock, c := dungeonWorld(t)
	conn := &fakeConn{}
	p := atRuinsGate(t, w, conn, c)
	gate := func() {
		w.mu.Lock()
		host, g, _ := w.deps.Data.GateOf("ruins")
		w.transfer(p, host, gamedata.TileCenter(g.TX), gamedata.TileCenter(g.TY+1))
		w.mu.Unlock()
	}
	enter := func() *dungeonRun {
		w.Handle(p, Input{T: "dng", Op: "enter", Key: "ruins", Diff: "normal"})
		if p.run == nil {
			t.Fatalf("not in the dungeon: %v", conn.last("no"))
		}
		return p.run
	}
	leave := func() {
		w.mu.Lock()
		w.leaveRun(p)
		w.mu.Unlock()
		gate()
	}
	entries := w.jr().Entries
	if r := enter(); r.dry[p.char.ID] || p.life.RW.DG != 0 {
		t.Fatal("the first run of a dungeon is free")
	}
	leave()
	p.life.RW.First = []string{"ruins"} // it has been cleared before
	for i := 1; i <= entries; i++ {
		if r := enter(); r.dry[p.char.ID] || p.life.RW.DG != i {
			t.Fatalf("run %d spends an entry: dg %d", i, p.life.RW.DG)
		}
		leave()
	}
	r := enter()
	if !r.dry[p.char.ID] || p.life.RW.DG != entries {
		t.Fatal("with none left the run is dry and spends nothing")
	}
	w.mu.Lock()
	exp, gold := p.char.Exp, p.char.Gold
	for _, m := range r.z.monsters {
		if m.stage == 1 && m.alive() {
			r.z.hurtMonster(m, p, m.hp, w.nowMs())
			break
		}
	}
	w.mu.Unlock()
	if p.char.Exp != exp || p.char.Gold != gold {
		t.Fatal("a dry run gives no EXP, gold or loot")
	}
	if p.life.J.C["kill"] != 1 {
		t.Fatal("but the kill still counts")
	}
	if rw := conn.last("life")["life"].(map[string]any)["rw"].(map[string]any); rw["dg"] != float64(entries) || rw["claim"] != true {
		t.Fatalf("the client reads the entries: %v", rw)
	}
	leave()

	clock.Add(dayDur) // a new day
	if r := enter(); r.dry[p.char.ID] || p.life.RW.DG != 1 {
		t.Fatalf("entries come back each day: dg %d", p.life.RW.DG)
	}
	leave()
	w.Handle(p, Input{T: "life", Op: "dgclaim", On: false})
	if r := enter(); !r.dry[p.char.ID] || p.life.RW.DG != 1 {
		t.Fatal("with entries switched off a run gives nothing and spends nothing")
	}
	if rw := conn.last("life")["life"].(map[string]any)["rw"].(map[string]any); rw["claim"] != false {
		t.Fatal("the client sees the switch")
	}
	leave()
	w.Handle(p, Input{T: "life", Op: "dgclaim", On: true})
	p.life.RW.First = nil

	// A cleared run is the first clear: it counts once and the dungeon costs entries afterwards.
	r = enter()
	w.mu.Lock()
	for range r.last() {
		clearStage(w, p)
	}
	room := r.m.Rooms[w.deps.Data.Dungeons.BossRoom]
	p.x, p.y = gamedata.TileCenter(room.CX), gamedata.TileCenter(room.CY)
	w.tickDungeons(w.nowMs())
	clearStage(w, p)
	w.mu.Unlock()
	if r.state != "cleared" || !slicesHas(p.life.RW.First, "ruins") || p.life.J.C["dungeon"] != 1 {
		t.Fatalf("cleared: %s %v %v", r.state, p.life.RW.First, p.life.J.C)
	}
}

func TestGuildWeeklyGoalsAndDailyMissions(t *testing.T) {
	w, _, g, a, b, ca, _, clock := ecoGuild(t)
	r := w.jr()
	now := w.nowMs()
	goals, prog := w.goalsFor(g, now)
	if len(goals) != r.GoalsPerWeek || len(prog) != r.GoalsPerWeek {
		t.Fatalf("three goals a week: %d", len(goals))
	}
	if view := ca.last("guild")["guild"].(map[string]any)["goals"].([]any); len(view) != 3 {
		t.Fatalf("the guild view lists them: %v", view)
	}
	gold, bgold := a.char.Gold, b.char.Gold
	lvl, exp := g.Level, g.Exp
	first := goals[0]
	kind := map[string]string{"kills": "kill", "dungeons": "dungeon", "quests": "quest", "bosses": "boss"}[first.Kind]
	w.track(a, kind, first.N-1)
	if g.goals.P[0] != first.N-1 || a.char.Gold != gold {
		t.Fatal("progress counts for the whole guild, nothing is paid yet")
	}
	w.track(b, kind, 5) // another member finishes it
	if g.goals.P[0] != first.N || a.char.Gold != gold+r.GoalReward.Gold || b.char.Gold != bgold+r.GoalReward.Gold {
		t.Fatalf("the goal pays every member online: %d %d", a.char.Gold-gold, b.char.Gold-bgold)
	}
	if g.Level == lvl && g.Exp != exp+r.GoalReward.GuildExp {
		t.Fatalf("and the guild gets EXP: %d", g.Exp-exp)
	}
	w.track(a, kind, 3)
	if g.goals.P[0] != first.N || a.char.Gold != gold+r.GoalReward.Gold {
		t.Fatal("a finished goal pays once")
	}
	clock.Add(7 * dayDur)
	if _, prog := w.goalsFor(g, w.nowMs()); prog[0] != 0 {
		t.Fatal("a new week starts at zero")
	}

	// Daily missions: Guild Points when one is complete.
	ms := r.GuildMissions(g.ID, journal.Day(w.nowMs()))
	gp := a.life.GP.GP
	w.guildTrack(a, ms[0].Kind, ms[0].N)
	if a.life.GP.Mp[0] != ms[0].N || a.life.GP.GP != gp+r.GMPoints || a.life.GP.Mt != 1 {
		t.Fatalf("a mission pays %d Guild Points: %+v", r.GMPoints, a.life.GP)
	}
	w.guildTrack(a, ms[0].Kind, 1)
	if a.life.GP.GP != gp+r.GMPoints {
		t.Fatal("once")
	}
}
