package world

import (
	"encoding/json"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/profession"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/gamedata"
)

// constRand rolls the same number every time.
type constRand float64

func (c constRand) Float64() float64     { return float64(c) }
func (c constRand) Int64N(n int64) int64 { return 0 }

// testClock is a clock the test moves while the world's save goroutines read it.
type testClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *testClock) Add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// give puts items in the player's bag.
func give(t *testing.T, w *World, p *Player, base string, qty int) {
	t.Helper()
	if _, lost := w.deps.Data.Items.Add(&p.bag, []item.Item{{Base: base, Ilvl: 1, Aff: []item.Affix{}, Qty: qty}}, newUID); lost > 0 {
		t.Fatalf("bag full giving %s", base)
	}
}

// joinLife joins a knight with life state and a fixed clock the test can move.
func joinLife(t *testing.T, life string) (*World, *Player, *fakeConn, *testClock, *fakeProgress) {
	t.Helper()
	w, fp, c := setup(t)
	now := &testClock{t: time.UnixMilli(1_000_000)}
	w.deps.Now = now.Now
	w.deps.Rand = constRand(0.99)
	c.Life = []byte(life)
	conn := &fakeConn{}
	p := w.Join(conn, c)
	return w, p, conn, now, fp
}

// addNode puts a node of a material into the start zone next to the player and returns its id.
func addNode(t *testing.T, w *World, p *Player, res string) string {
	t.Helper()
	id := "node:test:" + res
	tier := w.deps.Data.Life.TierOf(res)
	w.deps.Data.Objects[StartZone] = append(w.deps.Data.Objects[StartZone], objectAt(id, res, tier, p.x, p.y))
	return id
}

func objectAt(id, res string, tier int, x, y float64) gamedata.Object {
	return gamedata.Object{ID: id, Kind: "node", Name: res, X: x, Y: y, Res: res, Tier: tier}
}

func TestJoinSendsTheWholeLifeObject(t *testing.T) {
	_, _, conn, _, _ := joinLife(t, `{"prof":{"mining":{"lv":7,"xp":12},"fishing":{"lv":99,"xp":-5}},"energy":{"n":30,"day":0}}`)
	m := conn.last("life")
	if m == nil {
		t.Fatal("no life message on join")
	}
	life := m["life"].(map[string]any)
	for _, k := range []string{"prof", "home", "season", "energy", "food", "rw", "act", "cb", "cos", "cx", "gp", "ev", "se", "afk", "dm", "rx", "xv", "v"} {
		if life[k] == nil {
			t.Errorf("life.%s missing: the client reads it without ?.", k)
		}
	}
	rw := life["rw"].(map[string]any)
	if rw["pot"] == nil || life["act"].(map[string]any)["n"] == nil || life["v"].(float64) != 2 {
		t.Errorf("sub-objects the UI dereferences: %v", life)
	}
	prof := life["prof"].(map[string]any)
	if got := prof["mining"].(map[string]any); got["lv"].(float64) != 7 || got["xp"].(float64) != 12 {
		t.Errorf("mining = %v", got)
	}
	if got := prof["fishing"].(map[string]any); got["lv"].(float64) != 1 || got["xp"].(float64) != 0 {
		t.Errorf("out-of-range values start over: %v", got)
	}
	if prof["smithing"] == nil || prof["herbalism"] == nil {
		t.Error("every profession is listed")
	}
	// the stored energy was spent on day 0 (the test clock is on day 0): 30 left
	if e := life["energy"].(map[string]any); e["n"].(float64) != 30 {
		t.Errorf("energy = %v", e)
	}
}

func TestGatherNeedsProfessionLevelAndEnergy(t *testing.T) {
	const day = 86_400_000
	for _, c := range []struct {
		name    string
		life    string
		res     string
		wantErr string
		qty     int
		energy  int
		xp      int
		lv      int
	}{
		{"tier 1 needs nothing", `{}`, "moonleaf", "", 1, 198, 30, 1},
		{"tier 2 is locked at level 1", `{}`, "cobalt_ore", "Requires Mining level 5 to mine Cobalt Ore (tier 2). Your Mining is level 1.", 0, 0, 0, 0},
		{"tier 2 opens at 5, cost 4 and 60 xp", `{"prof":{"mining":{"lv":5,"xp":0}}}`, "cobalt_ore", "", 1, 196, 60, 5},
		{"herbalism has its own level", `{"prof":{"mining":{"lv":50,"xp":0}}}`, "gravemoss", "Requires Herbalism level 5 to gather Gravemoss (tier 2). Your Herbalism is level 1.", 0, 0, 0, 0},
		{"mining level adds ore", `{"prof":{"mining":{"lv":30,"xp":0}}}`, "iron_ore", "", 3, 198, 30, 30},
		{"energy short", `{"energy":{"n":1,"day":0}}`, "moonleaf", "Not enough energy: this takes 2, you have 1 (it fills again tomorrow)", 0, 0, 0, 0},
		{"energy refills on a new day", `{"energy":{"n":0,"day":-1}}`, "moonleaf", "", 1, 198, 30, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			w, p, conn, _, _ := joinLife(t, c.life)
			_ = day
			id := addNode(t, w, p, c.res)
			w.Handle(p, Input{T: "obj", Op: "gather", Key: id})
			if c.wantErr != "" {
				if no := conn.last("no"); no == nil || no["why"] != c.wantErr {
					t.Fatalf("refusal = %v, want %q", no, c.wantErr)
				}
				if p.bag.CountBase(c.res) != 0 {
					t.Fatal("a refused gather gives nothing")
				}
				return
			}
			if got := p.bag.CountBase(c.res); got != c.qty {
				t.Fatalf("gathered %d, want %d (no: %v)", got, c.qty, conn.last("no"))
			}
			prof := w.deps.Data.Life.ProfOf(c.res)
			if p.life.Energy.N != c.energy || p.life.Energy.Day != 0 {
				t.Errorf("energy = %+v, want %d on day 0", p.life.Energy, c.energy)
			}
			v := p.life.Prof[prof]
			if v.Lv != c.lv || v.Xp != c.xp {
				t.Errorf("%s = %+v, want level %d xp %d", prof, v, c.lv, c.xp)
			}
			if conn.last("life") == nil || conn.last("nodes") == nil {
				t.Error("a gather resends life and the node cooldown")
			}
		})
	}
}

func TestGatherHaulMultipliesAndBagMustFit(t *testing.T) {
	w, p, conn, _, _ := joinLife(t, `{"prof":{"herbalism":{"lv":50,"xp":0}}}`)
	w.deps.Rand = constRand(0) // level 50: the best roll is x4
	id := addNode(t, w, p, "moonleaf")
	w.Handle(p, Input{T: "obj", Op: "gather", Key: id})
	if got := p.bag.CountBase("moonleaf"); got != 4 {
		t.Fatalf("haul x4 gave %d", got)
	}
	// a full bag refuses without spending anything
	p.nodeCd = map[string]int64{}
	for len(p.bag.Inv) < w.deps.Data.Items.BagSize {
		p.bag.Inv = append(p.bag.Inv, item.Item{UID: newUID(), Base: "longsword", Ilvl: 1, Qty: 1})
	}
	p.bag.Inv = slices.DeleteFunc(p.bag.Inv, func(it item.Item) bool { return it.Base == "moonleaf" })
	p.bag.Inv = append(p.bag.Inv, item.Item{UID: newUID(), Base: "moonleaf", Qty: 98})
	energy := p.life.Energy.N
	w.Handle(p, Input{T: "obj", Op: "gather", Key: id})
	if no := conn.last("no"); no == nil || no["why"] != item.ErrBagFull.Error() {
		t.Fatalf("full bag: %v", no)
	}
	if p.life.Energy.N != energy || p.bag.CountBase("moonleaf") != 98 {
		t.Fatal("a refused gather changes nothing")
	}
}

func TestLevelUpFromGathering(t *testing.T) {
	w, p, _, _, _ := joinLife(t, `{"prof":{"herbalism":{"lv":1,"xp":30}}}`)
	id := addNode(t, w, p, "moonleaf")
	w.Handle(p, Input{T: "obj", Op: "gather", Key: id})
	if v := p.life.Prof["herbalism"]; v.Lv != 2 || v.Xp != 20 {
		t.Fatalf("30 + 30 xp = level 2 with 20 left over, got %+v", v)
	}
}

func TestTinker(t *testing.T) {
	for _, c := range []struct {
		name   string
		have   map[string]int
		make   string
		n      int
		err    string
		out    string
		outQty int
		left   map[string]int
	}{
		{"tool from scrap", map[string]int{"gear_scrap": 250}, "tool", 2, "", "gear_tool", 2, map[string]int{"gear_scrap": 50}},
		{"capped by the bag", map[string]int{"gear_scrap": 250}, "tool", 99, "", "gear_tool", 2, map[string]int{"gear_scrap": 50}},
		{"tech from tools", map[string]int{"gear_tool": 25}, "tech", 1, "", "gear_tech", 1, map[string]int{"gear_tool": 15}},
		{"core needs shards and tools", map[string]int{"arm_shard": 30, "gear_tool": 4}, "arm_core", 3, "", "arm_core", 2, map[string]int{"arm_shard": 10, "gear_tool": 0}},
		{"relic needs cores and tech", map[string]int{"arm_core": 10, "gear_tech": 2}, "arm_relic", 1, "", "arm_relic", 1, map[string]int{"arm_core": 0, "gear_tech": 0}},
		{"nothing to make from", map[string]int{"gear_scrap": 99}, "tool", 1, errNoMaterials.Error(), "", 0, nil},
		{"zero", map[string]int{"gear_scrap": 500}, "tool", 0, item.ErrBadAmount.Error(), "", 0, nil},
		{"more than 99", map[string]int{"gear_scrap": 500}, "tool", 100, item.ErrBadAmount.Error(), "", 0, nil},
		{"unknown recipe", map[string]int{"gear_scrap": 500}, "sword", 1, errNotUsable.Error(), "", 0, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			w, p, conn, _, fp := joinLife(t, `{}`)
			for b, n := range c.have {
				give(t, w, p, b, n)
			}
			w.Handle(p, Input{T: "inv", Op: "tinker", Make: c.make, N: c.n})
			if c.err != "" {
				if no := conn.last("no"); no == nil || no["why"] != c.err {
					t.Fatalf("refusal = %v, want %q", no, c.err)
				}
				for b, n := range c.have {
					if p.bag.CountBase(b) != n {
						t.Fatalf("a refused tinker keeps %s: %d", b, p.bag.CountBase(b))
					}
				}
				return
			}
			if got := p.bag.CountBase(c.out); got != c.outQty {
				t.Fatalf("made %d %s, want %d (no: %v)", got, c.out, c.outQty, conn.last("no"))
			}
			for b, n := range c.left {
				if p.bag.CountBase(b) != n {
					t.Errorf("%s left = %d, want %d", b, p.bag.CountBase(b), n)
				}
			}
			w.saves.Wait()
			if len(fp.saves[p.char.ID].Inventory) == 0 {
				t.Error("tinker saves the bag")
			}
		})
	}
}

func TestTinkerRefusesAFullBag(t *testing.T) {
	w, p, conn, _, _ := joinLife(t, `{}`)
	fillBag(w, p, w.deps.Data.Items.BagSize-1)
	give(t, w, p, "gear_scrap", 150) // 50 stay behind, so no slot frees for the tool
	w.Handle(p, Input{T: "inv", Op: "tinker", Make: "tool", N: 1})
	if no := conn.last("no"); no == nil || no["why"] != item.ErrBagFull.Error() {
		t.Fatalf("full bag: %v", no)
	}
	if p.bag.CountBase("gear_scrap") != 150 || p.bag.CountBase("gear_tool") != 0 {
		t.Fatal("a refused tinker changes nothing")
	}
}

// fillBag pads the bag with unstackable swords up to n slots.
func fillBag(w *World, p *Player, n int) {
	for len(p.bag.Inv) < n {
		p.bag.Inv = append(p.bag.Inv, item.Item{UID: newUID(), Base: "longsword", Rar: 1, Ilvl: 1, Aff: []item.Affix{}, Qty: 1})
	}
}

func TestCookAndEat(t *testing.T) {
	w, p, conn, now, fp := joinLife(t, `{}`)
	base := p.stats
	cook := func(food string, tier int) {
		w.Handle(p, Input{T: "life", Op: "cook", Food: food, Tier: tier})
	}
	cook("steak", 2)
	if no := conn.last("no"); no == nil || no["why"] != errNoMaterials.Error() || no["a"] != "life" {
		t.Fatalf("cooking needs the herbs and fish: %v", no)
	}
	cook("cake", 1)
	if conn.last("no")["why"] != errUnknownDish.Error() {
		t.Fatal("unknown dish")
	}
	cook("steak", 11)
	if conn.last("no")["why"] != errUnknownDish.Error() {
		t.Fatal("tier 11 does not exist")
	}
	give(t, w, p, "gravemoss", 6)
	give(t, w, p, "marsh_pike", 5)
	cook("steak", 2)
	if got := p.bag.CountBase("dish_steak_2"); got != 1 || p.bag.CountBase("gravemoss") != 1 || p.bag.CountBase("marsh_pike") != 0 {
		t.Fatalf("cook gave %d dishes, %d moss left", got, p.bag.CountBase("gravemoss"))
	}
	if conn.last("loot") == nil {
		t.Fatal("the client's cook animation waits for a loot message")
	}
	var uid string
	for _, it := range p.bag.Inv {
		if it.Base == "dish_steak_2" {
			uid = it.UID
		}
	}
	w.Handle(p, Input{T: "inv", Op: "use", UID: uid})
	if p.stats.Atk != base.Atk+95 {
		t.Fatalf("steak 2 adds 95 attack: %v -> %v", base.Atk, p.stats.Atk)
	}
	if p.bag.CountBase("dish_steak_2") != 0 {
		t.Fatal("eating consumes the dish")
	}
	life := conn.last("life")["life"].(map[string]any)["food"].(map[string]any)["steak"].(map[string]any)
	if life["t"].(float64) != 2 || life["until"].(float64) != float64(now.Now().UnixMilli()+profession.FoodMs) {
		t.Fatalf("food = %v", life)
	}
	if st := conn.last("stats")["stats"].(map[string]any); st["atk"].(float64) != p.stats.Atk {
		t.Fatalf("stats sent: %v", st)
	}
	w.saves.Wait()
	var saved lifeState
	_ = json.Unmarshal(fp.saves[p.char.ID].Life, &saved)
	if saved.Food["steak"].T != 2 {
		t.Fatalf("the buff is saved: %s", fp.saves[p.char.ID].Life)
	}

	// another dish of another kind stacks; a drink multiplies the move speed
	give(t, w, p, "dish_drink_3", 1)
	give(t, w, p, "dish_pie_1", 1)
	for _, b := range []string{"dish_drink_3", "dish_pie_1"} {
		it := p.bag.Inv[slices.IndexFunc(p.bag.Inv, func(i item.Item) bool { return i.Base == b })]
		w.Handle(p, Input{T: "inv", Op: "use", UID: it.UID})
	}
	if p.stats.MoveMul != base.MoveMul*1.10 || p.stats.MaxHP != base.MaxHP+350 || p.stats.Atk != base.Atk+95 {
		t.Fatalf("drink x1.10, pie +350 hp, steak still on: %+v vs %+v", p.stats, base)
	}

	// it wears off after 30 minutes, and stats follow
	now.Add(29 * time.Minute)
	w.mu.Lock()
	w.tickFood(p, w.nowMs())
	w.mu.Unlock()
	if p.stats.Atk != base.Atk+95 {
		t.Fatal("still active at 29 minutes")
	}
	now.Add(2 * time.Minute)
	w.mu.Lock()
	w.tickFood(p, w.nowMs())
	w.mu.Unlock()
	if p.stats != base || len(p.life.Food) != 0 {
		t.Fatalf("all dishes worn off: %+v", p.stats)
	}
	if f := conn.last("life")["life"].(map[string]any)["food"].(map[string]any); len(f) != 0 {
		t.Fatalf("life resent without the dishes: %v", f)
	}
}

func TestEatingNonFoodAndJoinDropsOldFood(t *testing.T) {
	w, p, conn, now, _ := joinLife(t, fmt.Sprintf(`{"food":{"steak":{"t":3,"until":%d},"pie":{"t":1,"until":5},"soup":{"t":40,"until":%d}}}`,
		1_000_000+60_000, 1_000_000+60_000))
	if _, ok := p.life.Food["steak"]; !ok || len(p.life.Food) != 1 {
		t.Fatalf("only the live, valid dish survives a join: %v", p.life.Food)
	}
	give(t, w, p, "upgrade_stone", 1)
	w.Handle(p, Input{T: "inv", Op: "use", UID: p.bag.Inv[0].UID})
	if conn.last("no")["why"] != errNotUsable.Error() {
		t.Fatalf("stones are not food: %v", conn.last("no"))
	}
	_ = now
}

func TestForgeHappyPath(t *testing.T) {
	w, p, conn, _, fp := joinLife(t, `{}`)
	w.deps.Rand = constRand(0.5)
	p.char.Gold = 2000
	give(t, w, p, "iron_ore", 20)
	w.Handle(p, Input{T: "life", Op: "forge", Base: "longsword", Ilvl: 10, Stats: []string{"atk", "def"}})
	if no := conn.last("no"); no != nil {
		t.Fatalf("refused: %v", no)
	}
	var made *item.Item
	for i := range p.bag.Inv {
		if p.bag.Inv[i].Base == "longsword" && p.bag.Inv[i].Ilvl == 10 {
			made = &p.bag.Inv[i]
		}
	}
	if made == nil {
		t.Fatal("no item forged")
	}
	// smithing 1 rates 35/25/20/15/5: a roll of 0.5 is Rare (rarity 2), which has 2 sub-stats
	if made.Rar != 2 || len(made.Aff) != 2 || made.Up != 0 || made.Qty != 1 {
		t.Fatalf("forged %+v", made)
	}
	if made.Aff[0].Stat == made.Aff[1].Stat {
		t.Fatal("sub-stats are distinct")
	}
	if p.char.Gold != 500 || p.bag.CountBase("iron_ore") != 6 {
		t.Fatalf("paid 1500 gold and 14 ore: gold %d, ore %d", p.char.Gold, p.bag.CountBase("iron_ore"))
	}
	// a Rare at item level 10 is 50 smithing xp: level 2 with 10 over
	if v := p.life.Prof["smithing"]; v.Lv != 2 || v.Xp != 10 {
		t.Fatalf("smithing = %+v", v)
	}
	sys := conn.last("sys")
	if sys["cue"] != "upgrade_ok" || sys["text"] == "" {
		t.Fatalf("the forge animation waits for an upgrade_ok notice: %v", sys)
	}
	if conn.last("inv") == nil || conn.last("life") == nil || conn.last("loot") == nil {
		t.Fatal("forging resends inv and life")
	}
	w.saves.Wait()
	s := fp.saves[p.char.ID]
	var saved lifeState
	_ = json.Unmarshal(s.Life, &saved)
	if s.Gold != 500 || saved.Prof["smithing"].Lv != 2 || !slices.ContainsFunc(unmarshalInv(t, s.Inventory), func(i item.Item) bool { return i.Base == "longsword" }) {
		t.Fatalf("gold, bag and life land in one save: %+v", s)
	}
}

func unmarshalInv(t *testing.T, raw []byte) []item.Item {
	t.Helper()
	var inv []item.Item
	if err := json.Unmarshal(raw, &inv); err != nil {
		t.Fatal(err)
	}
	return inv
}

func TestForgeProofsRaiseRarity(t *testing.T) {
	w, p, _, _, _ := joinLife(t, `{}`)
	w.deps.Rand = constRand(0.4) // 40%: Epic needs the 20% bonus to cover it (normal and rare drained)
	p.char.Gold = 2000
	give(t, w, p, "iron_ore", 20)
	give(t, w, p, "proof_fearless", 205)
	w.Handle(p, Input{T: "life", Op: "forge", Base: "longsword", Ilvl: 10, Stats: []string{"atk"}, Proofs: 200})
	if p.bag.CountBase("proof_fearless") != 5 {
		t.Fatalf("200 proofs are offered: %d left", p.bag.CountBase("proof_fearless"))
	}
	var made item.Item
	for _, it := range p.bag.Inv {
		if it.Base == "longsword" {
			made = it
		}
	}
	// smithing 1 with a 20% bonus: 0/0/40/35/25, so a roll of 0.4 is Legendary (cumulative 40 is not above 40)
	if made.Rar != 4 || len(made.Aff) != 4 {
		t.Fatalf("forged %+v", made)
	}
}

func TestForgeRefusals(t *testing.T) {
	for _, c := range []struct {
		name  string
		setup func(t *testing.T, w *World, p *Player)
		in    Input
		err   string
	}{
		{"unknown level", nil, Input{Base: "longsword", Ilvl: 15, Stats: []string{"atk"}}, errForgeLevel.Error()},
		{"level 0", nil, Input{Base: "longsword", Ilvl: 0, Stats: []string{"atk"}}, errForgeLevel.Error()},
		{"another class's gear", nil, Input{Base: "oak_staff", Ilvl: 10, Stats: []string{"atk"}}, errForgeItem.Error()},
		{"not equipment", nil, Input{Base: "hp_potion", Ilvl: 10, Stats: []string{"atk"}}, errForgeItem.Error()},
		{"no stats", nil, Input{Base: "longsword", Ilvl: 10}, errForgePicks.Error()},
		{"six stats", nil, Input{Base: "longsword", Ilvl: 10, Stats: []string{"atk", "def", "crit", "dodge", "maxHp", "mdef"}}, errForgePicks.Error()},
		{"repeated stat", nil, Input{Base: "longsword", Ilvl: 10, Stats: []string{"atk", "atk"}}, errForgePicks.Error()},
		{"made up stat", nil, Input{Base: "longsword", Ilvl: 10, Stats: []string{"luck"}}, errForgePicks.Error()},
		{"proofs not in tens", nil, Input{Base: "longsword", Ilvl: 10, Stats: []string{"atk"}, Proofs: 15}, errForgeProofs.Error()},
		{"too many proofs", nil, Input{Base: "longsword", Ilvl: 10, Stats: []string{"atk"}, Proofs: 210}, errForgeProofs.Error()},
		{"negative proofs", nil, Input{Base: "longsword", Ilvl: 10, Stats: []string{"atk"}, Proofs: -10}, errForgeProofs.Error()},
		{"no gold", func(t *testing.T, w *World, p *Player) { p.char.Gold = 1499 }, Input{Base: "longsword", Ilvl: 10, Stats: []string{"atk"}}, errNoGold.Error()},
		{"no materials", func(t *testing.T, w *World, p *Player) { p.bag.TakeBase("iron_ore", 1) }, Input{Base: "longsword", Ilvl: 10, Stats: []string{"atk"}}, errNoMaterials.Error()},
		{"proofs not held", func(t *testing.T, w *World, p *Player) { give(t, w, p, "proof_fearless", 5) }, Input{Base: "longsword", Ilvl: 10, Stats: []string{"atk"}, Proofs: 10}, "Needs 10 Proof of Fearless"},
		{"full bag", func(t *testing.T, w *World, p *Player) {
			p.bag.Inv = nil
			fillBag(w, p, w.deps.Data.Items.BagSize-1)
			give(t, w, p, "iron_ore", 15) // one ore stays behind, so no slot frees for the sword
		}, Input{Base: "longsword", Ilvl: 10, Stats: []string{"atk"}}, item.ErrBagFull.Error()},
	} {
		t.Run(c.name, func(t *testing.T) {
			w, p, conn, _, _ := joinLife(t, `{}`)
			p.char.Gold = 1500
			if c.name != "full bag" {
				give(t, w, p, "iron_ore", 14)
			}
			if c.setup != nil {
				c.setup(t, w, p)
			}
			gold, ore, bag := p.char.Gold, p.bag.CountBase("iron_ore"), len(p.bag.Inv)
			in := c.in
			in.T, in.Op = "life", "forge"
			w.Handle(p, in)
			no := conn.last("no")
			if no == nil || no["why"] != c.err || no["a"] != "life" {
				t.Fatalf("refusal = %v, want %q", no, c.err)
			}
			if p.char.Gold != gold || p.bag.CountBase("iron_ore") != ore || len(p.bag.Inv) != bag || p.life.Prof["smithing"].Xp != 0 {
				t.Fatal("a refused forge changes nothing")
			}
		})
	}
}

func TestForgeStepTwoNeedsBothOres(t *testing.T) {
	w, p, conn, _, _ := joinLife(t, `{}`)
	w.deps.Rand = constRand(0.1)
	p.char.Gold = 4500
	give(t, w, p, "cobalt_ore", 22) // ilvl 30 is tier 2: 22 cobalt and 7 iron
	w.Handle(p, Input{T: "life", Op: "forge", Base: "longsword", Ilvl: 30, Stats: []string{"atk"}})
	if conn.last("no")["why"] != errNoMaterials.Error() {
		t.Fatalf("iron is needed too: %v", conn.last("no"))
	}
	give(t, w, p, "iron_ore", 7)
	w.Handle(p, Input{T: "life", Op: "forge", Base: "longsword", Ilvl: 30, Stats: []string{"atk"}})
	if p.char.Gold != 0 || p.bag.CountBase("cobalt_ore") != 0 || p.bag.CountBase("iron_ore") != 0 || p.bag.CountBase("longsword") != 1 {
		t.Fatalf("forged at step 3: gold %d, bag %+v", p.char.Gold, p.bag.Inv)
	}
	// roll 0.1 is Common (rarity 0): one sub-stat, and 4*30*2 = 240 xp: level 2 (40) and 3 (113) leave 87
	if v := p.life.Prof["smithing"]; v.Lv != 3 || v.Xp != 87 {
		t.Fatalf("smithing = %+v", v)
	}
}

func TestLifeSurvivesLeaveAndRejoin(t *testing.T) {
	w, p, _, _, fp := joinLife(t, `{}`)
	p.gainProf("fishing", 50)
	w.Leave(p)
	w.saves.Wait()
	c := Character{ID: 1, UUID: "u-1", Name: "Tess", Job: "knight", Stage: 1, Level: 1, Life: fp.saves[1].Life}
	conn := &fakeConn{}
	q := w.Join(conn, c)
	if v := q.life.Prof["fishing"]; v.Lv != 2 || v.Xp != 10 {
		t.Fatalf("fishing after rejoin = %+v", v)
	}
}

// toWater puts the player on the walkable tile of the start zone nearest to water (or far from it when away).
func toWater(t *testing.T, w *World, p *Player, away bool) {
	t.Helper()
	z := p.zone.def
	for ty := 3; ty < z.H-3; ty++ {
		for tx := 3; tx < z.W-3; tx++ {
			x, y := gamedata.TileCenter(tx), gamedata.TileCenter(ty)
			if !z.Blocked(x, y) && atWater(z, x, y) != away {
				p.x, p.y = x, y
				return
			}
		}
	}
	t.Fatal("no such tile")
}

func TestFishCatchRules(t *testing.T) {
	for _, c := range []struct {
		name    string
		life    string
		away    bool
		wantErr string
		energy  int
	}{
		{"catches the tier 1 fish", `{}`, false, "", 198},
		{"needs water", `{}`, true, "Stand at the water to fish", 200},
		{"needs energy", `{"energy":{"n":1,"day":0}}`, false, "Not enough energy: this takes 2, you have 1 (it fills again tomorrow)", 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			w, p, conn, _, fp := joinLife(t, c.life)
			toWater(t, w, p, c.away)
			w.Handle(p, Input{T: "life", Op: "fish"})
			mat := w.deps.Data.Life.Mat("fishing", 1)
			if c.wantErr != "" {
				if no := conn.last("no"); no == nil || no["why"] != c.wantErr || no["a"] != "life" {
					t.Fatalf("refusal = %v, want %q", no, c.wantErr)
				}
				if p.bag.CountBase(mat) != 0 || p.life.Prof["fishing"].Xp != 0 {
					t.Fatal("a refused cast gives nothing")
				}
				return
			}
			if p.bag.CountBase(mat) != 1 || p.life.Energy.N != c.energy || p.life.Prof["fishing"].Xp != 30 {
				t.Fatalf("fish %d energy %d xp %+v (no: %v)", p.bag.CountBase(mat), p.life.Energy.N, p.life.Prof["fishing"], conn.last("no"))
			}
			if conn.last("loot") == nil || conn.last("inv") == nil || conn.last("life") == nil {
				t.Fatal("a catch sends loot, inv and life")
			}
			w.saves.Wait()
			if fp.saves[1].Life == nil {
				t.Fatal("the catch is saved")
			}
		})
	}
}

func TestFishCooldownLevelAndHaul(t *testing.T) {
	w, p, conn, now, _ := joinLife(t, `{"prof":{"fishing":{"lv":50,"xp":0}}}`)
	w.deps.Rand = constRand(0) // best haul roll: x4
	toWater(t, w, p, false)
	mat := w.deps.Data.Life.Mat("fishing", 1)
	w.Handle(p, Input{T: "life", Op: "fish"})
	if p.bag.CountBase(mat) != 4 {
		t.Fatalf("level 50 haul = %d, want 4", p.bag.CountBase(mat))
	}
	w.Handle(p, Input{T: "life", Op: "fish"})
	if no := conn.last("no"); no == nil || no["why"] != errFishCooling.Error() || p.bag.CountBase(mat) != 4 {
		t.Fatalf("a second cast within 4 s is refused: %v", no)
	}
	now.Add(3999 * time.Millisecond)
	w.Handle(p, Input{T: "life", Op: "fish"})
	if p.bag.CountBase(mat) != 4 {
		t.Fatal("still cooling at 3999 ms")
	}
	now.Add(1 * time.Millisecond)
	w.Handle(p, Input{T: "life", Op: "fish"})
	if p.bag.CountBase(mat) != 8 {
		t.Fatal("cast again after 4 s")
	}
}

func TestFishLevelsUpAndRefusesBagFullAndOtherZones(t *testing.T) {
	w, p, conn, _, _ := joinLife(t, `{"prof":{"fishing":{"lv":1,"xp":30}}}`)
	toWater(t, w, p, false)
	w.Handle(p, Input{T: "life", Op: "fish"})
	if v := p.life.Prof["fishing"]; v.Lv != 2 || v.Xp != 20 {
		t.Fatalf("30 + 30 xp = level 2 with 20 left over, got %+v", v)
	}

	w, p, conn, now, _ := joinLife(t, `{}`)
	toWater(t, w, p, false)
	fillBag(w, p, 1000)
	before := p.life.Energy
	w.Handle(p, Input{T: "life", Op: "fish"})
	if no := conn.last("no"); no == nil || no["why"] != item.ErrBagFull.Error() || p.life.Energy != before || p.life.Prof["fishing"].Xp != 0 {
		t.Fatalf("a full bag refuses and spends nothing: %v", no)
	}
	_ = now

	// Only field zones have fishing; a dungeon (or the prologue) does not.
	w2, p2, conn2, _, _ := joinLife(t, `{}`)
	toWater(t, w2, p2, false)
	for id, z := range w2.deps.Data.Zones {
		if z.Kind == "dungeon" {
			p2.zone = w2.zone(id)
			break
		}
	}
	w2.Handle(p2, Input{T: "life", Op: "fish"})
	if no := conn2.last("no"); no == nil || no["why"] != errNoFishing.Error() {
		t.Fatalf("dungeons have no fishing: %v", no)
	}
	_ = conn
}

func TestFishGateAtHigherTier(t *testing.T) {
	w, p, conn, _, _ := joinLife(t, `{}`)
	p.zone = w.zone("verdant") // level 4..10: tier 1; use a level-20+ field for tier 2
	for id, z := range w.deps.Data.Zones {
		if z.Kind == "field" && z.Level[0] >= 20 && z.Level[0] < 40 {
			p.zone = w.zone(id)
			break
		}
	}
	toWater(t, w, p, false)
	w.Handle(p, Input{T: "life", Op: "fish"})
	want := "Requires Fishing level 5 to catch " + w.deps.Data.Items.Def(w.deps.Data.Life.Mat("fishing", 2)).Name + " (tier 2). Your Fishing is level 1."
	if no := conn.last("no"); no == nil || no["why"] != want {
		t.Fatalf("refusal = %v, want %q", no, want)
	}
}

func TestFishThenCookEndToEnd(t *testing.T) {
	w, p, conn, now, _ := joinLife(t, `{}`)
	toWater(t, w, p, false)
	herb := w.deps.Data.Life.Mat("herbalism", 1)
	for i := 0; i < 5; i++ {
		w.Handle(p, Input{T: "life", Op: "fish"})
		now.Add(fishCooldownMs * time.Millisecond)
	}
	fish := w.deps.Data.Life.Mat("fishing", 1)
	if p.bag.CountBase(fish) != 5 {
		t.Fatalf("5 casts, %d fish (no: %v)", p.bag.CountBase(fish), conn.last("no"))
	}
	for i := 0; i < 5; i++ { // gather the herbs from a node, as a player would
		id := addNode(t, w, p, herb)
		w.Handle(p, Input{T: "obj", Op: "gather", Key: id})
		now.Add(time.Minute)
		w.deps.Data.Objects[StartZone] = w.deps.Data.Objects[StartZone][:len(w.deps.Data.Objects[StartZone])-1]
		delete(p.nodeCd, id)
	}
	if p.bag.CountBase(herb) != 5 {
		t.Fatalf("herbs = %d (no: %v)", p.bag.CountBase(herb), conn.last("no"))
	}
	w.Handle(p, Input{T: "life", Op: "cook", Food: "steak", Tier: 1})
	if p.bag.CountBase("dish_steak_1") != 1 || p.bag.CountBase(fish) != 0 || p.bag.CountBase(herb) != 0 {
		t.Fatalf("cooked: dish %d fish %d herb %d (no: %v)", p.bag.CountBase("dish_steak_1"), p.bag.CountBase(fish), p.bag.CountBase(herb), conn.last("no"))
	}
}
