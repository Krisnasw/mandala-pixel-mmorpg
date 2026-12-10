package world

import (
	"slices"
	"testing"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/quest"
	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/gamedata"
)

func TestFactionShopPurchases(t *testing.T) {
	w, fp, c := setup(t)
	conn := &fakeConn{}
	p := w.Join(conn, c)
	standBy(t, w, p, "lorekeeper:eldoria")
	buy := func(f, base string, tier int) string {
		w.Handle(p, Input{T: "quest", Op: "shop", Faction: f, Base: base, Tier: tier})
		why, _ := conn.last("no")["why"].(string)
		conn.mu.Lock()
		conn.msgs = nil
		conn.mu.Unlock()
		return why
	}
	w.mu.Lock()
	p.char.Gold = 1000
	w.mu.Unlock()

	for _, c := range []struct {
		name, faction, base string
		tier                int
		want                string
	}{
		{"unknown faction", "nobody", "upgrade_stone", 0, errUnknownFaction.Error()},
		{"another faction", "wardens", "upgrade_stone", 0, errNotFaction.Error()},
		{"not on the shelf", "crown", "hp_potion", 0, errNotFaction.Error()},
		{"no such tier", "crown", "upgrade_stone", 9, errNotFaction.Error()},
		{"standing too low", "crown", "upgrade_stone", 0, "Requires Friendly reputation with The Starfall Crown"},
	} {
		if got := buy(c.faction, c.base, c.tier); got != c.want {
			t.Fatalf("%s: %q, want %q", c.name, got, c.want)
		}
	}

	w.mu.Lock()
	p.rep["crown"] = 500 // Friendly
	w.mu.Unlock()
	if got := buy("crown", "upgrade_stone", 1); got != "Requires Honored reputation with The Starfall Crown" {
		t.Fatalf("the second tier needs more standing: %q", got)
	}
	before := p.bag.CountBase("upgrade_stone")
	if got := buy("crown", "upgrade_stone", 0); got != "" {
		t.Fatalf("buying: %q", got)
	}
	// [upgrade_stone, 500, 1, 5]: tier 0 is 2 of them for round(500 / 5 * 2) gold.
	if p.bag.CountBase("upgrade_stone") != before+2 || p.char.Gold != 800 || !slices.Contains(p.quests.Fs, "crown:upgrade_stone") {
		t.Fatalf("bag %d, gold %d, fs %v", p.bag.CountBase("upgrade_stone"), p.char.Gold, p.quests.Fs)
	}
	w.saves.Wait()
	if len(fp.saves[c.ID].Quests) == 0 {
		t.Fatal("the purchase is saved")
	}
	if got := buy("crown", "upgrade_stone", 0); got != errFsOnce.Error() {
		t.Fatalf("once per character: %q", got)
	}
	if p.char.Gold != 800 {
		t.Fatal("a refused purchase costs nothing")
	}

	w.mu.Lock()
	p.rep["crown"] = 1500 // Honored
	p.char.Gold = 399
	w.mu.Unlock()
	if got := buy("crown", "upgrade_stone", 1); got != errNoGold.Error() { // 4 for 400
		t.Fatalf("gold: %q", got)
	}
	w.mu.Lock()
	p.char.Gold = 400
	w.mu.Unlock()
	if got := buy("crown", "upgrade_stone", 1); got != "" || p.char.Gold != 0 || !slices.Contains(p.quests.Fs, "crown:upgrade_stone#1") {
		t.Fatalf("second tier: %q gold %d fs %v", got, p.char.Gold, p.quests.Fs)
	}

	// A full bag refuses and keeps the gold.
	w.mu.Lock()
	p.char.Gold = 1000
	for len(p.bag.Inv) < w.deps.Data.Items.BagSize {
		p.bag.Inv = append(p.bag.Inv, item.Item{UID: newUID(), Base: "hp_potion", Ilvl: 1, Aff: []item.Affix{}, Qty: 1, Up: len(p.bag.Inv)})
	}
	w.mu.Unlock()
	if got := buy("crown", "iron_ore", 0); got != item.ErrBagFull.Error() || p.char.Gold != 1000 {
		t.Fatalf("full bag: %q", got)
	}

	// Away from the lorekeeper nothing is sold.
	w.mu.Lock()
	p.x, p.y = 0, 0
	w.mu.Unlock()
	if got := buy("crown", "iron_ore", 0); got != errNoLorekeeper.Error() {
		t.Fatalf("far away: %q", got)
	}
}

func TestFactionShopOfATownInAnotherRegion(t *testing.T) {
	w, _, _ := setup(t)
	id, prefix, shop := w.factionShopOf("emberwaste", "forge")
	if id != "forge" || prefix != "forge@emberwaste:" || len(shop) == 0 {
		t.Fatalf("%q %q %d", id, prefix, len(shop))
	}
	if id, prefix, _ := w.factionShopOf("ashen", "forge"); id != "forge" || prefix != "forge:" {
		t.Fatalf("a faction's own region: %q %q", id, prefix)
	}
	if id, _, _ := w.factionShopOf("p_dragonfall", "forge"); id != "" {
		t.Fatal("no shop where there is no town")
	}
}

func TestFactionTiers(t *testing.T) {
	w, _, _ := setup(t)
	fs, ranks := &w.deps.Data.FShop, len(w.deps.Data.Quests.RepTiers)
	// A plain ware from rank 1: 2, 4, 6, 10 of the pack's unit price.
	got := fs.TiersOf(fsLine("upgrade_stone", 500, 1, 5), ranks)
	want := []struct {
		qty, rank int
		price     int64
	}{{2, 1, 200}, {4, 2, 400}, {6, 3, 600}, {10, 4, 1000}}
	if len(got) != len(want) {
		t.Fatalf("tiers: %+v", got)
	}
	for i, g := range got {
		if g.I != i || g.Qty != want[i].qty || g.Rank != want[i].rank || g.Price != want[i].price {
			t.Fatalf("tier %d: %+v", i, g)
		}
	}
	// A scroll line starting at rank 3 has two tiers, by multiplier.
	got = fs.TiersOf(fsLine("scroll_advanced", 3000, 3, 2), ranks)
	if len(got) != 2 || got[0].Rank != 3 || got[0].Qty != 2 || got[0].Price != 3000 || got[1].Qty != 4 || got[1].Price != 6000 {
		t.Fatalf("scroll tiers: %+v", got)
	}
}

func fsLine(base string, price int64, rank, units int) gamedata.FactionLine {
	return gamedata.FactionLine{Base: base, Price: price, MinRank: rank, Units: units}
}

func TestReputationGifts(t *testing.T) {
	w, _, c := setup(t)
	p := w.Join(&fakeConn{}, c)
	w.mu.Lock()
	defer w.mu.Unlock()
	p.rep["crown"] = 450
	trial := item.Bag{Inv: slices.Clone(p.bag.Inv), Eq: p.bag.Eq}
	before := trial.CountBase("hp_potion")
	rises, err := w.repGifts(p, &trial, []quest.Pair{{Key: "crown", N: 100}}) // 550: Friendly
	if err != nil || len(rises) != 1 || rises[0] != "Tess is now Friendly with The Starfall Crown." {
		t.Fatalf("%v %v", rises, err)
	}
	if trial.CountBase("hp_potion") != before+5 {
		t.Fatal("Friendly gives 5 health potions")
	}
	if rises, _ := w.repGifts(p, &trial, []quest.Pair{{Key: "crown", N: 10}}); len(rises) != 0 {
		t.Fatal("no rise, no gift")
	}
	p.rep["crown"] = 0
	if rises, _ := w.repGifts(p, &trial, []quest.Pair{{Key: "crown", N: 5000}}); len(rises) != 3 { // Friendly, Honored, Revered
		t.Fatalf("a jump pays every tier crossed: %v", rises)
	}
}
