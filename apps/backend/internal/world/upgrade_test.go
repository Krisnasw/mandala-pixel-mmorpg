package world

import (
	"strings"
	"testing"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
)

func gear(uid string, up int) item.Item {
	return item.Item{UID: uid, Base: "longsword", Ilvl: 10, Up: up, Aff: []item.Affix{}, Qty: 1}
}

func lastNo(c *fakeConn) string {
	if m := c.last("no"); m != nil {
		return m["why"].(string)
	}
	return ""
}

func TestUpgradeOutcomes(t *testing.T) {
	cases := []struct {
		name         string
		rnd          float64
		up           int
		gold         int64
		stones       int
		worn         bool
		wantUp       int
		wantNo, cue  string
		wantGoldLeft int64
	}{
		{"success", 0.5, 0, 5000, 3, false, 1, "", "upgrade_ok", 5000 - 2500},
		{"failure keeps the item and costs", 0.99, 5, 1_000_000, 10, false, 5, "", "upgrade_fail", -1},
		{"max level", 0, item.MaxUpgrade, 1_000_000, 99, false, 10, errMaxUp.Error(), "", 1_000_000},
		{"no gold", 0, 0, 100, 5, false, 0, errNoGold.Error(), "", 100},
		{"no stones", 0, 0, 5000, 0, false, 0, errNoStones.Error(), "", 5000},
		{"worn item", 0, 0, 5000, 1, true, 1, "", "upgrade_ok", 2500},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w, p, conn, _, _ := joinLife(t, `{}`)
			w.deps.Rand = constRand(tc.rnd)
			p.char.Gold = tc.gold
			if tc.worn {
				p.bag.Eq["weapon"] = gear("g1", tc.up)
			} else {
				p.bag.Inv = append(p.bag.Inv, gear("g1", tc.up))
			}
			if tc.stones > 0 {
				give(t, w, p, "upgrade_stone", tc.stones)
			}
			w.inventoryOp(p, Input{Op: "upgrade", UID: "g1"})
			if got := lastNo(conn); got != tc.wantNo {
				t.Fatalf("refusal %q, want %q", got, tc.wantNo)
			}
			var it item.Item
			if tc.worn {
				it = p.bag.Eq["weapon"]
			} else {
				it, _ = p.bag.Peek("g1")
			}
			if it.Up != tc.wantUp {
				t.Fatalf("up %d, want %d", it.Up, tc.wantUp)
			}
			if tc.cue != "" {
				if m := conn.last("sys"); m == nil || m["cue"] != tc.cue {
					t.Fatalf("cue: %v", m)
				}
			}
			if tc.wantGoldLeft >= 0 && p.char.Gold != tc.wantGoldLeft {
				t.Fatalf("gold %d, want %d", p.char.Gold, tc.wantGoldLeft)
			}
			if _, cost := item.UpgradeCost(tc.up, 10); tc.cue != "" && p.bag.CountBase("upgrade_stone") != tc.stones-cost {
				t.Fatalf("stones left %d", p.bag.CountBase("upgrade_stone"))
			}
		})
	}
}

func TestUpgradeRefusesNonGearAndUnknown(t *testing.T) {
	w, p, conn, _, _ := joinLife(t, `{}`)
	give(t, w, p, "hp_potion", 1)
	w.inventoryOp(p, Input{Op: "upgrade", UID: p.bag.Inv[len(p.bag.Inv)-1].UID})
	if lastNo(conn) != errNotGear.Error() {
		t.Fatalf("potion: %q", lastNo(conn))
	}
	w.inventoryOp(p, Input{Op: "upgrade", UID: "nope"})
	if lastNo(conn) != item.ErrNoItem.Error() {
		t.Fatalf("unknown: %q", lastNo(conn))
	}
}

func TestUpgradeRaisesWornStats(t *testing.T) {
	w, p, _, _, _ := joinLife(t, `{}`)
	p.bag.Eq["weapon"] = gear("g1", 0)
	p.recalcStats(w.deps.Data)
	before := p.stats.Atk
	w.deps.Rand = constRand(0)
	p.char.Gold = 1_000_000
	give(t, w, p, "upgrade_stone", 10)
	w.inventoryOp(p, Input{Op: "upgrade", UID: "g1"})
	if p.stats.Atk <= before {
		t.Fatalf("a +1 weapon must hit harder: %v vs %v", p.stats.Atk, before)
	}
}

func TestUpgradeCost(t *testing.T) {
	for _, c := range []struct {
		up, ilvl int
		gold     int64
		stones   int
	}{{0, 10, 2500, 1}, {4, 40, 29000, 16}, {9, 200, 550000, 200}} {
		g, s := item.UpgradeCost(c.up, c.ilvl)
		if g != c.gold || s != c.stones {
			t.Errorf("cost(+%d, ilvl %d) = %d gold %d stones, want %d, %d", c.up, c.ilvl, g, s, c.gold, c.stones)
		}
	}
}

func TestDismantle(t *testing.T) {
	w, p, conn, _, _ := joinLife(t, `{}`)
	a, b := gear("a", 0), gear("b", 3)
	b.Ilvl = 45
	p.bag.Inv = append(p.bag.Inv, a, b)
	give(t, w, p, "hp_potion", 1)
	potion := p.bag.Inv[len(p.bag.Inv)-1].UID
	w.inventoryOp(p, Input{Op: "dismantle", UIDs: []string{"a", potion}})
	if lastNo(conn) != errDisOnly.Error() || len(p.bag.Inv) < 3 {
		t.Fatalf("a potion in the list refuses everything: %q", lastNo(conn))
	}
	w.inventoryOp(p, Input{Op: "dismantle", UIDs: []string{"a", "b", "a"}})
	if got := p.bag.CountBase("gear_scrap"); got != 1+3 {
		t.Fatalf("scrap %d, want 4 (1 + 3)", got)
	}
	if _, ok := p.bag.Peek("a"); ok {
		t.Fatal("dismantled gear must leave the bag")
	}
	w.inventoryOp(p, Input{Op: "dismantle", UIDs: []string{"a"}})
	if lastNo(conn) != item.ErrNoItem.Error() {
		t.Fatalf("gone item: %q", lastNo(conn))
	}
}

func TestScrollReadsAndUnlocksRunes(t *testing.T) {
	w, p, conn, _, _ := joinLife(t, `{}`)
	w.deps.Rand = constRand(0)
	give(t, w, p, "scroll_random", 2)
	uid := p.bag.Inv[len(p.bag.Inv)-1].UID
	w.inventoryOp(p, Input{Op: "scroll", UID: uid})
	m := conn.last("rune")
	if m == nil || m["el"] != "fire" || m["isNew"] != true || p.build.Runes.Lv["fire"] != 1 {
		t.Fatalf("first read unlocks fire: %v %v", m, p.build.Runes.Lv)
	}
	w.inventoryOp(p, Input{Op: "scroll", UID: uid})
	m = conn.last("rune")
	if m["isNew"] != false || m["xp"].(float64) != 60 || p.bag.CountBase("scroll_random") != 0 {
		t.Fatalf("second read gives experience: %v", m)
	}
	w.inventoryOp(p, Input{Op: "scroll", UID: uid})
	if lastNo(conn) != item.ErrNoItem.Error() {
		t.Fatalf("used up: %q", lastNo(conn))
	}
	give(t, w, p, "hp_potion", 1)
	w.inventoryOp(p, Input{Op: "scroll", UID: p.bag.Inv[len(p.bag.Inv)-1].UID})
	if lastNo(conn) != errNotScroll.Error() {
		t.Fatalf("potion: %q", lastNo(conn))
	}
}

func TestScrollRareFavoursNewElementsAndDarkNeedsLevel(t *testing.T) {
	w, p, conn, _, _ := joinLife(t, `{}`)
	w.deps.Rand = constRand(0)
	p.build.Runes.Lv["fire"] = 1
	give(t, w, p, "scroll_rare", 1)
	w.inventoryOp(p, Input{Op: "scroll", UID: p.bag.Inv[len(p.bag.Inv)-1].UID})
	if m := conn.last("rune"); m["el"] != "water" || m["xp"].(float64) != 120 {
		t.Fatalf("rare scroll picks an unowned element: %v", m)
	}
	give(t, w, p, "scroll_dark", 1)
	w.inventoryOp(p, Input{Op: "scroll", UID: p.bag.Inv[len(p.bag.Inv)-1].UID})
	if !strings.HasPrefix(lastNo(conn), "Requires level") {
		t.Fatalf("dark below level 90: %q", lastNo(conn))
	}
}

func TestScrollAll(t *testing.T) {
	w, p, conn, _, _ := joinLife(t, `{}`)
	w.deps.Rand = constRand(0)
	w.inventoryOp(p, Input{Op: "scrollall"})
	if lastNo(conn) != errNoScrolls.Error() {
		t.Fatalf("empty: %q", lastNo(conn))
	}
	give(t, w, p, "scroll_random", 3)
	give(t, w, p, "scroll_dark", 2)
	w.inventoryOp(p, Input{Op: "scrollall"})
	m := conn.last("runeall")
	if m == nil || m["n"].(float64) != 3 || m["skipped"].(float64) != 2 || len(m["list"].([]any)) != 1 {
		t.Fatalf("summary: %v", m)
	}
	if p.bag.CountBase("scroll_dark") != 2 || p.bag.CountBase("scroll_random") != 0 {
		t.Fatal("dark scrolls stay below level 90")
	}
}

func TestDailyStoneOncePerDay(t *testing.T) {
	w, p, conn, clock, _ := joinLife(t, `{}`)
	w.inventoryOp(p, Input{Op: "dailystone"})
	if p.bag.CountBase("upgrade_stone") != item.DailyStones {
		t.Fatalf("stones: %d", p.bag.CountBase("upgrade_stone"))
	}
	w.inventoryOp(p, Input{Op: "dailystone"})
	if lastNo(conn) != errDailyTaken.Error() || p.bag.CountBase("upgrade_stone") != item.DailyStones {
		t.Fatalf("second take: %q", lastNo(conn))
	}
	clock.now = clock.now.AddDate(0, 0, 1)
	w.inventoryOp(p, Input{Op: "dailystone"})
	if p.bag.CountBase("upgrade_stone") != 2*item.DailyStones {
		t.Fatal("a new day gives again")
	}
}

func TestPotionUpgrade(t *testing.T) {
	w, p, conn, _, _ := joinLife(t, `{}`)
	w.inventoryOp(p, Input{Op: "potup"})
	if lastNo(conn) != errNoMaterials.Error() {
		t.Fatalf("no tools: %q", lastNo(conn))
	}
	give(t, w, p, "gear_tool", 6)
	w.inventoryOp(p, Input{Op: "potup"}) // 1 tool
	w.inventoryOp(p, Input{Op: "potup"}) // 5 tools
	if p.life.RW.Pot != 2 || p.bag.CountBase("gear_tool") != 0 {
		t.Fatalf("level %d, tools %d", p.life.RW.Pot, p.bag.CountBase("gear_tool"))
	}
	p.life.RW.Pot = 10
	w.inventoryOp(p, Input{Op: "potup"})
	if lastNo(conn) != errPotMax.Error() {
		t.Fatalf("max: %q", lastNo(conn))
	}
}

func TestUpgradedHpPotionAlsoRestoresMana(t *testing.T) {
	w, p, _, _, _ := joinLife(t, `{}`)
	p.life.RW.Pot = 10
	p.res, p.hp = 0, 1
	give(t, w, p, "hp_potion", 1)
	w.inventoryOp(p, Input{Op: "use", UID: p.bag.Inv[len(p.bag.Inv)-1].UID})
	if p.res < p.stats.MaxRes*0.099 {
		t.Fatalf("mana %v of %v", p.res, p.stats.MaxRes)
	}
}

func TestBossScrolls(t *testing.T) {
	w, p, _, _, _ := joinLife(t, `{}`)
	w.deps.Rand = constRand(0)
	w.bossScrolls(p, "nightmare", 100)
	for _, b := range []string{"scroll_rare", "scroll_light", "upgrade_stone"} {
		if p.bag.CountBase(b) == 0 {
			t.Errorf("a level 100 nightmare boss with every roll succeeding must drop %s", b)
		}
	}
	w.deps.Rand = constRand(0.99)
	w.bossScrolls(p, "world", 100)
	if p.bag.CountBase("scroll_light") != 1 || p.bag.CountBase("scroll_rare") != 2 {
		t.Fatal("a world boss gives its scroll and misses the high one")
	}
}

func TestDepthScrollDrop(t *testing.T) {
	w, p, _, _, _ := joinLife(t, `{}`)
	if len(w.depthScroll(p, true, 1)) != 0 {
		t.Fatal("no depth scroll outside the Depths")
	}
	for _, z := range w.deps.Data.Zones {
		if z.Depth != nil {
			p.zone = &zone{def: z}
			break
		}
	}
	if p.zone.def.Depth == nil {
		t.Skip("no Depths zone in the data")
	}
	w.deps.Rand = constRand(0)
	if got := w.depthScroll(p, false, 1); len(got) != 1 || !strings.HasPrefix(got[0].Base, "scroll_") {
		t.Fatalf("depth scroll: %v", got)
	}
	w.deps.Rand = constRand(0.5)
	if len(w.depthScroll(p, true, 1.1)) != 0 {
		t.Fatal("an elite misses at 0.5")
	}
}
