package world

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/database/entities"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/rift"
)

// fakeRift is the rift ladder and the Daily Rift board in memory.
type fakeRift struct {
	mu       sync.Mutex
	recorded [][4]int64 // week, character, floor, party
	drift    [][4]int64 // day, character, waves, secs
	top      []entities.RiftRow
	board    []entities.RiftRow
	rewarded []int64 // days settled
	golds    []int64
}

func (f *fakeRift) RiftRecord(_ context.Context, week, id int64, floor, _, party int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.recorded = append(f.recorded, [4]int64{week, id, int64(floor), int64(party)})
	return nil
}

func (f *fakeRift) RiftTop(context.Context, int64, int) ([]entities.RiftRow, error) {
	return f.top, nil
}

func (f *fakeRift) DriftRecord(_ context.Context, day, id int64, waves, secs int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.drift = append(f.drift, [4]int64{day, id, int64(waves), int64(secs)})
	return nil
}

func (f *fakeRift) DriftBoard(context.Context, int64, int64, int) ([]entities.RiftRow, error) {
	return f.board, nil
}

func (f *fakeRift) DriftReward(_ context.Context, day int64, _, _ string, golds []int64, _ []string) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rewarded, f.golds = append(f.rewarded, day), golds
	return 3, nil
}

// riftWorld puts a level 40 player beside the Rift Warden, on a Thursday noon, with a rift store.
func riftWorld(t *testing.T) (*World, *testClock, *Player, *fakeConn, *fakeRift) {
	t.Helper()
	w, clock, c := dungeonWorld(t)
	clock.Set(time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC))
	fr := &fakeRift{}
	w.deps.Rift = fr
	c.Level = 40
	conn := &fakeConn{}
	p := w.Join(conn, c)
	toNPC(w, p, "riftwarden:eldoria")
	return w, clock, p, conn, fr
}

func toNPC(w *World, p *Player, id string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	o := w.deps.Data.ObjectByID("eldoria", id)
	w.transfer(p, "eldoria", o.X, o.Y+40)
}

// clearInst kills what is alive on the run's floor or wave.
func clearInst(w *World, p *Player) {
	r := p.run
	for _, m := range r.z.monsters {
		if m.alive() {
			r.z.hurtMonster(m, p, m.hp, w.nowMs())
		}
	}
}

// climb lets the break pass, then clears the floor (or wave) that opens: n times.
func climb(w *World, clock *testClock, p *Player, n int) {
	for range n {
		clock.Add(time.Duration(w.rl().BreakMs+1) * time.Millisecond)
		w.tickDungeons(w.nowMs())
		clearInst(w, p)
	}
}

func count(p *Player, base string) int { return p.bag.CountBase(base) }

func TestRiftRefusals(t *testing.T) {
	w, _, p, conn, _ := riftWorld(t)
	w.Handle(p, Input{T: "rift", Op: "bogus"})
	if conn.last("no")["why"] != errNotYet.Error() {
		t.Fatal("unknown ops are refused")
	}
	p.char.Level = 19
	w.Handle(p, Input{T: "rift", Op: "enter"})
	if conn.last("no")["why"] != "Requires level 20" || p.run != nil {
		t.Fatalf("level 20: %v", conn.last("no"))
	}
	p.char.Level = 40
	w.mu.Lock()
	w.transfer(p, "eldoria", 100, 100)
	w.mu.Unlock()
	w.Handle(p, Input{T: "rift", Op: "enter"})
	if conn.last("no")["why"] != errNotNear.Error() || p.run != nil {
		t.Fatalf("only at the Warden: %v", conn.last("no"))
	}
	toNPC(w, p, "riftwarden:eldoria")
	w.Handle(p, Input{T: "rift", Op: "enter"})
	if p.run == nil || p.run.inst.kind != "rift" || p.zone.def.ID != "d_rift" {
		t.Fatal("in the tower")
	}
	w.Handle(p, Input{T: "rift", Op: "enter"})
	if conn.last("no")["why"] != errInDungeon.Error() {
		t.Fatal("not twice")
	}
	w.Handle(p, Input{T: "dng", Op: "enter", Key: "ruins"})
	if conn.last("no")["why"] != errInDungeon.Error() {
		t.Fatal("not into a dungeon from the tower")
	}
	w.Handle(p, Input{T: "rift", Op: "leave"})
	if p.run != nil || p.zone.def.ID != "eldoria" || conn.last("rift")["run"] != nil || len(w.runs) != 1 {
		t.Fatalf("leave: back in Eldoria, tracker cleared: %v", conn.last("rift"))
	}
	w.tickDungeons(w.nowMs() + w.deps.Data.Dungeons.EmptyMs + 1000)
	w.tickDungeons(w.nowMs() + 2*w.deps.Data.Dungeons.EmptyMs + 2000)
	if len(w.runs) != 0 {
		t.Fatalf("an empty tower closes: %d", len(w.runs))
	}
}

func TestRiftFloorsTimerAndPay(t *testing.T) {
	w, clock, p, conn, fr := riftWorld(t)
	rl := w.rl()
	w.Handle(p, Input{T: "rift", Op: "enter"})
	r := p.run
	if run := conn.last("rift")["run"].(map[string]any); run["state"] != "break" || run["floor"] != 0.0 {
		t.Fatalf("the first floor opens shortly: %v", run)
	}
	w.tickDungeons(w.nowMs())
	if r.inst.state != "break" {
		t.Fatal("not before the break ends")
	}
	clock.Add(time.Duration(rl.BreakMs+1) * time.Millisecond)
	w.tickDungeons(w.nowMs())
	if r.inst.state != "fight" || r.inst.floor != 1 || r.left() != rift.Count(1, 1) {
		t.Fatalf("floor 1: %+v left %d", r.inst, r.left())
	}
	if run := conn.last("rift")["run"].(map[string]any); run["time"] != 600.0 || run["left"] != 4.0 {
		t.Fatalf("tracker: %v", run)
	}
	exp, gold, xp := p.char.Exp, p.char.Gold, p.life.Season.XP
	clearInst(w, p)
	if r.inst.state != "break" || r.inst.best != 1 || p.life.Rift.Rec != 1 {
		t.Fatalf("floor 1 cleared: %+v", r.inst)
	}
	if p.char.Exp != exp || p.char.Gold != gold {
		t.Fatal("monsters pay no EXP or gold, and floor 1 is no milestone")
	}
	if count(p, "upgrade_stone") != 1 || count(p, "soul_essence") != 1 || !rl.Paid(p.life.Rift.Paid, 1) {
		t.Fatalf("floor 1 pays a stone and an essence: %v", p.bag.Inv)
	}
	if rw := conn.last("life")["life"].(map[string]any)["rw"].(map[string]any)["rf"].(map[string]any); rw["rec"] != 1.0 || rw["paid"] != "1" {
		t.Fatalf("the record reaches the client: %v", rw)
	}
	if season := p.life.Season.XP - xp; season != w.deps.Data.Life.Season.Gain["rift"] {
		t.Fatalf("season credit per floor: %d", season)
	}
	w.saves.Wait()
	if len(fr.recorded) != 1 || fr.recorded[0][2] != 1 {
		t.Fatalf("the ladder was told: %v", fr.recorded)
	}

	// the same floor again the same week pays nothing more
	clock.Add(time.Duration(rl.BreakMs+1) * time.Millisecond)
	w.tickDungeons(w.nowMs())
	if r.inst.floor != 2 || r.inst.state != "fight" {
		t.Fatal("floor 2")
	}
	// time runs out
	clock.Add(time.Duration(rl.FloorMs+1) * time.Millisecond)
	w.tickDungeons(w.nowMs())
	if r.inst.state != "over" || r.left() != 0 || r.inst.best != 1 {
		t.Fatalf("out of time: %+v", r.inst)
	}
	if run := conn.last("rift")["run"].(map[string]any); run["state"] != "over" || run["best"] != 1.0 {
		t.Fatalf("over: %v", run)
	}
	clock.Add(time.Duration(w.deps.Data.Dungeons.CloseMs) * time.Millisecond)
	w.tickDungeons(w.nowMs())
	if p.run != nil || p.zone.def.ID != "eldoria" || len(w.runs) != 0 {
		t.Fatal("the room closes and sends everyone back")
	}

	// a new climb the same week: floor 1 is paid already
	toNPC(w, p, "riftwarden:eldoria")
	w.Handle(p, Input{T: "rift", Op: "enter"})
	climb(w, clock, p, 1)
	if count(p, "upgrade_stone") != 1 {
		t.Fatalf("paid once a week: %d stones", count(p, "upgrade_stone"))
	}
	if p.life.Rift.Rec != 1 {
		t.Fatal("the record holds")
	}
	// the week turns: floor 1 pays again, the record stays
	w.Handle(p, Input{T: "rift", Op: "leave"})
	clock.Add(7 * 24 * time.Hour)
	toNPC(w, p, "riftwarden:eldoria")
	w.Handle(p, Input{T: "rift", Op: "enter"})
	climb(w, clock, p, 1)
	if count(p, "upgrade_stone") != 2 || p.life.Rift.Rec != 1 || p.life.Rift.Paid != "1" {
		t.Fatalf("a new week pays floor 1 again: %d stones, %+v", count(p, "upgrade_stone"), p.life.Rift)
	}
}

func TestRiftMilestoneSkipAndGuardian(t *testing.T) {
	w, clock, p, _, _ := riftWorld(t)
	rl := w.rl()
	w.Handle(p, Input{T: "rift", Op: "enter"})
	gold := p.char.Gold
	climb(w, clock, p, 4)
	if p.life.Rift.Ms != "" {
		t.Fatal("no milestone before floor 5")
	}
	clock.Add(time.Duration(rl.BreakMs+1) * time.Millisecond)
	w.tickDungeons(w.nowMs())
	r := p.run
	if r.inst.floor != 5 || r.left() != 1 {
		t.Fatalf("floor 5 brings a guardian: %d left", r.left())
	}
	for _, m := range r.z.monsters {
		if !m.alive() {
			continue
		}
		if want := w.deps.Data.Monsters[rl.Floor(5).Types[0]]; m.def.Atk != want.Atk*0.5 || m.def.Def != want.Def*0.5 {
			t.Fatalf("at half strength: atk %v def %v", m.def.Atk, m.def.Def)
		}
	}
	level := p.char.Level
	clearInst(w, p)
	_, g := rl.Milestone(1, level)
	if !rl.MilestoneDone(p.life.Rift.Ms, 1) || p.char.Gold != gold+g || g == 0 {
		t.Fatalf("floors 1-5 pay EXP and gold once: ms %q gold %d", p.life.Rift.Ms, p.char.Gold-gold)
	}
	if count(p, "soul_essence") != 1+1+1+1+2 {
		t.Fatalf("essence of floors 1-5: %d", count(p, "soul_essence"))
	}

	// skip: the record allows floor 10; a climb from there pays floors 1-10 in items, EXP and gold only for what is climbed
	w.Handle(p, Input{T: "rift", Op: "leave"})
	p.life.Rift = riftSave{Rec: 17}
	toNPC(w, p, "riftwarden:eldoria")
	w.Handle(p, Input{T: "rift", Op: "enter", From: 20})
	r = p.run
	if r.inst.from != 10 || r.inst.floor != 10 || r.inst.state != "break" {
		t.Fatalf("a skip goes to the last checkpoint at or below the record: %+v", r.inst)
	}
	if p.life.Rift.PaidCount(rl) != 10 {
		t.Fatalf("the skipped floors are paid: %d", p.life.Rift.PaidCount(rl))
	}
	souls := 0
	for _, it := range p.bag.Inv {
		if w.deps.Data.Souls.TypeOf(it.Base) >= 0 {
			souls++
		}
	}
	if souls != 1 {
		t.Fatalf("floor 10 pays a soul: %d", souls)
	}
	climb(w, clock, p, 5)
	if rl.MilestoneDone(p.life.Rift.Ms, 1) || !rl.MilestoneDone(p.life.Rift.Ms, 3) {
		t.Fatalf("skipped floors pay no EXP or gold, floors 11-15 do: %q", p.life.Rift.Ms)
	}
	if p.life.Rift.Rec != 17 && p.life.Rift.Rec != 15 {
		t.Fatalf("record %d", p.life.Rift.Rec)
	}
}

func (s riftSave) PaidCount(rl *rift.Rules) int { return rl.PaidCount(s.Paid) }

func TestRiftSoulDropWithInjectedRand(t *testing.T) {
	w, _, p, _, _ := riftWorld(t)
	w.deps.Rand = fixedRand{0.5}
	got := w.riftDrops(10)
	if len(got) != 4 || got[0].Base != "upgrade_stone" || got[1].Base != "soul_essence" || got[1].Qty != 3 || got[1].Bd != 1 {
		t.Fatalf("floor 10: %+v", got)
	}
	s := w.deps.Data.Souls
	if got[2].Base != "soul_"+s.Types[2] || got[2].St != 1 || len(got[2].Ss) != 1 || got[3].Base != "arm_shard" || got[3].Qty != 2 {
		t.Fatalf("a tier 1 soul and 2 shards: %+v %+v", got[2], got[3])
	}
	w.deps.Rand = fixedRand{0.1}
	if got := w.riftDrops(7); len(got) != 2 || got[1].Qty != 1 {
		t.Fatalf("an ordinary floor: %+v", got)
	}

	for f, tier := range map[int]int{70: 2, 140: 3} {
		w.deps.Rand = &stepRand{}
		got := w.riftDrops(f)
		if got[2].St != tier || got[3].Base != rift.ArmMat(f) {
			t.Fatalf("floor %d: %+v", f, got)
		}
	}
	_ = p
}

// stepRand rolls 0.05, 0.15, ... so distinct sub-stats come up.
type stepRand struct{ n int }

func (r *stepRand) Float64() float64     { r.n++; return float64(r.n%19)/20 + 0.01 }
func (r *stepRand) Int64N(n int64) int64 { return int64(r.Float64() * float64(n)) }

func TestRiftFullBagSendsRewardsByMail(t *testing.T) {
	w, _, p, conn, _ := riftWorld(t)
	fs := newFakeSocial()
	w.deps.Social = fs
	w.mu.Lock()
	for range w.deps.Data.Items.BagSize {
		p.bag.Inv = append(p.bag.Inv, item.Item{UID: newUID(), Base: "iron_sword", Ilvl: 1, Aff: []item.Affix{}, Qty: 1})
	}
	w.riftGive(p, w.riftDrops(1))
	w.mu.Unlock()
	w.saves.Wait()
	if len(fs.mail) != 1 || fs.mail[0].ToID != p.char.ID || len(p.bag.Inv) != w.deps.Data.Items.BagSize || conn.last("sys") == nil {
		t.Fatalf("mailed whole: %+v", fs.mail)
	}
}

func TestRiftPartyClimb(t *testing.T) {
	w, _, a, ca, _ := riftWorld(t)
	c2 := Character{ID: 2, UUID: "u-2", Name: "Bran", Job: "knight", Stage: 1, Level: 40}
	cb := &fakeConn{}
	b := w.Join(cb, c2)
	toNPC(w, b, "riftwarden:eldoria")
	w.Handle(a, Input{T: "party", Op: "invite", ID: b.char.ID})
	w.Handle(b, Input{T: "party", Op: "accept"})
	a.life.Rift.Rec, b.life.Rift.Rec = 40, 12

	w.Handle(b, Input{T: "rift", Op: "enter"})
	if cb.last("no")["why"] != errNotDungeonLdr.Error() {
		t.Fatal("the leader starts the climb")
	}
	w.Handle(a, Input{T: "rift", Op: "enter", From: 40})
	rd := cb.last("dready")
	if rd == nil || rd["id"] != "rift" || a.run != nil {
		t.Fatalf("everyone is asked first: %v", rd)
	}
	w.Handle(b, Input{T: "dng", Op: "ready", Yes: true})
	if a.run == nil || a.run != b.run || a.run.size != 2 || a.run.inst.from != 10 {
		t.Fatalf("both climb together from the lower record's checkpoint: %+v", a.run)
	}
	if ca.last("rift") == nil {
		t.Fatal("tracker")
	}
	w.mu.Lock()
	w.instNext(a.run, w.nowMs())
	w.mu.Unlock()
	if a.run.left() != rift.Count(11, 2) {
		t.Fatalf("a party meets more monsters: %d", a.run.left())
	}
}

func TestRiftTopList(t *testing.T) {
	w, _, p, conn, fr := riftWorld(t)
	fr.top = []entities.RiftRow{{Rank: 1, ID: 9, Name: "Ivo", Job: "mage", Stage: 2, V: 31, Secs: 1500, Party: 3}}
	w.Handle(p, Input{T: "rift", Op: "top"})
	m := waitMsg(conn, "rifttop")
	rows, _ := m["rows"].([]any)
	if len(rows) != 1 {
		t.Fatalf("rows: %v", m)
	}
	if row := rows[0].(map[string]any); row["name"] != "Ivo" || row["floor"] != 31.0 || row["secs"] != 1500.0 || row["party"] != 3.0 || row["job"] != "mage" {
		t.Fatalf("row: %v", row)
	}
}

func atSeer(w *World, p *Player) { toNPC(w, p, "riftseer:eldoria") }

func TestDriftEntryRules(t *testing.T) {
	w, clock, p, conn, _ := riftWorld(t)
	p.char.Level = 14
	w.Handle(p, Input{T: "drift", Op: "enter"})
	if conn.last("no")["why"] != "Requires level 15" {
		t.Fatalf("level: %v", conn.last("no"))
	}
	p.char.Level = 40
	w.mu.Lock()
	w.transfer(p, "eldoria", 100, 100)
	p.lastCombat = w.nowMs()
	w.mu.Unlock()
	w.Handle(p, Input{T: "drift", Op: "enter"})
	if conn.last("no")["why"] != errDriftFight.Error() || p.run != nil {
		t.Fatalf("not in combat: %v", conn.last("no"))
	}
	atSeer(w, p)
	w.mu.Lock()
	p.lastCombat = w.nowMs()
	w.mu.Unlock()
	w.Handle(p, Input{T: "drift", Op: "enter"})
	if p.run == nil || p.run.inst.kind != "drift" || p.life.Drift.DD != rift.Day(w.nowMs()) {
		t.Fatal("the Seer opens it even in combat")
	}
	w.Handle(p, Input{T: "drift", Op: "leave"})
	if p.run != nil || conn.last("drift")["run"] != nil {
		t.Fatal("left")
	}
	w.Handle(p, Input{T: "drift", Op: "enter"})
	if conn.last("no")["why"] != errDriftDone.Error() || p.run != nil {
		t.Fatalf("one attempt a day: %v", conn.last("no"))
	}
	clock.Add(24 * time.Hour)
	w.Handle(p, Input{T: "drift", Op: "enter"})
	if p.run == nil {
		t.Fatal("a new day, a new attempt")
	}
	w.Handle(p, Input{T: "drift", Op: "leave"})
	clock.Add(24 * time.Hour)
	w.mu.Lock()
	w.transfer(p, "eldoria", 100, 100)
	p.run = &dungeonRun{}
	w.mu.Unlock()
	w.Handle(p, Input{T: "drift", Op: "enter"})
	if conn.last("no")["why"] != errDriftWhere.Error() {
		t.Fatalf("not from inside a run: %v", conn.last("no"))
	}
	p.run = nil
}

func TestDriftFullRunPaysAndRecords(t *testing.T) {
	w, clock, p, conn, fr := riftWorld(t)
	rl := w.rl()
	day := rift.Day(w.nowMs())
	w.Handle(p, Input{T: "drift", Op: "enter"})
	r := p.run
	mods := rl.Mods(day)
	if run := conn.last("drift")["run"].(map[string]any); run["state"] != "break" || len(run["mods"].([]any)) != 2 || r.inst.mods[0] != mods[0] {
		t.Fatalf("today's modifiers: %v", run)
	}
	level := p.char.Level
	gold := p.char.Gold
	climb(w, clock, p, 1)
	if r.inst.wave != 1 || r.inst.state != "break" || r.inst.best != 1 || p.life.Drift.DW != 1 {
		t.Fatalf("wave 1: %+v", r.inst)
	}
	climb(w, clock, p, 4)
	if r.inst.wave != 5 || p.life.Drift.MM != 1 || p.life.Drift.MW != rift.Week(w.nowMs()) {
		t.Fatalf("the first milestone: %+v %+v", r.inst, p.life.Drift)
	}
	_, g1 := rl.DriftMilestone(1, level, mods)
	if p.char.Gold != gold+g1 {
		t.Fatalf("wave 5 pays its gold: %d want %d", p.char.Gold-gold, g1)
	}
	if cx := conn.last("life")["life"].(map[string]any)["cx"].(map[string]any); cx["dd"] != float64(day) || cx["dw"] != 5.0 || cx["mm"] != 1.0 {
		t.Fatalf("life.cx: %v", cx)
	}
	climb(w, clock, p, 10)
	if r.inst.state != "over" || r.inst.best != 15 || p.life.Drift.MM != 7 || p.life.Drift.DW != 15 {
		t.Fatalf("all 15 waves: %+v %+v", r.inst, p.life.Drift)
	}
	pay := rl.DriftPay(15, level)
	if count(p, "upgrade_stone") != pay.Items[0].Qty || count(p, "scroll_random") != 1 {
		t.Fatalf("the waves pay: %v", p.bag.Inv)
	}
	w.saves.Wait()
	if len(fr.drift) != 1 || fr.drift[0][0] != day || fr.drift[0][2] != 15 {
		t.Fatalf("on the board: %v", fr.drift)
	}
	gold2 := p.char.Gold
	clock.Add(time.Duration(w.deps.Data.Dungeons.CloseMs) * time.Millisecond)
	w.tickDungeons(w.nowMs())
	if p.run != nil || p.char.Gold != gold2 || len(fr.drift) != 1 {
		t.Fatal("closing the room pays and records nothing more")
	}
}

func TestDriftEndsWhenYouFallOrRunOutOfTime(t *testing.T) {
	w, clock, p, _, fr := riftWorld(t)
	rl := w.rl()
	w.Handle(p, Input{T: "drift", Op: "enter"})
	r := p.run
	climb(w, clock, p, 2)
	clock.Add(time.Duration(rl.BreakMs+1) * time.Millisecond)
	w.tickDungeons(w.nowMs())
	if r.inst.wave != 3 || r.inst.state != "fight" {
		t.Fatal("wave 3")
	}
	gold := p.char.Gold
	p.hp, p.deadUntil = 0, w.nowMs()+10_000
	w.tickDungeons(w.nowMs())
	if r.inst.state != "over" || r.inst.best != 2 || p.char.Gold != gold+rl.DriftPay(2, 40).Gold {
		t.Fatalf("falling ends the run, paid for 2 waves: %+v", r.inst)
	}
	w.saves.Wait()
	if len(fr.drift) != 1 || fr.drift[0][2] != 2 {
		t.Fatalf("recorded: %v", fr.drift)
	}

	// time: a fresh day, and the swift modifier or not, the wave is lost when its time is up
	w.Handle(p, Input{T: "drift", Op: "leave"})
	p.deadUntil, p.hp = 0, p.stats.MaxHP
	clock.Add(24 * time.Hour)
	toNPC(w, p, "riftseer:eldoria")
	w.Handle(p, Input{T: "drift", Op: "enter"})
	r = p.run
	clock.Add(time.Duration(rl.BreakMs+1) * time.Millisecond)
	w.tickDungeons(w.nowMs())
	clock.Add(time.Duration(rl.WaveMs(r.inst.mods)+1) * time.Millisecond)
	w.tickDungeons(w.nowMs())
	if r.inst.state != "over" || r.inst.best != 0 {
		t.Fatalf("out of time: %+v", r.inst)
	}
	w.saves.Wait()
	if len(fr.drift) != 1 {
		t.Fatal("nothing cleared: nothing on the board")
	}
}

func TestDriftModifiersAndBoard(t *testing.T) {
	w, _, p, conn, fr := riftWorld(t)
	w.Handle(p, Input{T: "drift", Op: "enter"})
	r := p.run
	r.inst.mods = []string{"nopot", "halfheal"}
	w.mu.Lock()
	w.deps.Data.Items.Add(&p.bag, []item.Item{{Base: "hp_potion", Qty: 2}}, newUID)
	uid := p.bag.Inv[0].UID
	err := w.usePotion(p, uid)
	w.mu.Unlock()
	if err != errNoPotions {
		t.Fatalf("sealed flasks: %v", err)
	}
	if w.healMul(p) != 0.5 {
		t.Fatal("withering air halves healing")
	}
	r.inst.mods = []string{"hp", "atk"}
	w.mu.Lock()
	w.instNext(r, w.nowMs())
	w.mu.Unlock()
	for _, m := range r.z.monsters {
		base := w.deps.Data.Monsters[m.def.ID]
		if m.def.Atk <= base.Atk || m.def.HP <= base.HP {
			t.Fatalf("tougher monsters: %v/%v", m.def.HP, base.HP)
		}
	}
	w.Handle(p, Input{T: "drift", Op: "leave"})

	fr.board = []entities.RiftRow{{Rank: 1, ID: 9, Name: "Ivo", Job: "mage", Stage: 2, V: 15, Secs: 400},
		{Rank: 7, ID: p.char.ID, Name: "Tess", Job: "knight", Stage: 1, V: 4, Secs: 90}}
	w.Handle(p, Input{T: "drift", Op: "view"})
	info, _ := waitMsg(conn, "driftinfo")["info"].(map[string]any)
	rows, _ := info["rows"].([]any)
	if len(rows) != 2 || info["me"].(map[string]any)["rank"] != 7.0 || info["ends"].(float64) != float64((rift.Day(w.nowMs())+1)*86_400_000) || len(info["mods"].([]any)) != 2 {
		t.Fatalf("driftinfo: %v", info)
	}
	if rows[0].(map[string]any)["waves"] != 15.0 {
		t.Fatalf("rows: %v", rows)
	}
}

func TestDriftTopMailedOnceADayEnds(t *testing.T) {
	w, clock, _, _, fr := riftWorld(t)
	d := rift.Day(w.nowMs())
	w.tickDriftTop(w.nowMs()) // the first tick settles yesterday
	w.saves.Wait()
	if !slices.Equal(fr.rewarded, []int64{d - 1}) || len(fr.golds) != 3 || fr.golds[0] != 5000 {
		t.Fatalf("settled: %v %v", fr.rewarded, fr.golds)
	}
	w.tickDriftTop(w.nowMs() + 1000)
	w.saves.Wait()
	if len(fr.rewarded) != 1 {
		t.Fatal("the same day is settled once")
	}
	clock.Add(24 * time.Hour)
	w.tickDriftTop(w.nowMs())
	w.saves.Wait()
	if !slices.Equal(fr.rewarded, []int64{d - 1, d}) {
		t.Fatalf("the day that ended: %v", fr.rewarded)
	}
}
