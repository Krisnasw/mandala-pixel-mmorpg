package world

import (
	"testing"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/journal"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/quest"
)

// seedMission makes kind the only daily mission and returns a reader of its progress.
func seedMission(w *World, p *Player, kind string) func() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	p.life.J.D.M = []journal.Mission{{ID: "d_" + kind}}
	return func() int { return p.life.J.D.M[0].P }
}

// seedMonthly is seedMission for the kinds only the monthly list has (a class trial, a reroll).
func seedMonthly(w *World, p *Player, kind string) func() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	p.life.J.Mo.M = []journal.Mission{{ID: "m_" + kind}}
	return func() int { return p.life.J.Mo.M[0].P }
}

func TestMissionContextFlagsDecideWhatIsOffered(t *testing.T) {
	w, p, _, _ := jrWorld(t)
	offer := func(kind string) bool {
		k := w.jr().Kinds
		for _, d := range k {
			if d.Kind == kind {
				return w.offered(p)(d)
			}
		}
		t.Fatalf("no kind %s", kind)
		return false
	}
	if offer("pet") || offer("expedition") {
		t.Fatal("pet missions need a pet")
	}
	compPet(p, "a", "ember_kit", 1, 0, 60)
	if !offer("pet") || !offer("expedition") {
		t.Fatal("a pet opens them")
	}
	if !w.deps.Data.Abilities.SharedRunes(p.char.Job) {
		t.Skip("class-rune job")
	}
	if offer("rune") {
		t.Fatal("rune missions need a rune")
	}
	p.build.Runes.Lv = map[string]int{"fire": 1}
	if !offer("rune") {
		t.Fatal("a rune opens them")
	}
	// The trial of the next stage: open from its level, closed once done.
	q := w.deps.Data.Quests.Def("prog_" + p.char.Job + "_" + "2")
	p.char.Stage, p.char.Level = 1, q.Level-1
	if offer("trial") {
		t.Fatal("below the trial's level")
	}
	p.char.Level = q.Level
	if !offer("trial") {
		t.Fatal("at the trial's level")
	}
	p.quests.Done[q.ID] = quest.Done{N: 1}
	if offer("trial") {
		t.Fatal("a trial already done")
	}
}

func TestPetMissionCountsFeedingAndExpeditions(t *testing.T) {
	w, clock, p, _ := compPlayer(t)
	pet := seedMission(w, p, "pet")
	compPet(p, "t", "ember_kit", 1, 0, 60)
	compPet(p, "food", "ember_kit", 1, 0, 60)
	compPet(p, "away", "moss_sprout", 1, 0, 40)
	compOp(w, p, "feed", Input{UID: "t", Food: "food"})
	if pet() != 1 {
		t.Fatalf("a feeding counts: %d", pet())
	}
	exp := seedMission(w, p, "expedition")
	compOp(w, p, "exsend", Input{UID: "away", Zone: "eldoria", H: 4})
	clock.Add(5 * time.Hour)
	compOp(w, p, "exclaim", Input{UID: "away"})
	if exp() != 1 {
		t.Fatalf("a claimed expedition counts: %d", exp())
	}
}

func TestPetLevelUpCountsForThePetMission(t *testing.T) {
	w, _, p, _ := compPlayer(t)
	compPet(p, "a", "ember_kit", 1, 0, 60)
	compOp(w, p, "summon", Input{UID: "a"})
	pet := seedMission(w, p, "pet")
	w.mu.Lock()
	w.petExp(p, 1_000_000)
	w.mu.Unlock()
	if p.comp.ByUID("a").Level < 2 || pet() < 1 {
		t.Fatalf("each level-up counts: level %d, %d", p.comp.ByUID("a").Level, pet())
	}
}

func TestRerollMissionCountsAReroll(t *testing.T) {
	w, p, _, _, _ := joinLife(t, `{}`)
	w.deps.Rand = constRand(0.5)
	rerollItem(t, w, p)
	w.mu.Lock()
	p.char.Gold = 1e9
	p.life.Act.N = 1e6
	w.mu.Unlock()
	n := seedMonthly(w, p, "reroll")
	life(w, p, "reroll", Input{UID: "rr-1"})
	if n() != 1 {
		t.Fatalf("a reroll counts: %d", n())
	}
}

func TestRuneMissionCountsRuneCasts(t *testing.T) {
	w, _, c := setup(t)
	c.Job = "mage"
	conn := &fakeConn{}
	p := w.Join(conn, c)
	standBy(t, w, p, "runesmith:eldoria")
	w.Handle(p, Input{T: "inv", Op: "buyrune", El: ptr("fire")})
	m := fightSpot(t, w, p, 1)[0]
	w.Handle(p, Input{T: "rune", Slot2: 0, El: ptr("fire")})
	n := seedMission(w, p, "rune")
	w.mu.Lock()
	p.gcdUntil = 0
	w.mu.Unlock()
	w.Handle(p, Input{T: "use", A: "fireball", TID: m.id})
	if n() != 1 {
		t.Fatalf("a rune cast counts: %d (%v)", n(), conn.last("no"))
	}
}

func TestTrialAndRepMissionsCountATurnIn(t *testing.T) {
	w, _, c := setup(t)
	c.Level = 60
	p := w.Join(&fakeConn{}, c)
	q := w.deps.Data.Quests.Def("prog_" + p.char.Job + "_2")
	w.mu.Lock()
	p.quests.Active[q.ID] = &quest.Active{P: make([]int, len(q.Objectives))}
	for i, o := range q.Objectives {
		p.quests.Active[q.ID].P[i] = o.N
	}
	p.life.J.D.M = []journal.Mission{{ID: "d_rep"}}
	p.life.J.Mo.M = []journal.Mission{{ID: "m_trial"}}
	w.mu.Unlock()
	standBy(t, w, p, q.GiverID())
	w.Handle(p, Input{T: "quest", Op: "turnin", Key: q.ID})
	if p.quests.Done[q.ID].N != 1 {
		t.Fatal("the trial is handed in")
	}
	if p.life.J.Mo.M[0].P != 1 {
		t.Fatalf("a finished class trial counts: %d", p.life.J.Mo.M[0].P)
	}
	if want := 0; len(q.Reward.Rep) > 0 {
		for _, r := range q.Reward.Rep {
			want += r.N
		}
		if p.life.J.D.M[0].P != want {
			t.Fatalf("reputation gained counts: %d, want %d", p.life.J.D.M[0].P, want)
		}
	}
}

func TestSageTitleCountsTheMentorCounter(t *testing.T) {
	w, f, a, _, _, _ := mentorPair(t)
	f.view.Stats.Points = 50
	w.Handle(a, Input{T: "mentor", Op: "list"})
	w.saves.Wait()
	w.Handle(a, Input{T: "mentor", Op: "buy", Item: "sage"})
	w.saves.Wait()
	if a.life.J.C["mentor"] != 1 {
		t.Fatalf("the Sage title counts for its achievement: %v", a.life.J.C)
	}
}

// omenDay moves the clock to a day with the omen and returns it.
func omenDay(t *testing.T, w *World, clock *testClock, id string, hour int64) {
	t.Helper()
	for d := int64(0); d < 60; d++ {
		if w.jr().OmenAt(d*86_400_000).ID == id {
			clock.Set(time.UnixMilli(d*86_400_000 + hour*3_600_000))
			return
		}
	}
	t.Fatalf("no day has the %s omen", id)
}

func TestWanderersDayMovesYouFaster(t *testing.T) {
	w, p, conn, clock := jrWorld(t)
	omenDay(t, w, clock, "wanderers_day", 12)
	w.refreshStats(p.char.ID)
	base := p.stats.MoveMul
	omenDay(t, w, clock, "fair_winds", 12)
	w.refreshStats(p.char.ID)
	plain := p.stats.MoveMul
	if base != clampRound(plain*1.05) {
		t.Fatalf("5%% faster on Wanderer's Day: %v vs %v", base, plain)
	}
	if got := conn.last("stats")["stats"].(map[string]any)["moveMul"]; got != plain {
		t.Fatalf("the client moves by what the stats message says: %v", got)
	}
	omenDay(t, w, clock, "wanderers_day", 12)
	w.omenDay = -1
	w.tickJournal(clock.now.UnixMilli())
	if p.stats.MoveMul != base {
		t.Fatalf("the new day refreshes the stats: %v", p.stats.MoveMul)
	}
}

func clampRound(v float64) float64 { return float64(int64(v*1000+0.5)) / 1000 }

func TestEmberSkyBoostsFireRunes(t *testing.T) {
	w, _, _, clock := jrWorld(t)
	omenDay(t, w, clock, "ember_sky", 12)
	if w.omenMul("ember_sky", "fire") != 1.05 {
		t.Fatal("fire runes hit 5% harder")
	}
	omenDay(t, w, clock, "fair_winds", 12)
	if w.omenMul("ember_sky", "fire") != 1 {
		t.Fatal("not on other days")
	}
}

func TestRestlessDeadFavoursDarkDrops(t *testing.T) {
	w, _, _, clock := jrWorld(t)
	if !isDark("ash_wraith") || !isDark("grave_hound") || isDark("mossling") || isDark("boar") {
		t.Fatal("undead and dark monsters are told from plain ones")
	}
	omenDay(t, w, clock, "restless_dead", 12)
	if w.omenMul("restless_dead", "darkDrop") != 1.1 {
		t.Fatal("10% more drops")
	}
}

func TestBloodMoonPaysNightKillsMoreExp(t *testing.T) {
	w, p, _, clock := jrWorld(t)
	d := int64(0)
	for ; w.jr().OmenAt(d*86_400_000).ID != "blood_moon"; d++ {
	}
	clock.Set(time.UnixMilli(d*86_400_000 + 5*60_000)) // the world clock is a one-hour cycle, dark in its first fifth
	night := w.expBonus(p, 1000)
	clock.Set(time.UnixMilli(d*86_400_000 + 30*60_000)) // mid-cycle: day
	day := w.expBonus(p, 1000)
	if night <= day || float64(night) < float64(day)*1.09 {
		t.Fatalf("night kills pay 10%% more under the Blood Moon: %d vs %d", night, day)
	}
}
