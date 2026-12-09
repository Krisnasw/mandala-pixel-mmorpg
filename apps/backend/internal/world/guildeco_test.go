package world

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/gamedata"
	"testing"
	"time"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
)

// ecoGuild is a guild of Tess (leader) and Bran (recruit) on a settable clock.
func ecoGuild(t *testing.T) (*World, *fakeGuilds, *guild, *Player, *Player, *fakeConn, *fakeConn, *testClock) {
	t.Helper()
	w, store, a, b, ca, cb := guildOfTwo(t)
	w.saves.Wait() // background saves read the clock
	clock := &testClock{now: time.UnixMilli(1_000_000)}
	w.deps.Now = clock.Now
	return w, store, w.guildOf(a), a, b, ca, cb, clock
}

func refused(c *fakeConn, want string) bool {
	return c.last("no") != nil && c.last("no")["why"] == want
}

func TestGuildDepositIsForeverAndSavedWithTheGold(t *testing.T) {
	w, store, g, a, b, ca, cb, _ := ecoGuild(t)
	b.char.Gold = 300
	w.Handle(a, Input{T: "guild", Op: "deposit", Gold: 0})
	if !refused(ca, errBadGold.Error()) {
		t.Fatal("zero gold is refused")
	}
	w.Handle(a, Input{T: "guild", Op: "deposit", Gold: 99999})
	if !refused(ca, errNoGold.Error()) || g.Bank != 0 {
		t.Fatal("can't deposit gold you don't have")
	}
	w.Handle(a, Input{T: "guild", Op: "deposit", Gold: 1000})
	w.Handle(b, Input{T: "guild", Op: "deposit", Gold: 300}) // a recruit may deposit too
	w.saves.Wait()
	if g.Bank != 1300 || a.char.Gold != 3000 || b.char.Gold != 0 {
		t.Fatalf("bank %d, gold %d/%d", g.Bank, a.char.Gold, b.char.Gold)
	}
	if store.guilds[g.ID].Bank != 1300 || store.saved[a.char.ID].Gold != 3000 || len(store.logs) != 2 {
		t.Fatal("the bank, the gold and the log are saved together")
	}
	v := ca.last("guild")["guild"].(map[string]any)
	if v["bank"] != 1300.0 || len(v["log"].([]any)) != 2 || v["log"].([]any)[0].(map[string]any)["text"] != "Bran deposited 300 gold." {
		t.Fatalf("the view has the bank and the newest line first: %v", v["log"])
	}
	if cb.last("guild")["guild"].(map[string]any)["bank"] != 1300.0 {
		t.Fatal("every member sees the new bank")
	}
}

func TestGuildBuildRules(t *testing.T) {
	w, store, g, a, b, ca, cb, _ := ecoGuild(t)
	build := func(p *Player, name string) { w.Handle(p, Input{T: "guild", Op: "build", B: name}) }
	build(b, "barracks")
	if !refused(cb, errGuildRank.Error()) {
		t.Fatal("recruits don't build")
	}
	build(a, "moat")
	if !refused(ca, "Unknown building") {
		t.Fatal("unknown building")
	}
	build(a, "barracks")
	if !refused(ca, "The guild bank needs 100000 gold for this upgrade") {
		t.Fatalf("an empty bank can't pay: %v", ca.last("no"))
	}
	a.char.Gold = 300000
	w.Handle(a, Input{T: "guild", Op: "deposit", Gold: 300000})
	build(a, "weaponry")
	build(a, "weaponry")
	w.saves.Wait()
	if g.buildings["weaponry"] != 2 || g.Bank != 100000 || w.guildPoints(g) != 3 {
		t.Fatalf("two levels for 200000: %v bank %d points %d", g.buildings, g.Bank, w.guildPoints(g))
	}
	atk := a.stats.Atk
	g.buildings["weaponry"] = 30
	w.guildStats(g)
	if a.stats.Atk <= atk {
		t.Fatalf("weaponry adds attack for members: %v -> %v", atk, a.stats.Atk)
	}
	g.buildings["weaponry"] = 2
	w.guildStats(g)
	if store.guilds[g.ID].Bank != 100000 || string(store.guilds[g.ID].Buildings) == "" || len(store.logs) != 3 {
		t.Fatalf("the spend is stored: %+v", store.guilds[g.ID])
	}
	v := ca.last("guild")["guild"].(map[string]any)
	if v["points"] != 3.0 || v["buildings"].(map[string]any)["weaponry"] != 2.0 {
		t.Fatalf("the view shows points and buildings: %v", v)
	}
	g.buildings["barracks"] = 10
	build(a, "barracks")
	if !refused(ca, "That building is at the highest level of tier 1: raise the guild's tier first") {
		t.Fatal("tier 1 caps buildings at 10")
	}
	g.buildings["barracks"] = 0
	g.Level = 1
	for _, n := range []string{"treasury", "kitchen", "fortress"} {
		g.buildings[n] = 1
	}
	g.buildings["weaponry"] = 2 // 5 points spent in all with barracks 0: 2+3 = 5
	g.buildings["kitchen"] = 3
	build(a, "barracks")
	if !refused(ca, "The guild has no points to spend: it earns five with each guild level") {
		t.Fatalf("no points: %v", ca.last("no"))
	}
}

func TestGuildTierUp(t *testing.T) {
	w, store, g, a, b, ca, cb, _ := ecoGuild(t)
	w.Handle(b, Input{T: "guild", Op: "tier"})
	if !refused(cb, errTierLeader.Error()) {
		t.Fatal("only the leader raises the tier")
	}
	w.Handle(a, Input{T: "guild", Op: "tier"})
	if !refused(ca, "Every building must reach level 10 first") {
		t.Fatal("buildings first")
	}
	for name := range g.buildings {
		g.buildings[name] = 10
	}
	w.Handle(a, Input{T: "guild", Op: "tier"})
	if !refused(ca, "The guild bank needs 10000000 gold to reach tier 2") {
		t.Fatalf("the bank pays: %v", ca.last("no"))
	}
	g.Bank = 10_000_000 + 5
	w.Handle(a, Input{T: "guild", Op: "tier"})
	w.saves.Wait()
	if g.Tier != 2 || g.Bank != 5 || store.guilds[g.ID].Tier != 2 || store.guilds[g.ID].Bank != -10_000_000 {
		// the fake's bank only saw the delta: the test set the bank directly
		t.Fatalf("tier %d bank %d stored %+v", g.Tier, g.Bank, store.guilds[g.ID])
	}
	g.Tier, g.Bank = 3, 1<<40
	w.Handle(a, Input{T: "guild", Op: "tier"})
	if !refused(ca, "The guild is at its highest tier") {
		t.Fatal("tier 3 is the top")
	}
}

func TestGuildCheckinAndDonateOncePerDay(t *testing.T) {
	w, store, g, a, _, ca, _, clock := ecoGuild(t)
	a.char.Gold = 25000
	w.Handle(a, Input{T: "guild", Op: "checkin"})
	w.Handle(a, Input{T: "guild", Op: "checkin"})
	if !refused(ca, errCheckedIn.Error()) || a.life.GP.GP != 5 || a.life.GP.W.Ci != 1 {
		t.Fatalf("one check-in a day: %+v", a.life.GP)
	}
	w.Handle(a, Input{T: "guild", Op: "donate"})
	w.Handle(a, Input{T: "guild", Op: "donate"})
	w.saves.Wait()
	if !refused(ca, errDonated.Error()) || a.life.GP.GP != 15 || a.char.Gold != 15000 || g.Bank != 0 {
		t.Fatalf("donating spends gold for points, not banked: %+v gold %d", a.life.GP, a.char.Gold)
	}
	if store.saved[a.char.ID].Gold != 15000 || len(store.logs) != 1 {
		t.Fatal("the donation is saved with the gold")
	}
	var life struct{ GP gpState }
	_ = json.Unmarshal(store.saved[a.char.ID].Life, &life)
	if life.GP.GP != 15 {
		t.Fatal("points are saved with the character")
	}
	if ca.last("life")["life"].(map[string]any)["gp"].(map[string]any)["gp"] != 15.0 {
		t.Fatal("the client gets its life.gp")
	}
	clock.Add(24 * time.Hour)
	a.char.Gold = 5000
	w.Handle(a, Input{T: "guild", Op: "checkin"})
	if a.life.GP.GP != 20 {
		t.Fatalf("a new day checks in again: %+v", a.life.GP)
	}
	w.Handle(a, Input{T: "guild", Op: "donate"})
	if !refused(ca, "Donating takes 10000 gold") {
		t.Fatal("a donation costs 10000")
	}
}

func TestGuildShop(t *testing.T) {
	w, _, _, a, _, ca, _, clock := ecoGuild(t)
	buy := func(line string, qty int) { w.Handle(a, Input{T: "guild", Op: "gbuy", Line: line, Qty: qty}) }
	count := func(base string) int {
		n := 0
		for _, it := range a.bag.Inv {
			if it.Base == base {
				n += it.Qty
			}
		}
		return n
	}
	a.life.GP.GP = 100
	buy("nope", 1)
	if !refused(ca, errShopUnknown.Error()) {
		t.Fatal("unknown line")
	}
	buy("stone", 0)
	if !refused(ca, errShopQty.Error()) {
		t.Fatal("quantity 0")
	}
	buy("stone", 4)
	if a.life.GP.GP != 88 || count("upgrade_stone") != 4 || a.life.GP.B["stone"] != 4 {
		t.Fatalf("4 stones at 3 GP: %d GP, %d stones", a.life.GP.GP, count("upgrade_stone"))
	}
	buy("banner", 2)
	if !refused(ca, "You can buy 1 more of that this week") {
		t.Fatal("the banner is limited to 1")
	}
	a.life.GP.GP = 1000
	buy("banner", 1)
	buy("banner", 1)
	if !refused(ca, errShopLimit.Error()) || count("guild_banner") != 1 || a.life.GP.GP != 850 {
		t.Fatalf("one banner a week: gp %d, banners %d", a.life.GP.GP, count("guild_banner"))
	}
	a.life.GP.GP = 1
	buy("stone", 1)
	if !refused(ca, errShopPoints.Error()) {
		t.Fatal("not enough points")
	}
	a.life.GP.GP = 100
	a.bag.Inv = nil
	for i := 0; i < w.deps.Data.Items.BagSize; i++ {
		a.bag.Inv = append(a.bag.Inv, item.Item{UID: fmt.Sprint("x", i), Base: "hp_potion", Qty: 1, Aff: []item.Affix{}})
	}
	buy("scrap", 1)
	if !refused(ca, item.ErrBagFull.Error()) || a.life.GP.GP != 100 {
		t.Fatal("a full bag keeps the points")
	}
	clock.Add(7 * 24 * time.Hour)
	a.bag.Inv = nil
	a.life.GP.GP = 1000
	buy("stone", 50)
	if a.life.GP.B["stone"] != 50 || a.life.GP.GP != 850 {
		t.Fatalf("the week rolled over, the stone count restarted: %+v", a.life.GP.B)
	}
}

func TestGuildBannerBoostsKillExp(t *testing.T) {
	w, _, g, a, b, ca, _, clock := ecoGuild(t)
	if w.expBonus(a, 100) != 100 {
		t.Fatal("no bonus without a banner or barracks")
	}
	g.buildings["barracks"] = 10
	if w.expBonus(a, 100) != 110 {
		t.Fatalf("barracks +1%% a level: %d", w.expBonus(a, 100))
	}
	w.mu.Lock()
	w.deps.Data.Items.Add(&a.bag, []item.Item{{Base: "guild_banner", Qty: 2, Ilvl: 1, Aff: []item.Affix{}}}, newUID)
	uid := a.bag.Inv[len(a.bag.Inv)-1].UID
	w.mu.Unlock()
	w.Handle(a, Input{T: "inv", Op: "use", UID: uid})
	if w.expBonus(a, 100) != 160 || a.life.GP.Ban != clock.Now().UnixMilli()+6*3600*1000 {
		t.Fatalf("barracks and banner add: %d", w.expBonus(a, 100))
	}
	w.Handle(a, Input{T: "inv", Op: "use", UID: uid})
	if !refused(ca, errBannerRaised.Error()) {
		t.Fatal("one banner at a time")
	}
	if w.expBonus(b, 100) != 110 {
		t.Fatal("the banner is the user's own")
	}
	clock.Add(7 * time.Hour)
	if w.expBonus(a, 100) != 110 {
		t.Fatal("the banner burns out")
	}
}

func TestGuildKillsLevelItUpAndSurviveARestart(t *testing.T) {
	w, store, g, a, b, _, _, _ := ecoGuild(t)
	m := &monster{def: &gamedata.Monster{ID: "plain", Level: 1}} // a normal kill: 1 guild point
	w.mu.Lock()
	g.Exp = w.deps.Data.Guild.ExpToNext[1] - 1
	w.guildKill(a, m)
	w.mu.Unlock()
	w.saves.Wait()
	if g.Level != 2 || g.Exp != 0 || w.guildCap(g) != 25 || w.guildPoints(g) != 10 {
		t.Fatalf("level %d exp %d cap %d", g.Level, g.Exp, w.guildCap(g))
	}
	w.Handle(a, Input{T: "guild", Op: "deposit", Gold: 1000})
	g.buildings["kitchen"] = 4
	w.mu.Lock()
	w.saveGuild(g)
	w.persist("eco", func(ctx context.Context) error { return store.SaveGuildEconomy(ctx, *g.econ()) })
	w.mu.Unlock()
	w.Leave(a)
	w.Leave(b)
	w.saves.Wait()

	w2, _, _ := setup(t)
	w2.deps.Guilds = store
	if err := w2.LoadGuilds(context.Background()); err != nil {
		t.Fatal(err)
	}
	g2 := w2.guilds[g.ID]
	if g2.Level != 2 || g2.Bank != 1000 || g2.buildings["kitchen"] != 4 || len(g2.log) == 0 {
		t.Fatalf("economy is back: level %d bank %d %v log %d", g2.Level, g2.Bank, g2.buildings, len(g2.log))
	}
}
