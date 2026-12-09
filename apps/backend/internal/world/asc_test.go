package world

import (
	"testing"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/skill"
)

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

func TestMasteryPointsCapsAndReset(t *testing.T) {
	w, _, c := setup(t)
	c.Job, c.Level, c.Gold = "knight", 75, 4000 // 5 points, cap 10
	conn := &fakeConn{}
	p := w.Join(conn, c)
	atk0 := p.stats.Atk
	for range 6 {
		w.Handle(p, Input{T: "asc", Op: "mastery", Stat: "atk"})
	}
	if p.asc.Mastery["atk"] != 5 || conn.last("no")["why"] != errNoMasteryPoint.Error() {
		t.Fatalf("five points at level 75: %v", p.asc.Mastery)
	}
	if want := float64(int(atk0*1.025 + 0.5)); p.stats.Atk != want {
		t.Fatalf("+2.5%% atk: %v want %v", p.stats.Atk, want)
	}
	w.Handle(p, Input{T: "asc", Op: "mastery", Stat: "range"})
	if conn.last("no")["why"] != errUnknownStat.Error() {
		t.Fatal("only mastery stats")
	}
	w.Handle(p, Input{T: "asc", Op: "mreset"})
	if conn.last("no")["why"] != errNoGold.Error() || p.asc.Mastery["atk"] != 5 {
		t.Fatal("a reset costs 5000 per point")
	}
	w.mu.Lock()
	p.char.Gold = 25000
	w.mu.Unlock()
	w.Handle(p, Input{T: "asc", Op: "mreset"})
	if p.char.Gold != 0 || len(p.asc.Mastery) != 0 || p.stats.Atk != atk0 {
		t.Fatalf("reset refunds the points: gold %d mastery %v atk %v", p.char.Gold, p.asc.Mastery, p.stats.Atk)
	}
}

func TestAwakeningCostsAndChangesTheSkill(t *testing.T) {
	w, _, c := setup(t)
	c.Job, c.Level, c.Gold = "knight", 80, 1_000_000
	c.Build = []byte(`{"skills":{"shield_bash":4}}`)
	conn := &fakeConn{}
	p := w.Join(conn, c)
	w.Handle(p, Input{T: "asc", Op: "awaken", Key: "shield_bash"})
	if conn.last("no")["why"] != "Raise it to rank 5 first" {
		t.Fatalf("needs max rank: %v", conn.last("no"))
	}
	w.mu.Lock()
	p.build.Skills["shield_bash"] = 5
	w.mu.Unlock()
	w.Handle(p, Input{T: "asc", Op: "awaken", Key: "shield_bash"})
	if why, _ := conn.last("no")["why"].(string); why == "" || why[:5] != "Needs" {
		t.Fatalf("needs essences: %q", why)
	}
	w.mu.Lock()
	p.bag.Inv = append(p.bag.Inv, item.Item{UID: "e1", Base: "essence_1", Qty: 6}, item.Item{UID: "e2", Base: "essence_1", Qty: 6})
	w.mu.Unlock()
	gold := p.char.Gold
	w.Handle(p, Input{T: "asc", Op: "awaken", Key: "shield_bash"})
	if len(p.asc.Awake) != 1 || p.bag.CountBase("essence_1") != 2 || p.char.Gold != gold-skill.AwakenGold(80) {
		t.Fatalf("awakened for 10 essences and gold: %v essences %d gold %d", p.asc.Awake, p.bag.CountBase("essence_1"), p.char.Gold)
	}
	w.Handle(p, Input{T: "asc", Op: "awaken", Key: "shield_bash"})
	if conn.last("no")["why"] != errAwake.Error() {
		t.Fatal("once per skill")
	}

	// the awakened Shield Bash ripples: it splashes a second monster next to the target
	ms := fightSpot(t, w, p, 2)
	w.mu.Lock()
	ms[1].x, ms[1].y = ms[0].x+20, ms[0].y
	hp := ms[1].hp
	w.mu.Unlock()
	w.Handle(p, Input{T: "use", A: "shield_bash", TID: ms[0].id})
	if ms[1].hp >= hp {
		t.Fatalf("the awakened skill splashes: %v", conn.last("no"))
	}
}
