package world

import (
	"encoding/json"
	"testing"

	"github.com/Krisnasw/mandala-pixel-mmorpg/apps/backend/internal/domain/item"
)

// lowRand always rolls 0: every loot chance succeeds, at the lowest rarity and gold.
type lowRand struct{}

func (lowRand) Float64() float64     { return 0 }
func (lowRand) Int64N(n int64) int64 { return 0 }

func starter(t *testing.T, w *World, c Character) Character {
	t.Helper()
	inv, eq, err := w.deps.Data.StarterGear(c.Job, 0)
	if err != nil {
		t.Fatal(err)
	}
	c.Inventory, c.Equipment = inv, eq
	return c
}

func TestJoinLoadsStarterGearIntoStats(t *testing.T) {
	w, _, c := setup(t)
	bare := w.Join(&fakeConn{}, c)
	bareAtk := bare.stats.Atk
	w.Leave(bare)
	conn := &fakeConn{}
	p := w.Join(conn, starter(t, w, c))
	if p.bag.Eq["weapon"].Base != "longsword" || len(p.bag.Inv) != 1 || p.bag.Inv[0].Qty != 3 {
		t.Fatalf("starter gear: %+v", p.bag)
	}
	if p.stats.Atk <= bareAtk {
		t.Fatalf("the equipped weapon must add attack: %v vs %v", p.stats.Atk, bareAtk)
	}
	wel := conn.last("welcome")
	if inv, _ := wel["inv"].([]any); len(inv) != 1 {
		t.Fatalf("welcome must carry the bag: %v", wel["inv"])
	}
}

func TestKillDropsLootIntoTheBag(t *testing.T) {
	w, fp, c := setup(t)
	w.deps.Rand = lowRand{}
	conn := &fakeConn{}
	p := w.Join(conn, c)
	var m *monster
	for _, mm := range p.zone.monsters {
		m = mm
		break
	}
	w.mu.Lock()
	p.zone.hurtMonster(m, p, m.hp, 1000)
	w.mu.Unlock()
	loot := conn.last("loot")
	if loot == nil || loot["gold"].(float64) < 1 || len(loot["items"].([]any)) < 3 {
		t.Fatalf("a kill with every roll succeeding must drop gold and items: %v", loot)
	}
	if p.char.Gold < 1 || len(p.bag.Inv) < 3 || conn.last("inv") == nil {
		t.Fatalf("loot must land in the bag: gold %d, %d stacks", p.char.Gold, len(p.bag.Inv))
	}
	w.Leave(p)
	w.saves.Wait()
	var saved []item.Item
	if err := json.Unmarshal(fp.saves[c.ID].Inventory, &saved); err != nil || len(saved) != len(p.bag.Inv) {
		t.Fatalf("the bag must be saved: %s %v", fp.saves[c.ID].Inventory, err)
	}
}

func TestEquipChangesStatsAndLook(t *testing.T) {
	w, _, c := setup(t)
	conn := &fakeConn{}
	p := w.Join(conn, starter(t, w, c))
	w.mu.Lock()
	w.deps.Data.Items.Add(&p.bag, []item.Item{{Base: "greatsword", Ilvl: 1, Aff: []item.Affix{}, Qty: 1}}, newUID)
	uid := p.bag.Inv[len(p.bag.Inv)-1].UID
	w.mu.Unlock()
	before := p.stats

	w.Handle(p, Input{T: "inv", Op: "equip", UID: uid})
	if p.bag.Eq["weapon"].Base != "greatsword" || p.ap["weapon"] != float64(1) {
		t.Fatalf("equip: %+v look %v", p.bag.Eq["weapon"], p.ap["weapon"])
	}
	if p.stats == before || conn.last("stats") == nil {
		t.Fatal("a new weapon must change and resend the stats")
	}
	w.Handle(p, Input{T: "inv", Op: "equip", UID: "nope"})
	if no := conn.last("no"); no == nil || no["why"] != item.ErrNoItem.Error() {
		t.Fatalf("a bad uid must be refused with a reason: %v", no)
	}
}

func TestPotionHealsOnceThenCoolsDown(t *testing.T) {
	w, _, c := setup(t)
	conn := &fakeConn{}
	p := w.Join(conn, starter(t, w, c))
	uid := p.bag.Inv[0].UID
	p.hp = 1
	w.Handle(p, Input{T: "inv", Op: "use", UID: uid})
	if p.hp <= 1 || p.bag.Inv[0].Qty != 2 {
		t.Fatalf("potion: hp %v, %d left", p.hp, p.bag.Inv[0].Qty)
	}
	hp := p.hp
	w.Handle(p, Input{T: "inv", Op: "use", UID: uid})
	if p.hp != hp || p.bag.Inv[0].Qty != 2 || conn.last("no")["why"] != errNotReady.Error() {
		t.Fatal("a second potion during the cooldown must be refused")
	}
}

func TestShopNeedsAMerchantAndGold(t *testing.T) {
	w, _, c := setup(t)
	conn := &fakeConn{}
	p := w.Join(conn, starter(t, w, c))
	w.Handle(p, Input{T: "inv", Op: "buy", Base: "hp_potion", Qty: 1})
	if conn.last("no")["why"] != errNoMerchant.Error() {
		t.Fatal("buying away from a merchant must be refused")
	}
	m := w.deps.Data.Items.Merchants[StartZone][0]
	w.mu.Lock()
	p.x, p.y = m.X, m.Y+40
	w.mu.Unlock()
	w.Handle(p, Input{T: "inv", Op: "buy", Base: "hp_potion", Qty: 1})
	if conn.last("no")["why"] != errNoGold.Error() {
		t.Fatal("buying without gold must be refused")
	}
	p.char.Gold = 100
	w.Handle(p, Input{T: "inv", Op: "buy", Base: "hp_potion", Qty: 2})
	price := int64(w.deps.Data.Items.Def("hp_potion").Price)
	if p.char.Gold != 100-2*price || p.bag.Inv[0].Qty != 5 {
		t.Fatalf("buy: gold %d, potions %d", p.char.Gold, p.bag.Inv[0].Qty)
	}
	w.Handle(p, Input{T: "inv", Op: "buy", Base: "greatsword", Qty: 1})
	if conn.last("no")["why"] != errNotSold.Error() {
		t.Fatal("the merchant only sells potions")
	}
	gold := p.char.Gold
	w.Handle(p, Input{T: "inv", Op: "sell", UID: p.bag.Inv[0].UID, Qty: 5})
	if len(p.bag.Inv) != 0 || p.char.Gold != gold+5*w.deps.Data.Items.SellPrice(item.Item{Base: "hp_potion"}) {
		t.Fatalf("sell: gold %d, bag %v", p.char.Gold, p.bag.Inv)
	}
	w.Handle(p, Input{T: "inv", Op: "unequip", Slot: "weapon"})
	w.Handle(p, Input{T: "inv", Op: "sell", UID: p.bag.Inv[0].UID, Qty: 1})
	if conn.last("no")["why"] != errBound.Error() || len(p.bag.Inv) != 1 {
		t.Fatal("a bound (once equipped) item cannot be sold")
	}
}

// TestSyncArmorLookFollowsGear: wearing a piece shows its look, an empty slot keeps the chosen look (not
// forced bare), and a transmog still wins the slot.
func TestSyncArmorLookFollowsGear(t *testing.T) {
	w, p, _, _, _ := joinLife(t, `{}`)
	r := w.deps.Data.Items
	w.mu.Lock()
	defer w.mu.Unlock()

	// nothing worn: the chosen look (here a plate creation look) stays, it is not forced bare
	p.ap["armor"], p.ap["armorColor"] = float64(3), float64(6)
	p.syncArmorLook(r)
	if p.ap["armor"] != float64(3) {
		t.Fatalf("empty slot keeps the chosen look, got %v", p.ap["armor"])
	}

	// wearing a piece shows its look
	p.bag.Eq["armor"] = item.Item{UID: "a1", Base: "leather_jerkin", Ilvl: 1, Aff: []item.Affix{}, Qty: 1}
	p.syncArmorLook(r)
	if p.ap["armor"] != float64(1) || p.ap["armorColor"] != float64(8) {
		t.Fatalf("leather jerkin should show look 1/8, got %v/%v", p.ap["armor"], p.ap["armorColor"])
	}

	// unequip: keeps the last look it had, not bare
	delete(p.bag.Eq, "armor")
	p.syncArmorLook(r)
	if p.ap["armor"] != float64(1) {
		t.Fatalf("empty slot keeps the last look, got %v", p.ap["armor"])
	}

	// a transmog wins the slot; syncArmorLook only refreshes the look it restores to
	p.bag.Eq["armor"] = item.Item{UID: "a2", Base: "plate_cuirass", Aff: []item.Affix{}, Qty: 1}
	p.syncArmorLook(r) // ap.armor -> 3 (plate)
	p.life.Tmog["armor"] = "cloth_robe"
	p.applyTmog(r) // cloth robe has no look -> ap.armor 0; TmogOrig -> worn plate 3/6
	if p.ap["armor"] != float64(0) {
		t.Fatalf("transmog shows the worn look (cloth robe = 0), got %v", p.ap["armor"])
	}
	p.bag.Eq["armor"] = item.Item{UID: "a3", Base: "leather_jerkin", Aff: []item.Affix{}, Qty: 1}
	p.syncArmorLook(r) // tmog active: only the restore target refreshes to leather 1/8, ap stays 0
	if p.ap["armor"] != float64(0) {
		t.Fatalf("transmog keeps winning, got %v", p.ap["armor"])
	}
	if p.life.TmogOrig["armor"] != [2]int{1, 8} {
		t.Fatalf("restore target follows the worn leather (1/8), got %v", p.life.TmogOrig["armor"])
	}
}
