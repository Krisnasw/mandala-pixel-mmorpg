package world

import (
	"slices"
	"testing"
	"time"
)

func TestSeasonGainAndClaim(t *testing.T) {
	w, p, conn, now, _ := joinLife(t, `{}`)
	r := &w.deps.Data.Life.Season
	now.Add(24 * time.Hour) // the test clock starts on day 0, which counts as already credited
	w.seasonLogin(p)
	if p.life.Season.ID != r.ID(w.nowMs()) || p.life.Season.XP != 150 {
		t.Fatalf("the first login of a day gives 150: %+v", p.life.Season)
	}
	w.Handle(p, Input{T: "life", Op: "claim", Level: 1})
	if whyNo(conn) != errSeasonNot.Error() {
		t.Fatalf("level 1 needs 1000: %q", whyNo(conn))
	}
	for _, k := range []string{"mission", "dungeon", "quest"} { // 150+250+150+80 = 630
		w.seasonGain(p, k)
	}
	w.seasonGain(p, "raid") // 1230: level 1
	if lvl := r.Level(p.life.Season.XP); lvl != 1 {
		t.Fatalf("xp %d level %d", p.life.Season.XP, lvl)
	}
	if m := conn.last("sys"); m == nil || m["text"] != "Season level 1 reached. Claim it in the Life panel." {
		t.Fatalf("level-up notice: %v", m)
	}
	for _, c := range []struct {
		level int
		want  string
	}{{0, errSeasonLevel.Error()}, {31, errSeasonLevel.Error()}, {2, errSeasonNot.Error()}} {
		w.Handle(p, Input{T: "life", Op: "claim", Level: c.level})
		if whyNo(conn) != c.want {
			t.Fatalf("level %d: %q", c.level, whyNo(conn))
		}
		conn.msgs = nil
	}
	gold := p.char.Gold
	w.Handle(p, Input{T: "life", Op: "claim", Level: 1})
	if p.char.Gold != gold+1000 || !slices.Equal(p.life.Season.Claimed, []int{1}) {
		t.Fatalf("level 1 gives 1000 gold: %d", p.char.Gold-gold)
	}
	w.Handle(p, Input{T: "life", Op: "claim", Level: 1})
	if whyNo(conn) != errClaimed.Error() || p.char.Gold != gold+1000 {
		t.Fatal("once only")
	}
	if l := conn.last("life")["life"].(map[string]any)["season"].(map[string]any); l["xp"] != float64(p.life.Season.XP) {
		t.Fatalf("life season: %v", l)
	}
	p.life.Season.XP = 30000 // items, auras and titles; a cap on experience
	for _, lv := range []int{3, 10, 30} {
		w.Handle(p, Input{T: "life", Op: "claim", Level: lv})
	}
	if p.bag.CountBase("arm_shard") != 2 || !slices.Contains(p.life.Auras, "violet") || !slices.Contains(p.life.Auras, "aurora") ||
		!slices.Contains(p.life.Titles, "Season Champion") {
		t.Fatalf("rewards: shards %d auras %v titles %v (%q)", p.bag.CountBase("arm_shard"), p.life.Auras, p.life.Titles, whyNo(conn))
	}
	w.seasonGain(p, "raid")
	if p.life.Season.XP != 30000 {
		t.Fatal("30 levels is the cap")
	}
	now.Add(time.Duration(r.Ms) * time.Millisecond) // a new season starts the pass over
	w.seasonLogin(p)
	if s := p.life.Season; s.ID != r.ID(w.nowMs()) || s.XP != 150 || len(s.Claimed) != 0 {
		t.Fatalf("new season: %+v", s)
	}
	w.seasonLogin(p)
	if p.life.Season.XP != 150 {
		t.Fatal("one login credit a day")
	}
}

func TestSeasonBagFullKeepsLevel(t *testing.T) {
	w, p, conn, _, _ := joinLife(t, `{}`)
	p.life.Season.XP = 5000
	for len(p.bag.Inv) < w.deps.Data.Items.BagSize {
		it := plainItem("furn_chair", 5)
		it.UID = newUID()
		p.bag.Inv = append(p.bag.Inv, it)
	}
	w.Handle(p, Input{T: "life", Op: "claim", Level: 3}) // arm_shard x2
	if whyNo(conn) == "" || len(p.life.Season.Claimed) != 0 {
		t.Fatal("a full bag refuses and keeps the level claimable")
	}
}
