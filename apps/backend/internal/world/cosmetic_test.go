package world

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/profession"
)

func life(w *World, p *Player, op string, in Input) {
	in.T, in.Op = "life", op
	w.Handle(p, in)
}

func why(c *fakeConn) any {
	if m := c.last("no"); m != nil {
		return m["why"]
	}
	return nil
}

// setAP gives activity points under the lock, the way a feature that earns them would.
func setAP(w *World, p *Player, n int64) {
	w.mu.Lock()
	p.life.Act.N = n
	w.mu.Unlock()
}

func atMerchant(w *World, p *Player) {
	m := w.deps.Data.Items.Merchants[StartZone][0]
	w.mu.Lock()
	p.x, p.y = m.X, m.Y
	w.mu.Unlock()
}

func TestInputReadsDyeChannelAsNumberAndChatChannelAsString(t *testing.T) {
	var in Input
	if err := json.Unmarshal([]byte(`{"t":"life","op":"dye","ch":2,"dye":"dye_azure","locks":[1],"ok":true}`), &in); err != nil {
		t.Fatal(err)
	}
	if in.ChN != 2 || in.Dye != "dye_azure" || in.Locks[0] != 1 || !in.OK {
		t.Fatalf("%+v", in)
	}
	in = Input{}
	if json.Unmarshal([]byte(`{"t":"chat","ch":"world","text":"hi"}`), &in) != nil || in.Ch != "world" {
		t.Fatalf("chat channel: %+v", in)
	}
}

func TestDyeUsesOneDyeAndEveryoneSeesIt(t *testing.T) {
	w, p, conn, _, _ := joinLife(t, `{}`)
	other := w.Join(&fakeConn{}, Character{ID: 2, UUID: "u-2", Name: "Bo", Job: "knight", Stage: 1, Level: 1})
	life(w, p, "dye", Input{ChN: 1, Dye: "dye_azure"})
	if why(conn) != errNoDye.Error() {
		t.Fatalf("no dye in the bag: %v", why(conn))
	}
	give(t, w, p, "dye_azure", 2)
	life(w, p, "dye", Input{ChN: 3, Dye: "dye_azure"})
	life(w, p, "dye", Input{ChN: 1, Dye: "dye_nope"})
	if why(conn) != errBadDye.Error() || p.bag.CountBase("dye_azure") != 2 {
		t.Fatal("bad channel or dye must cost nothing")
	}
	life(w, p, "dye", Input{ChN: 1, Dye: "dye_azure"})
	i := w.deps.Data.Life.Cosmetics.DyeIndex("dye_azure")
	if p.life.Cos.D1 != "dye_azure" || p.bag.CountBase("dye_azure") != 1 || p.ap["d1"] != float64(i) {
		t.Fatalf("dye applied: %+v ap=%v", p.life.Cos, p.ap)
	}
	if conn.last("life")["life"].(map[string]any)["cos"].(map[string]any)["d1"] != "dye_azure" {
		t.Fatal("the client is told")
	}
	life(w, p, "dye", Input{ChN: 1, Dye: "dye_azure"})
	if why(conn) != errSameDye.Error() || p.bag.CountBase("dye_azure") != 1 {
		t.Fatal("the same colour again must not waste a dye")
	}
	w.mu.Lock()
	snap := p.zone.snapFor(other, w.nowMs(), nil, nil)
	w.mu.Unlock()
	seen := false
	for _, a := range snap["add"].([]any) {
		if m, ok := a.(map[string]any); ok && m["id"] == p.char.ID {
			var ap map[string]any
			_ = json.Unmarshal(m["ap"].(rawJSON), &ap)
			seen = ap["d1"] == float64(i)
		}
	}
	if !seen {
		t.Fatalf("others must get the new colours: %v", snap["add"])
	}
	life(w, p, "undye", Input{ChN: 1})
	if p.life.Cos.D1 != "" || p.ap["d1"] != nil || p.bag.CountBase("dye_azure") != 1 {
		t.Fatal("undye is free and clears the colour")
	}
}

func TestBuyDyeForActivityPointsAndGold(t *testing.T) {
	w, p, conn, _, _ := joinLife(t, `{}`)
	life(w, p, "buydye", Input{Key: "dye_ember"})
	if why(conn) != errNoMerchant.Error() {
		t.Fatalf("needs a merchant: %v", why(conn))
	}
	atMerchant(w, p)
	life(w, p, "buydye", Input{Key: "dye_ember"})
	if why(conn) != errNoAP.Error() {
		t.Fatalf("no points: %v", why(conn))
	}
	life(w, p, "buydye", Input{Key: "dye_crimson"})
	if why(conn) != errBadDye.Error() {
		t.Fatal("a gold dye is not sold for points")
	}
	setAP(w, p, 350)
	life(w, p, "buydye", Input{Key: "dye_ember"})
	if p.bag.CountBase("dye_ember") != 1 || p.life.Act.N != 50 {
		t.Fatalf("300 points for the rare dye: %d left", p.life.Act.N)
	}
	w.mu.Lock()
	p.char.Gold = 1500
	w.mu.Unlock()
	w.Handle(p, Input{T: "inv", Op: "buy", Base: "dye_crimson", Qty: 1})
	if p.bag.CountBase("dye_crimson") != 1 || p.char.Gold != 0 {
		t.Fatal("a gold dye is sold by the merchant for 1500")
	}
	w.Handle(p, Input{T: "inv", Op: "buy", Base: "dye_ember", Qty: 1})
	if p.bag.CountBase("dye_ember") != 1 {
		t.Fatal("the shop's buy never sells a rare dye for gold")
	}
}

func TestWearOnlyOwnedPiecesInTheirSlot(t *testing.T) {
	w, p, conn, _, _ := joinLife(t, `{"cos":{"own":["cos_rune_crown","nonsense"],"head":"cos_wyrm_horns","back":"cos_rune_crown"}}`)
	if p.life.Cos.Head != "" || p.life.Cos.Back != "" || !slices.Equal(p.life.Cos.Own, []string{"cos_rune_crown"}) {
		t.Fatalf("stored looks are cleaned like the client does: %+v", p.life.Cos)
	}
	life(w, p, "wear", Input{Slot: "head", Key: "cos_wyrm_horns"})
	if why(conn) != errBadPiece.Error() {
		t.Fatal("not owned")
	}
	life(w, p, "wear", Input{Slot: "body", Key: "cos_rune_crown"})
	if why(conn) != errBadPiece.Error() || p.life.Cos.Body != "" {
		t.Fatal("wrong slot")
	}
	life(w, p, "wear", Input{Slot: "head", Key: "cos_rune_crown"})
	if p.life.Cos.Head != "cos_rune_crown" || p.ap["ch"] != float64(1) {
		t.Fatalf("worn: %+v %v", p.life.Cos, p.ap)
	}
	life(w, p, "wear", Input{Slot: "head", Key: ""})
	if p.life.Cos.Head != "" || p.ap["ch"] != nil {
		t.Fatal("none takes it off")
	}
}

func TestAuraGlowsAreBoughtOnceAndSeenByOthers(t *testing.T) {
	w, p, conn, _, _ := joinLife(t, `{"auras":["violet","bogus"],"aura":"bogus"}`)
	if p.life.Aura != "" || !slices.Equal(p.life.Auras, []string{"violet"}) {
		t.Fatalf("cleaned: %v %q", p.life.Auras, p.life.Aura)
	}
	life(w, p, "aura", Input{Key: "emerald"})
	if why(conn) != errNoAura.Error() {
		t.Fatal("not owned")
	}
	life(w, p, "buyaura", Input{Key: "violet"})
	if why(conn) != errAuraSale.Error() {
		t.Fatal("a free glow is not for sale")
	}
	life(w, p, "buyaura", Input{Key: "crimson"})
	if why(conn) != errNoGold.Error() {
		t.Fatal("needs the gold")
	}
	w.mu.Lock()
	p.char.Gold = 30000
	w.mu.Unlock()
	life(w, p, "buyaura", Input{Key: "crimson"})
	if p.char.Gold != 5000 || !slices.Contains(p.life.Auras, "crimson") {
		t.Fatalf("25,000 gold: %d %v", p.char.Gold, p.life.Auras)
	}
	life(w, p, "buyaura", Input{Key: "crimson"})
	if why(conn) != errAuraOwned.Error() || p.char.Gold != 5000 {
		t.Fatal("never twice")
	}
	life(w, p, "aura", Input{Key: "crimson"})
	if p.life.Aura != "crimson" || p.remote()["wk"] != "crimson" {
		t.Fatal("worn and visible to others")
	}
	life(w, p, "aura", Input{Key: ""})
	if _, ok := p.remote()["wk"]; ok {
		t.Fatal("off")
	}
}

func TestBlessingCostsPointsStacksCapsAndExpires(t *testing.T) {
	w, p, conn, clock, _ := joinLife(t, `{}`)
	const hour = int64(3_600_000)
	life(w, p, "bless", Input{})
	if why(conn) != errNoAP.Error() {
		t.Fatal("needs 1000 points")
	}
	setAP(w, p, 10_000)
	life(w, p, "bless", Input{})
	now := w.nowMs()
	if p.life.Act.N != 9000 || p.life.Act.Bless != now+3*hour || !w.blessed(p) {
		t.Fatalf("3 hours for 1000: %+v", p.life.Act)
	}
	if got := w.expBonus(p, 100); got != 120 {
		t.Fatalf("+20%% EXP: %d", got)
	}
	if w.blessBonus(p, "gold") != 0.2 || w.blessBonus(p, "drop") != 0.1 {
		t.Fatal("+20% gold, +10% drops")
	}
	for range 6 {
		life(w, p, "bless", Input{})
	}
	if p.life.Act.Bless != now+21*hour || p.life.Act.N != 3000 {
		t.Fatalf("seven purchases: %d h", (p.life.Act.Bless-now)/hour)
	}
	w.mu.Lock()
	p.life.Act.Bless = now + 22*hour
	w.mu.Unlock()
	life(w, p, "bless", Input{})
	if why(conn) != errBlessOver.Error() || p.life.Act.Bless != now+22*hour || p.life.Act.N != 3000 {
		t.Fatal("an overflow needs the player's say-so")
	}
	life(w, p, "bless", Input{OK: true})
	if p.life.Act.Bless != now+24*hour || p.life.Act.N != 2000 {
		t.Fatalf("capped at 24 hours: %d h, %d", (p.life.Act.Bless-now)/hour, p.life.Act.N)
	}
	life(w, p, "bless", Input{OK: true})
	if why(conn) != errBlessFull.Error() || p.life.Act.N != 2000 {
		t.Fatal("a full blessing is refused")
	}
	clock.now = clock.now.Add(25 * 3600_000 * 1e6)
	if w.blessed(p) || w.expBonus(p, 100) != 100 {
		t.Fatal("the blessing runs out")
	}
}

func rerollItem(t *testing.T, w *World, p *Player) item.Item {
	t.Helper()
	var base string
	for _, d := range w.deps.Data.Items.List {
		if d.Kind == "equip" && d.Unique == nil {
			base = d.ID
			break
		}
	}
	it := w.deps.Data.Items.Roll(constRand(0.3), base, 50, 4)
	it.UID = "rr-1"
	w.mu.Lock()
	p.bag.Inv = append(p.bag.Inv, it)
	w.mu.Unlock()
	return it
}

func TestRerollKeepsLocksAndChargesGoldAndPoints(t *testing.T) {
	w, p, conn, _, _ := joinLife(t, `{}`)
	w.deps.Rand = constRand(0.5)
	it := rerollItem(t, w, p)
	if len(it.Aff) < 3 {
		t.Fatalf("test item needs sub-stats: %v", it.Aff)
	}
	life(w, p, "reroll", Input{UID: "rr-1"})
	if why(conn) != "Requires 400000 gold" {
		t.Fatalf("level 50: 100000 x 4 gold, got %v", why(conn))
	}
	w.mu.Lock()
	p.char.Gold = 1_000_000
	w.mu.Unlock()
	life(w, p, "reroll", Input{UID: "rr-1"})
	if why(conn) != "Requires 500 activity points" {
		t.Fatalf("100 per 10 levels: %v", why(conn))
	}
	setAP(w, p, 5000)
	life(w, p, "reroll", Input{UID: "rr-1", Locks: []int{0, 0}})
	life(w, p, "reroll", Input{UID: "rr-1", Locks: []int{9}})
	if why(conn) != "Invalid locks" || p.char.Gold != 1_000_000 {
		t.Fatal("bad locks cost nothing")
	}
	all := make([]int, len(it.Aff))
	for i := range all {
		all[i] = i
	}
	life(w, p, "reroll", Input{UID: "rr-1", Locks: all})
	if why(conn) != "At least one sub-stat must stay unlocked" {
		t.Fatal("one must stay unlocked")
	}
	life(w, p, "reroll", Input{UID: "rr-1", Locks: []int{0}})
	got, _ := p.bag.Peek("rr-1")
	if got.RR != 1 || got.Aff[0] != it.Aff[0] || got.Ilvl != it.Ilvl || got.Rar != it.Rar {
		t.Fatalf("locked sub-stat stays, count goes up: %+v -> %+v", it, got)
	}
	for _, a := range got.Aff[1:] {
		if a.Stat == it.Aff[0].Stat {
			t.Fatal("an unlocked slot never repeats a locked stat")
		}
	}
	if p.char.Gold != 600_000 || p.life.Act.N != 5000-700 {
		t.Fatalf("400000 gold, 500+200 points: %d gold %d points", p.char.Gold, p.life.Act.N)
	}
	w.mu.Lock()
	p.char.Gold = 450_000
	w.mu.Unlock()
	life(w, p, "reroll", Input{UID: "rr-1"})
	if why(conn) != "Requires 500000 gold" {
		t.Fatalf("a quarter more gold the second time: %v", why(conn))
	}
}

func TestRerollStopsAtFiveAndRefusesPlainItems(t *testing.T) {
	w, p, conn, _, _ := joinLife(t, `{}`)
	rerollItem(t, w, p)
	w.mu.Lock()
	for i := range p.bag.Inv {
		if p.bag.Inv[i].UID == "rr-1" {
			p.bag.Inv[i].RR = 5
		}
	}
	p.char.Gold = 1e9
	w.mu.Unlock()
	setAP(w, p, 1e6)
	life(w, p, "reroll", Input{UID: "rr-1"})
	if why(conn) != "This item has been rerolled 5 times, the most it can be" {
		t.Fatal(why(conn))
	}
	give(t, w, p, "hp_potion", 1)
	life(w, p, "reroll", Input{UID: p.bag.Inv[len(p.bag.Inv)-1].UID})
	if why(conn) != errRerollGear.Error() {
		t.Fatal(why(conn))
	}
	life(w, p, "reroll", Input{UID: "nope"})
	if why(conn) != item.ErrNoItem.Error() {
		t.Fatal(why(conn))
	}
}

func TestRerollOfAWornItemRefreshesStats(t *testing.T) {
	w, p, _, _, _ := joinLife(t, `{}`)
	w.deps.Rand = constRand(0.5)
	it := rerollItem(t, w, p)
	slot := w.deps.Data.Items.Def(it.Base).Slot
	w.mu.Lock()
	p.bag.Inv = p.bag.Inv[:len(p.bag.Inv)-1]
	p.bag.Eq[slot] = it
	p.char.Gold = 1e9
	p.life.Act.N = 1e6
	w.mu.Unlock()
	life(w, p, "reroll", Input{UID: "rr-1"})
	if p.bag.Eq[slot].RR != 1 {
		t.Fatalf("the worn item is the one rerolled: %+v", p.bag.Eq[slot])
	}
}

func TestRerollCostTable(t *testing.T) {
	for _, c := range []struct {
		ilvl, done, locks int
		gold, ap          int64
	}{
		{1, 0, 0, 10000, 100}, {10, 0, 0, 10000, 100}, {11, 0, 0, 100000, 200}, {200, 0, 0, 1_900_000, 2000},
		{50, 2, 1, 625_000, 700}, {200, 4, 3, 4_638_672, 2600},
	} {
		g, ap := profession.RerollCost(c.ilvl, c.done, c.locks)
		if g != c.gold || ap != c.ap {
			t.Errorf("%+v: got %d, %d", c, g, ap)
		}
	}
}

func TestBossesDropOutfitPieces(t *testing.T) {
	w, p, _, _, _ := joinLife(t, `{}`)
	w.deps.Rand = constRand(0)
	w.cosDrop(p, "not_a_boss")
	if len(p.life.Cos.Own) != 0 {
		t.Fatal("only bosses drop pieces")
	}
	w.cosDrop(p, "dragon_tyrant") // demon_lord family
	if len(p.life.Cos.Own) != 1 || w.deps.Data.Life.Cosmetics.Pieces[w.deps.Data.Life.Cosmetics.PieceIndex(p.life.Cos.Own[0])-1].Family != "demon_lord" {
		t.Fatalf("a piece of the boss's family: %v", p.life.Cos.Own)
	}
	w.deps.Rand = constRand(0.99)
	w.cosDrop(p, "dragon_tyrant")
	if len(p.life.Cos.Own) != 1 {
		t.Fatal("the roll decides")
	}
}

func TestBlessedGoldAndDropsRiseInLoot(t *testing.T) {
	w, p, _, _, _ := joinLife(t, `{}`)
	w.mu.Lock()
	p.life.Act.Bless = w.nowMs() + 1000
	w.mu.Unlock()
	if w.blessBonus(p, "exp") != 0.2 {
		t.Fatal("blessed")
	}
	if w.blessBonus(p, "gold") != 0.2 || w.blessBonus(p, "drop") != 0.1 {
		t.Fatal("gold and drops")
	}
	w.mu.Lock()
	w.giveLoot(p, 10, false, 1, 1) // the bonuses are folded into the roll
	w.mu.Unlock()
}
